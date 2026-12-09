package main

import (
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
)

func weekly(at time.Time, source string, used float64, reset time.Time, started bool) model.Sample {
	return model.Sample{CapturedAt: at, Source: source,
		Windows: []model.Window{model.NewWindow(model.Weekly, "all", used, 7*24*time.Hour, reset, started)}}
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
			writePlan(&out, []server.AccountPlan{{Report: &report}})
			if !strings.Contains(out.String(), test.want+" (estimado)") {
				t.Fatalf("plan output = %q, want %q", out.String(), test.want)
			}
		})
	}
}
