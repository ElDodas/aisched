package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
)

func TestAccountWindowPointsAndLegacyRedemption(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.Local)
	now := func() time.Time { return at.Add(3 * time.Hour) }
	accounts := []model.Account{
		{ID: model.PersonalClaude, Provider: model.Claude, Policy: model.Maximize},
		{ID: "cliente-1", Provider: model.Claude, Policy: model.Maximize},
		{ID: model.PersonalCodex, Provider: model.Codex, Policy: model.Maximize},
	}
	c := config.Config{DB: filepath.Join(dir, "usage.db"), Sessions: dir, Accounts: accounts}
	db, err := store.Open(c.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	appendObservation := func(account model.Account, capturedAt time.Time, weeklyUsed, sessionUsed float64) {
		t.Helper()
		source := string(account.Provider) + "-api"
		s := weekly(capturedAt, source, weeklyUsed, at.Add(72*time.Hour), weeklyUsed > 0)
		s.Provider, s.Confidence = account.Provider, model.Confirmed
		s.Windows = append(s.Windows, model.NewWindow(model.Session, "all", sessionUsed, 5*time.Hour, at.Add(5*time.Hour), sessionUsed > 0))
		s.SetAccount(account.ID)
		s.StampWindows()
		if _, err := db.Append(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	appendObservation(accounts[0], at, 20, 0)
	appendObservation(accounts[0], at.Add(time.Hour), 33, 100)
	appendObservation(accounts[1], at, 10, 0)
	appendObservation(accounts[1], at.Add(time.Hour), 13, 50)
	appendObservation(accounts[2], at, 0, 0)
	restarted := true
	legacy := plan.Redemption{AccountID: model.PersonalClaude, Provider: model.Claude,
		At: at.Add(-time.Hour), WeeklyResetBefore: at.Add(24 * time.Hour),
		WeeklyResetAfter: at.Add(72 * time.Hour), Restarted: &restarted}
	path := filepath.Join(dir, "learned.json")
	raw, err := json.Marshal(map[model.Provider]plan.Redemption{model.Claude: legacy})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run(ctx, &out, c, now, "text", nil, "", true); err == nil ||
		err.Error() != "one or more accounts unavailable; review source diagnostics" {
		t.Fatalf("expected offline diagnostic, got %v", err)
	}
	statusText := out.String()
	out.Reset()
	if err := runPlan(ctx, &out, c, now, "text", "", options{}); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{statusText, out.String()} {
		for _, want := range []string{"13,0 pts por ventana (observación de 1 ventana desde 2026-12-07",
			"6,0 pts por ventana (observación de 1 ventana desde 2026-12-07", "16,0 pts por ventana (semilla heredada, estimado)",
			"reinicia el reloj semanal (observado en esta cuenta)",
			"reinicia el reloj semanal (estimado, heredado de " + string(model.PersonalClaude) + ")",
			"Efecto del canje sobre el reloj semanal: sin dato"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	}

	out.Reset()
	if err := run(ctx, &out, c, now, "json", nil, "", true); err == nil ||
		err.Error() != "one or more accounts unavailable; review source diagnostics" {
		t.Fatalf("expected offline diagnostic, got %v", err)
	}
	var report statusReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{model.PersonalClaude: 13, "cliente-1": 6, model.PersonalCodex: 16}
	if len(report.Providers) != len(want) {
		t.Fatalf("unexpected number of status reports: %d", len(report.Providers))
	}
	for _, pr := range report.Providers {
		if p := pr.WindowPoints; p == nil || p.Value != want[pr.Account.ID] {
			t.Fatalf("unexpected status provenance for %s: %+v", pr.Account.ID, p)
		}
		provenance := pr.Redemption
		switch pr.Account.ID {
		case model.PersonalClaude:
			if provenance == nil || provenance.Confidence != model.Confirmed || provenance.AccountID != pr.Account.ID {
				t.Fatalf("unexpected own redemption: %+v", provenance)
			}
		case "cliente-1":
			if provenance == nil || provenance.Confidence != model.Estimated || provenance.AccountID != model.PersonalClaude {
				t.Fatalf("unexpected inherited redemption: %+v", provenance)
			}
		case model.PersonalCodex:
			if provenance == nil || provenance.Confidence != model.Unknown || provenance.Restarted != nil {
				t.Fatalf("unexpected redemption without evidence: %+v", provenance)
			}
		}
	}
	plans, err := buildPlans(ctx, c, now, "", options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != len(want) {
		t.Fatalf("unexpected number of plan reports: %d", len(plans))
	}
	for _, ap := range plans {
		if ap.Report == nil || ap.Report.Params.PointsPerWindow != want[ap.Account.ID] ||
			ap.WindowPoints.Value != want[ap.Account.ID] {
			t.Fatalf("unexpected report for %s: %+v", ap.Account.ID, ap.WindowPoints)
		}
		if ap.Account.ID == "cliente-1" && (!ap.Report.Params.RedeemRestartsWeek ||
			!ap.Report.RedeemRestartsWeekVerified.IsZero() || ap.Redemption == nil ||
			ap.Redemption.Confidence != model.Estimated || ap.Redemption.AccountID != model.PersonalClaude) {
			t.Fatalf("inherited evidence should affect the plan without verifying it: %+v", ap)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8742/api/plan", nil)
	response := httptest.NewRecorder()
	handler, db, err := newServeHandler(c, now, time.Minute, options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	handler.ServeHTTP(response, req)
	var api struct {
		Accounts []server.AccountPlan `json:"accounts"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &api) != nil ||
		len(api.Accounts) != len(want) {
		t.Fatalf("unexpected plan response: %d %s", response.Code, response.Body.String())
	}
	for _, ap := range api.Accounts {
		if ap.Account.ID == model.PersonalCodex {
			continue
		}
		o := ap.WindowPoints.Observation
		if o == nil || o.Interval == nil || o.Interval.Max == nil || ap.WindowPoints.Confidence != model.Estimated ||
			!strings.Contains(ap.WindowPoints.Description(), ", estimado)") {
			t.Fatalf("missing interval or estimation marker for %s: %+v", ap.Account.ID, ap.WindowPoints)
		}
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var persisted struct {
		Claude plan.Redemption                   `json:"claude"`
		Points map[string]plan.WindowCalibration `json:"points_per_window"`
	}
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if p := persisted.Claude; p.Restarted == nil || !*p.Restarted || p.AccountID != legacy.AccountID ||
		p.Provider != legacy.Provider || !p.At.Equal(legacy.At) ||
		!p.WeeklyResetBefore.Equal(legacy.WeeklyResetBefore) || !p.WeeklyResetAfter.Equal(legacy.WeeklyResetAfter) {
		t.Fatalf("legacy redemption changed: %+v", p)
	}
	if len(persisted.Points) != 2 {
		t.Fatalf("unexpected persisted calibrations: %+v", persisted.Points)
	}
	for _, account := range accounts[:2] {
		if ratio := persisted.Points[account.ID]; ratio.Points == nil || *ratio.Points != want[account.ID] {
			t.Fatalf("unexpected persisted ratio for %s: %+v", account.ID, ratio)
		}
	}
}
