package main

import (
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

func weekly(at time.Time, source string, used float64, reset time.Time, started bool) model.Sample {
	return model.Sample{CapturedAt: at, Source: source,
		Windows: []model.Window{model.NewWindow(model.Weekly, "all", used, 7*24*time.Hour, reset, started)}}
}

func TestDoneToday(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, loc)
	reset := time.Date(2026, 12, 3, 3, 59, 59, 260_000_000, loc)
	val := func(p *float64, _ time.Time) float64 {
		if p == nil {
			return -1
		}
		return *p
	}

	// La API redondea a 03:59:59 y otra lectura a 04:00: es la misma semana.
	h := []model.Sample{
		weekly(now.Add(-3*time.Hour), "claude-api", 30.4, reset.Add(740*time.Millisecond), true),
		weekly(now, "claude-api", 37.5, reset, true),
	}
	if got := val(doneToday(now, 37.5, reset, "claude-api", h)); got < 7.09 || got > 7.11 {
		t.Fatalf("same week with rounded reset: got %.2f, want 7.1", got)
	}

	// Lecturas de otra fuente no cuentan: el snapshot compartido trae datos viejos.
	h2 := append([]model.Sample{weekly(now.Add(-4*time.Hour), "claude-hud", 27, reset, true)}, h...)
	if got := val(doneToday(now, 37.5, reset, "claude-api", h2)); got < 7.09 || got > 7.11 {
		t.Fatalf("other source leaked: got %.2f", got)
	}

	// Semana sin empezar esta mañana: todo lo gastado hoy cuenta.
	codexReset := time.Date(2026, 12, 9, 18, 44, 0, 0, loc)
	h3 := []model.Sample{
		weekly(now.Add(-5*time.Hour), "codex-api", 0, now.Add(7*24*time.Hour), false),
		weekly(now.Add(-1*time.Hour), "codex-api", 3, codexReset, true),
		weekly(now, "codex-api", 6, codexReset, true),
	}
	if got := val(doneToday(now, 6, codexReset, "codex-api", h3)); got != 6 {
		t.Fatalf("unstarted week this morning: got %.2f, want 6", got)
	}

	// Una sola lectura de hoy: desconocido, no cero.
	if p, _ := doneToday(now, 6, codexReset, "codex-api", h3[2:]); p != nil {
		t.Fatalf("single reading must be unknown, got %v", *p)
	}
}

// El orden de atención manda en toda la interfaz: primero quien antes pierde cuota.
func TestSortByPriorityPutsUrgentFirst(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.Local)
	calm := accountPlan{Account: model.Account{ID: "personal-codex"}, Report: &plan.Report{
		Advice: plan.Advice{Severity: "accion"},
		Week:   plan.Week{Started: true, ResetsAt: now.Add(6 * 24 * time.Hour)}}}
	urgent := accountPlan{Account: model.Account{ID: "personal-claude"}, Report: &plan.Report{
		Advice: plan.Advice{Severity: "urgente"},
		Week:   plan.Week{Started: true, ResetsAt: now.Add(4 * time.Hour)}}}
	plans := []accountPlan{calm, urgent}
	sortByPriority(plans)
	if plans[0].Account.ID != "personal-claude" {
		t.Fatalf("the account about to lose quota goes first, got %q", plans[0].Account.ID)
	}

	// A igualdad de gravedad decide la fecha: antes el que vence primero.
	soon := calm
	soon.Account.ID = "soon"
	soon.Report = &plan.Report{Advice: plan.Advice{Severity: "accion"},
		Week: plan.Week{Started: true, ResetsAt: now.Add(12 * time.Hour)}}
	tie := []accountPlan{calm, soon}
	sortByPriority(tie)
	if tie[0].Account.ID != "soon" {
		t.Fatalf("with equal severity the nearest deadline goes first, got %q", tie[0].Account.ID)
	}
}

func TestWritePlanDeadDaysAgreement(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		days int
		want string
	}{
		{0, "0 días muertos"},
		{1, "1 día muerto"},
		{2, "2 días muertos"},
	} {
		t.Run(test.want, func(t *testing.T) {
			report := plan.Report{Month: &plan.Month{Weeks: []plan.MonthWeek{
				{From: now, To: now.AddDate(0, 0, 7), MonthTotals: plan.MonthTotals{DeadDays: test.days}},
			}}}
			var out strings.Builder
			writePlan(&out, []accountPlan{{Report: &report}})
			if !strings.Contains(out.String(), test.want+" (estimado)") {
				t.Fatalf("plan output = %q, want %q", out.String(), test.want)
			}
		})
	}
}
