package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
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

func TestPlanOverridesDailyCeilingForExpiringReset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	dbPath := filepath.Join(dir, "aisched.db")
	configureOfflinePlan(t, path, dbPath)
	location, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Local
	time.Local = location
	t.Cleanup(func() { time.Local = local })
	now := func() time.Time { return time.Date(2026, 12, 10, 4, 26, 59, 0, location) }
	raw, err := os.ReadFile("testdata/claude-expiring-reset.json")
	if err != nil {
		t.Fatal(err)
	}
	var sample model.Sample
	if err := json.Unmarshal(raw, &sample); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Append(t.Context(), sample); err != nil {
		t.Fatal(err)
	}
	account := `
[[account]]
id = "personal-claude"
provider = "claude"
plan = "pro"
policy = "maximize"
points_per_window = 19.1
snapshot = "` + filepath.Join(dir, "missing.json") + `"
`
	writeConfig := func(availability string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(availability+account), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		cmd := newCommand(now)
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	writeConfig("")
	nominal := run("plan", "--account", sample.AccountID)
	withCeiling := func(ceiling string) string {
		t.Helper()
		return run("plan", "--account", sample.AccountID, "--max-windows-per-day", ceiling)
	}
	if got := withCeiling("3"); got != nominal {
		t.Fatalf("explicit nominal ceiling changed the plan:\n%s", got)
	}
	if strings.Contains(nominal, ", 19:00–") || !strings.Contains(nominal, "Apretando salvas ~56") {
		t.Fatalf("nominal plan = %s", nominal)
	}
	extra := withCeiling("4")
	// Canje parcial: desde C-23 el gasto termina y se canjea 15 min antes de la caducidad
	// (partialRedeemMargin). La última ventana pasa de 19:00–23:00 a 19:00–22:45 y el valor
	// apretando, de ~72 a ~71: son los puntos de esos 15 minutos.
	for _, want := range []string{", 19:00–22:45", "Apretando salvas ~71", "a tu ritmo normal, ~37.", "hasta 4 si hay cuota en juego"} {
		if !strings.Contains(extra, want) {
			t.Fatalf("override plan missing %q:\n%s", want, extra)
		}
	}
	if got := withCeiling(strconv.Itoa(math.MaxInt)); !strings.Contains(got, ", 19:00–22:45") {
		t.Fatalf("plan at the maximum integer ceiling = %s", got)
	}
	if got := run("plan", "--account", sample.AccountID); got != nominal {
		t.Fatalf("override persisted across invocations:\n%s", got)
	}
	if got := run("notify", "--dry-run", "--max-windows-per-day", "4"); !strings.Contains(got, sample.AccountID) {
		t.Fatalf("dry run with override = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "notified.json")); !os.IsNotExist(err) {
		t.Fatalf("dry run touched the notification log: %v", err)
	}
	writeConfig("[availability]\nthursday = [\"09:00-22:00\"]\n")
	if got := withCeiling("4"); strings.Contains(got, ", 19:00–") || !strings.Contains(got, "hasta 4 si hay cuota en juego") {
		t.Fatalf("plan with a shorter band = %s", got)
	}
}

func TestDailyCeilingFlagValidation(t *testing.T) {
	dir := t.TempDir()
	path, dbPath := filepath.Join(dir, "config.toml"), filepath.Join(dir, "aisched.db")
	configureOfflinePlan(t, path, dbPath)
	if err := os.WriteFile(path, []byte("[availability]\nwindows_per_day = 3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"plan", "--max-windows-per-day", "0"},
		{"plan", "--max-windows-per-day", "x"},
		{"plan", "--max-windows-per-day", "0x4"},
		{"plan", "--max-windows-per-day", "2"},
		{"notify", "--max-windows-per-day", "0"},
		{"notify", "--max-windows-per-day", "x"},
		{"notify", "--max-windows-per-day", "2"},
		{"serve", "--max-windows-per-day", "4"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var out strings.Builder
			cmd := newCommand(func() time.Time {
				t.Fatal("invalid flag reached planning")
				return time.Time{}
			})
			cmd.SetOut(&out)
			cmd.SetArgs(args)
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "--max-windows-per-day") || out.Len() != 0 {
				t.Fatalf("error = %v, output = %q", err, out.String())
			}
			if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
				t.Fatalf("invalid flag reached the database: %v", err)
			}
		})
	}
}

func configureOfflinePlan(t *testing.T, path, dbPath string) {
	t.Helper()
	t.Setenv("AISCHED_CONFIG", path)
	t.Setenv("AISCHED_DB", dbPath)
	t.Setenv("AISCHED_ALLOW_CODEX_API", "false")
	t.Setenv("AISCHED_ALLOW_CLAUDE_API", "false")
}
