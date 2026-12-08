package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

func v1Fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "internal", "collect", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func v1Request(handler http.Handler, method, path, host string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, nil)
	r.Host = host
	handler.ServeHTTP(w, r)
	return w
}

func v1Decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var result T
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestV1ReadContract(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	sample, err := collect.ParseCodexAPI(v1Fixture(t, "codex-usage.json"), v1Fixture(t, "codex-resets.json"), now)
	if err != nil {
		t.Fatal(err)
	}
	account := model.Account{ID: sample.AccountID, Provider: sample.Provider, Plan: sample.Plan, Owner: "self",
		Policy: model.Maximize, ConfigDir: "/private/test-config-dir", Snapshot: "/private/test-snapshot"}
	params, points := accountParams(account, plan.WindowCalibration{})
	report := plan.Analyze(stateFor(now, &sample, &sample, nil), params)
	codex := accountPlan{Account: account, Windows: sample.Windows, WindowPoints: points,
		CapturedAt: &sample.CapturedAt, Source: sample.Source, sampleConfidence: sample.Confidence,
		inventory: &sample, quotaReadOK: true, Report: &report,
		Warnings: []string{"test-secret-token /private/auth.json Claude Code-credentials-test"}}
	other := accountPlan{Account: model.Account{ID: "other", Provider: model.Claude, Policy: model.Mixed}, WindowPoints: points}
	plans := []accountPlan{codex, other}
	calls := 0
	s := &planServer{dbPath: filepath.Join(t.TempDir(), "sched.db"), now: func() time.Time { return now }, refresh: time.Minute,
		build: func(context.Context) ([]accountPlan, error) {
			calls++
			return plans, nil
		}}
	handler := s.handler()
	get := func(path string) *httptest.ResponseRecorder {
		return v1Request(handler, http.MethodGet, path, "127.0.0.1:8742")
	}
	routes := []string{"/v1/accounts", "/v1/capacity", "/v1/resets", "/v1/risk"}
	for _, path := range routes {
		if w := v1Request(handler, http.MethodGet, path, "ejemplo.test"); w.Code != http.StatusForbidden {
			t.Fatalf("%s unauthorized host: %d", path, w.Code)
		}
	}
	if calls != 0 {
		t.Fatalf("unauthorized requests triggered %d builds", calls)
	}
	for i := 0; i < 100; i++ {
		if w := get("/v1/capacity"); w.Code != http.StatusOK {
			t.Fatalf("capacity request %d: %d %s", i, w.Code, w.Body)
		}
	}
	for _, path := range routes {
		w := get(path)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		for _, forbidden := range []string{"credential", "token", "secret", "password", "configdir", "config_dir", "snapshot",
			"keychain", "servicename", "service_name", "shared_scope_id", "path", "/private/", "auth.json"} {
			if strings.Contains(strings.ToLower(w.Body.String()), forbidden) {
				t.Errorf("%s exposes %q", path, forbidden)
			}
		}
		if w := v1Request(handler, http.MethodPost, path, "127.0.0.1:8742"); w.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s = %d", path, w.Code)
		}
	}
	accounts := v1Decode[[]v1.Account](t, get("/v1/accounts"))
	if len(accounts) != 2 || accounts[0].ID != account.ID || accounts[0].AuthStatus != v1.AuthOK || accounts[1].AuthStatus != v1.AuthUnknown {
		t.Fatalf("accounts: %+v", accounts)
	}
	capacityResponse := get("/v1/capacity?account=" + account.ID)
	capacity := v1Decode[[]v1.Capacity](t, capacityResponse)
	if len(capacity) != 1 || capacity[0].AccountID != account.ID || len(capacity[0].Windows) != 2 {
		t.Fatalf("capacity: %+v", capacity)
	}
	if all := v1Decode[[]v1.Capacity](t, get("/v1/capacity")); len(all) != 2 || all[1].AccountID != "other" || len(all[1].Windows) != 0 {
		t.Fatalf("unfiltered capacity: %+v", all)
	}
	weekly := capacity[0].Windows[1]
	if weekly.Kind != "weekly" || weekly.Started || weekly.ResetAt != nil ||
		!strings.Contains(capacityResponse.Body.String(), `"reset_at":null`) ||
		strings.Contains(capacityResponse.Body.String(), time.Unix(1796837040, 0).UTC().Format(time.RFC3339)) {
		t.Fatalf("unexpected weekly window: %s", capacityResponse.Body)
	}
	if weekly.Source != sample.Source || weekly.Confidence != v1.ConfidenceConfirmed ||
		!weekly.ObservedAt.Equal(now) || weekly.DurationSeconds != 604800 || weekly.UsedPercent != 0 || weekly.RemainingPercent != 100 {
		t.Fatalf("invalid weekly capacity: %+v", weekly)
	}
	if wp := capacity[0].WindowPoints; wp.Source != "inherited_seed" || wp.Confidence != v1.ConfidenceEstimated ||
		!wp.ObservedAt.Equal(now) || wp.Value != points.Value || wp.IntervalMax != nil {
		t.Fatalf("invalid window points: %+v", wp)
	}
	for _, path := range []string{"/v1/capacity", "/v1/resets"} {
		if w := get(path + "?account=nonexistent"); w.Code != http.StatusNotFound {
			t.Fatalf("%s for missing account: %d %s", path, w.Code, w.Body)
		}
	}
	unknown := get("/v1/resets?account=other")
	if !strings.Contains(unknown.Body.String(), `"credits":null`) {
		t.Fatalf("unknown inventory must be null: %s", unknown.Body)
	}
	inventories := v1Decode[[]v1.ResetInventory](t, get("/v1/resets"))
	if len(inventories) != 2 || inventories[1].Confidence != v1.ConfidenceUnknown ||
		inventories[1].Credits != nil || inventories[1].Validate() != nil {
		t.Fatalf("inventory unknown lost: %+v", inventories)
	}
	if len(inventories[0].Credits) != len(sample.ResetCredits) {
		t.Fatalf("inventory credit count: %+v", inventories[0])
	}
	for i, credit := range inventories[0].Credits {
		if credit.ApplicableNow == nil || *credit.ApplicableNow || credit.UsableNow != nil ||
			credit.ResetsLeft != nil || credit.ResetsTotal != nil || credit.Validate() != nil ||
			!credit.ExpiresAt.Equal(sample.ResetCredits[i].ExpiresAt) || !credit.GrantedAt.Equal(sample.ResetCredits[i].GrantedAt) {
			t.Fatalf("credit: %+v", credit)
		}
	}
	risk := v1Decode[[]v1.AccountRisk](t, get("/v1/risk"))
	if len(risk) != 2 || risk[1].WeeklyLoss != nil || risk[1].Confidence != v1.ConfidenceUnknown ||
		len(risk[0].Credits) == 0 || len(risk[0].Credits) != len(report.Credits) ||
		len(risk[0].WeeklyLoss) != len(report.Month.Weeks) {
		t.Fatalf("risk: %+v", risk)
	}
	for i, credit := range report.Credits {
		got := risk[0].Credits[i]
		if got.CreditID != credit.ID || got.Status != credit.Status || got.Value != credit.Value ||
			got.AtRiskPercent != 100-credit.Value || !got.UsefulExpiry.Equal(credit.UsefulExpiry) ||
			(credit.LatestStart.IsZero() && got.LatestStart != nil) ||
			(!credit.LatestStart.IsZero() && (got.LatestStart == nil || !got.LatestStart.Equal(credit.LatestStart))) || got.Validate() != nil {
			t.Fatalf("risk credit: %+v / %+v", got, credit)
		}
	}
	for i, week := range risk[0].WeeklyLoss {
		expected := report.Month.Weeks[i]
		if week.LostPoints != expected.Lost || !week.From.Equal(expected.From) || !week.To.Equal(expected.To) ||
			week.Confidence != v1.ConfidenceEstimated || week.Validate() != nil {
			t.Fatalf("weekly loss: %+v", week)
		}
	}
	if web := get("/"); web.Code != http.StatusOK || !bytes.Equal(web.Body.Bytes(), indexHTML) {
		t.Fatalf("unexpected web response: %d", web.Code)
	}
	legacy := get("/api/plan")
	expected, err := json.Marshal(map[string]any{"generated_at": now, "accounts": plans})
	if err != nil || legacy.Code != http.StatusOK || !bytes.Equal(expected, legacy.Body.Bytes()) {
		t.Fatalf("unexpected legacy response: %d (%v)", legacy.Code, err)
	}
	if calls != 1 {
		t.Fatalf("100 capacity requests and other routes built %d plans", calls)
	}

	now = now.Add(time.Minute)
	get("/api/plan")
	get("/v1/capacity")
	if calls != 2 {
		t.Fatalf("legacy refresh was not shared: %d builds", calls)
	}
}

func TestV1RejectsMissingProvenance(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	account := model.Account{ID: "example", Provider: model.Codex, Policy: model.Maximize}
	_, points := accountParams(account, plan.WindowCalibration{})
	ap := accountPlan{Account: account, WindowPoints: points,
		Windows:   []model.Window{model.NewWindow(model.Weekly, "all", 0, 7*24*time.Hour, time.Time{}, false)},
		inventory: &model.Sample{InventoryKnown: true, Confidence: model.Confirmed, Source: "codex-api"}}
	report := plan.Analyze(plan.State{Now: now}, plan.Defaults(model.Codex, time.UTC))
	ap.Report = &report
	s := &planServer{now: func() time.Time { return now }, refresh: time.Minute,
		build: func(context.Context) ([]accountPlan, error) { return []accountPlan{ap}, nil }}
	handler := s.handler()
	for _, path := range []string{"/v1/capacity", "/v1/resets", "/v1/risk"} {
		w := v1Request(handler, http.MethodGet, path, "127.0.0.1:8742")
		if w.Code != http.StatusInternalServerError || w.Body.String() != "{\"error\":\"Internal Server Error\"}\n" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}

func TestV1DoesNotDiscloseBuildErrors(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	calls := 0
	s := &planServer{now: func() time.Time { return now }, refresh: time.Minute,
		build: func(context.Context) ([]accountPlan, error) {
			calls++
			return nil, errors.New("open /private/auth.json: credential failure")
		}}
	handler := s.handler()
	for _, path := range []string{"/v1/accounts", "/v1/capacity", "/v1/resets", "/v1/risk"} {
		w := v1Request(handler, http.MethodGet, path, "127.0.0.1:8742")
		if w.Code != http.StatusBadGateway || w.Body.String() != "{\"error\":\"Bad Gateway\"}\n" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if calls != 1 {
		t.Fatalf("build errors triggered %d calls", calls)
	}
}

func TestV1UsesEffectiveAccountsWithoutFactory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snapshot.json")
	data := v1Fixture(t, "claude-snapshot.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	sample, err := collect.ParseClaudeSnapshot(data, time.Time{}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DB: filepath.Join(dir, "sched.db"), Snapshot: path, Sessions: filepath.Join(dir, "sessions"), Freshness: time.Hour}
	now := func() time.Time { return sample.CapturedAt.Add(time.Minute) }
	handler := newServer(cfg, now, time.Minute, options{})
	accounts := v1Decode[[]v1.Account](t, v1Request(handler, http.MethodGet, "/v1/accounts", "127.0.0.1:8742"))
	auth := map[string]v1.AuthStatus{}
	for _, a := range accounts {
		auth[a.ID] = a.AuthStatus
	}
	if len(accounts) != 2 || auth[model.PersonalClaude] != v1.AuthOK || auth[model.PersonalCodex] != v1.AuthUnknown {
		t.Fatalf("unexpected effective accounts: %+v", accounts)
	}
}

func TestV1ObservedPointsAndKnownEmptyInventory(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	account := model.Account{ID: "example", Provider: model.Claude, Policy: model.Maximize}
	value := 15.0
	captured := now.Add(-time.Hour)
	_, points := accountParams(account, plan.WindowCalibration{
		State: plan.ObservedSignal, Points: &value, Confidence: model.Estimated, Windows: 2,
		CapturedAt: captured, Interval: &plan.WindowPointsInterval{Min: 12},
	})
	ap := accountPlan{Account: account, WindowPoints: points, inventory: &model.Sample{
		InventoryKnown: true, Source: "claude-api", CapturedAt: captured, Confidence: model.Confirmed,
	}}
	s := &planServer{dbPath: filepath.Join(t.TempDir(), "sched.db"), now: func() time.Time { return now }, refresh: time.Minute,
		build: func(context.Context) ([]accountPlan, error) { return []accountPlan{ap}, nil }}
	handler := s.handler()
	capacity := v1Decode[[]v1.Capacity](t, v1Request(handler, http.MethodGet, "/v1/capacity", "127.0.0.1:8742"))
	wp := capacity[0].WindowPoints
	if wp.Source != "observation" || wp.Confidence != v1.ConfidenceEstimated ||
		!wp.ObservedAt.Equal(captured) || wp.Value != value || wp.Windows != 2 ||
		wp.IntervalMin == nil || *wp.IntervalMin != 12 || wp.IntervalMax != nil {
		t.Fatalf("observed points: %+v", wp)
	}
	resets := v1Decode[[]v1.ResetInventory](t, v1Request(handler, http.MethodGet, "/v1/resets", "127.0.0.1:8742"))
	if resets[0].Credits == nil || len(resets[0].Credits) != 0 || resets[0].Confidence != v1.ConfidenceConfirmed ||
		!resets[0].ObservedAt.Equal(captured) || resets[0].Validate() != nil {
		t.Fatalf("known empty inventory: %+v", resets[0])
	}
}
