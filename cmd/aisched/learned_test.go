package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
)

func TestBuildPlansLearnsAndRespectsExplicitFalse(t *testing.T) {
	dir := t.TempDir()
	c := config.Config{DB: filepath.Join(dir, "usage.db"), Sessions: dir,
		Accounts: []model.Account{{ID: model.PersonalCodex, Provider: model.Codex, Policy: model.Maximize}}}
	ctx := context.Background()
	db, err := store.Open(c.DB)
	if err != nil {
		t.Fatal(err)
	}
	drop := time.Date(2026, 12, 5, 13, 30, 0, 0, time.Local)
	now := func() time.Time { return drop.Add(10 * time.Minute) }
	oldReset, newReset := drop.Add(48*time.Hour), drop.Add(168*time.Hour)
	insert := func(s model.Sample, count int) {
		t.Helper()
		s.Provider, s.Confidence = model.Codex, model.Confirmed
		s.InventoryKnown, s.AvailableCount = true, &count
		s.SetAccount(model.PersonalCodex)
		s.StampWindows()
		if _, err := db.Append(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	insert(weekly(drop.Add(-time.Hour), "codex-api", 95, oldReset, true), 1)
	insert(weekly(drop, "codex-api", 1, newReset, true), 0)
	insert(weekly(now(), "codex-api", 2, newReset, true), 0)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	// El estado aprende del histórico incluso antes de ejecutar el plan.
	_ = run(ctx, &out, c, now, "text", nil, model.PersonalCodex, true)
	if !strings.Contains(out.String(), "reinicia el reloj semanal (observado en esta cuenta)") {
		t.Fatalf("status did not report own redemption evidence: %s", out.String())
	}
	run := func(format string, o options) {
		t.Helper()
		out.Reset()
		if err := runPlan(ctx, &out, c, now, format, model.PersonalCodex, o); err != nil {
			t.Fatal(err)
		}
	}
	run("text", options{})
	if !strings.Contains(out.String(), "supuesto: canjear reinicia la semana (verificado el 2026-12-05)") ||
		!strings.Contains(out.String(), "Mes: semana 1 ") {
		t.Fatalf("unexpected plan output:\n%s", out.String())
	}
	path := filepath.Join(dir, "learned.json")
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if stat.Mode().Perm() != 0600 {
		t.Fatalf("learned.json mode = %o", stat.Mode().Perm())
	}
	read := func() server.AccountPlan {
		t.Helper()
		var plans []server.AccountPlan
		if err := json.Unmarshal(out.Bytes(), &plans); err != nil {
			t.Fatal(err)
		}
		if len(plans) != 1 || plans[0].Report == nil {
			t.Fatalf("unexpected plans: %+v", plans)
		}
		return plans[0]
	}
	run("json", options{})
	r := read().Report
	if !r.Params.RedeemRestartsWeek || !r.RedeemRestartsWeekVerified.Equal(drop) || r.Month == nil {
		t.Fatalf("expected learned value and monthly report: %+v", r)
	}
	run("json", options{restarts: false, restartsExplicit: true})
	explicit := read()
	r = explicit.Report
	if r.Params.RedeemRestartsWeek || !r.RedeemRestartsWeekVerified.IsZero() {
		t.Fatalf("explicit false did not override the learned value: %+v", r)
	}
	if explicit.Redemption != nil {
		t.Fatalf("explicit setting should take precedence over provenance: %+v", explicit.Redemption)
	}
}
