package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

func fitPlan(t *testing.T, now time.Time) AccountPlan {
	t.Helper()
	sample, err := collect.ParseCodexAPI(v1Fixture(t, "codex-usage.json"), v1Fixture(t, "codex-resets.json"), now)
	if err != nil {
		t.Fatal(err)
	}
	for i := range sample.Windows {
		w := &sample.Windows[i]
		if w.Kind == model.Session {
			session := model.NewWindow(w.Kind, w.Scope, 50, w.Duration, now.Add(time.Hour), true)
			session.Source, session.CapturedAt = w.Source, w.CapturedAt
			*w = session
		}
	}
	a := model.Account{ID: sample.AccountID, Provider: sample.Provider, Policy: model.Maximize,
		ConfigDir: "/private/test-config", Snapshot: "/private/test-snapshot"}
	_, points := AccountParams(a, plan.WindowCalibration{}, time.Local)
	return AccountPlan{Account: a, WindowPoints: points, Windows: sample.Windows,
		CapturedAt: &sample.CapturedAt, Source: sample.Source, sampleConfidence: sample.Confidence,
		quotaReadOK: true, Warnings: []string{"test-secret-token Claude Code-credentials-test"}}
}

func TestV1FitDecisions(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	value, ceiling := 16.0, 20.0
	calibration := plan.WindowCalibration{State: plan.ObservedSignal, Points: &value,
		CapturedAt: now.Add(-time.Hour), Confidence: model.Confirmed, Windows: 2,
		Interval: &plan.WindowPointsInterval{Min: 12, Max: &ceiling}}
	for _, tt := range []struct {
		name, source, decision string
		estimate               float64
		margin                 [3]float64
		change                 func(*AccountPlan)
	}{
		{"configured equality", "configuration", "true", 8, [3]float64{0, 0, 0}, func(ap *AccountPlan) {
			ap.Account.PointsPerWindow = &value
			_, ap.WindowPoints = AccountParams(ap.Account, plan.WindowCalibration{}, time.Local)
		}},
		{"observed fits", "observation", "true", 5, [3]float64{3, 1, 5}, func(ap *AccountPlan) {
			_, ap.WindowPoints = AccountParams(ap.Account, calibration, time.Local)
		}},
		{"observed crosses zero", "observation", "null", 8, [3]float64{0, -2, 2}, func(ap *AccountPlan) {
			_, ap.WindowPoints = AccountParams(ap.Account, calibration, time.Local)
		}},
		{"observed deficit", "observation", "false", 11, [3]float64{-3, -5, -1}, func(ap *AccountPlan) {
			_, ap.WindowPoints = AccountParams(ap.Account, calibration, time.Local)
		}},
		{"unbounded observation with weekly reserve", "observation", "false", 4, [3]float64{-1, -1, -1}, func(ap *AccountPlan) {
			reserve := 97.0
			ap.Account.Policy, ap.Account.ReservedPoints = model.Mixed, &reserve
			unbounded := calibration
			unbounded.Interval = &plan.WindowPointsInterval{Min: 12}
			_, ap.WindowPoints = AccountParams(ap.Account, unbounded, time.Local)
		}},
		{"seed without evidence", "inherited_seed", "null", 5, [3]float64{3, -5, 95}, func(*AccountPlan) {}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ap := fitPlan(t, now)
			tt.change(&ap)
			input := v1.FitRequest{AccountID: ap.Account.ID, EstimatedPoints: &tt.estimate,
				Provenance: v1.Provenance{Source: "factory", ObservedAt: now, Confidence: v1.ConfidenceEstimated}}
			out, err := fitV1(ap, planObservation{at: now}, input, now, 0)
			if err != nil {
				t.Fatal(err)
			}
			decision, err := json.Marshal(out.Fits)
			if err != nil || string(decision) != tt.decision || out.WindowPoints.Source != tt.source {
				t.Fatalf("decision = %s, points = %+v, error = %v", decision, out.WindowPoints, err)
			}
			m := out.Margin
			if m == nil || [3]float64{m.Value, m.IntervalMin, m.IntervalMax} != tt.margin ||
				m.Validate() != nil || out.Validate() != nil || out.WindowPoints.Validate() != nil ||
				(out.Confidence == v1.ConfidenceUnknown) != (out.Fits == nil) {
				t.Fatalf("unexpected result %+v, margin %+v", out, m)
			}
			if tt.source == "observation" {
				if !out.ObservedAt.Equal(calibration.CapturedAt) || !m.ObservedAt.Equal(calibration.CapturedAt) ||
					out.WindowPoints.IntervalMin == nil || *out.WindowPoints.IntervalMin != 12 {
					t.Fatalf("observation provenance lost: %+v, margin %+v", out, m)
				}
			}
		})
	}
}

func TestV1FitUnknownCapacity(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	for name, change := range map[string]func(*AccountPlan, *planObservation, *time.Time){
		"missing windows": func(ap *AccountPlan, _ *planObservation, _ *time.Time) { ap.Windows = nil },
		"unknown quota confidence": func(ap *AccountPlan, _ *planObservation, _ *time.Time) {
			ap.sampleConfidence = model.Unknown
		},
		"unknown ratio confidence": func(ap *AccountPlan, _ *planObservation, _ *time.Time) {
			ap.WindowPoints.Confidence = model.Unknown
		},
		"retained window": func(ap *AccountPlan, _ *planObservation, _ *time.Time) { ap.Windows[0].Stale = true },
		"expired windows": func(_ *AccountPlan, _ *planObservation, now *time.Time) {
			*now = now.Add(14 * 24 * time.Hour)
		},
		"failed refresh":    func(_ *AccountPlan, o *planObservation, _ *time.Time) { o.failed = true },
		"failed quota read": func(ap *AccountPlan, _ *planObservation, _ *time.Time) { ap.quotaReadOK = false },
		"missing configured reserve": func(ap *AccountPlan, _ *planObservation, _ *time.Time) {
			ap.Account.Policy = model.Mixed
		},
	} {
		t.Run(name, func(t *testing.T) {
			ap, observation, at := fitPlan(t, now), planObservation{at: now}, now
			change(&ap, &observation, &at)
			zero := 0.0
			input := v1.FitRequest{AccountID: ap.Account.ID, EstimatedPoints: &zero,
				Provenance: v1.Provenance{Source: "factory", ObservedAt: now, Confidence: v1.ConfidenceEstimated}}
			out, err := fitV1(ap, observation, input, at, 0)
			if err != nil || out.Fits != nil || out.Margin != nil || out.Confidence != v1.ConfidenceUnknown {
				t.Fatalf("unexpected result %+v, error %v", out, err)
			}
		})
	}
}

func TestV1FitHTTP(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	ap := fitPlan(t, now)
	calls := 0
	s := &Server{db: openTestStore(t, filepath.Join(t.TempDir(), "sched.db")), now: func() time.Time { return now }, refresh: time.Minute,
		build: func(context.Context) ([]AccountPlan, error) {
			calls++
			if calls > 1 {
				return nil, errors.New("test-secret-token")
			}
			return []AccountPlan{ap}, nil
		}}
	handler := s.Handler()
	host := "127.0.0.1:8742"
	post := func(host string, body []byte) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/v1/fit", bytes.NewReader(body))
		r.Host = host
		handler.ServeHTTP(w, r)
		return w
	}
	estimate := 5.0
	input := v1.FitRequest{AccountID: ap.Account.ID, EstimatedPoints: &estimate,
		Provenance: v1.Provenance{Source: "test-secret-token", ObservedAt: now, Confidence: v1.ConfidenceEstimated}}
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if w := post("example.test", body); w.Code != http.StatusForbidden {
		t.Fatalf("unexpected host response: %d", w.Code)
	}
	if w := v1Request(handler, http.MethodGet, "/v1/fit", host); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("unexpected GET response: %d", w.Code)
	}
	for _, invalid := range []string{
		`{}`,
		`{"account_id":"account","estimated_points":null,"source":"factory","observed_at":"2026-12-02T18:00:00Z","confidence":"estimated"}`,
		strings.Replace(string(body), `"estimated_points":5`, `"estimated_points":-5`, 1),
		strings.Replace(string(body), `"estimated_points":5`, `"estimated_points":1e999`, 1),
		strings.Replace(string(body), `"estimated_points":5`, `"estimated_points":5,"token":"test-secret-token"`, 1),
		string(body) + ` {}`,
		string(body) + strings.Repeat(" ", 17<<10),
	} {
		w := post(host, []byte(invalid))
		if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "test-secret-token") {
			t.Fatalf("invalid request: %d %s", w.Code, w.Body)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid requests triggered %d builds", calls)
	}
	capacityPath := "/v1/capacity?account=" + ap.Account.ID
	before := v1Request(handler, http.MethodGet, capacityPath, host)
	capacity := v1Decode[[]v1.Capacity](t, before)
	for i := 0; i < 100; i++ {
		w := post(host, body)
		got := v1Decode[v1.FitResponse](t, w)
		encoded := w.Body.String()
		if got.AccountID != ap.Account.ID || got.WindowPoints != capacity[0].WindowPoints ||
			!strings.Contains(encoded, `"fits":null`) || got.Margin == nil ||
			w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("fit response: %s", w.Body)
		}
		for _, forbidden := range []string{"credential", "token", "secret", "password", "configdir", "config_dir",
			"snapshot", "keychain", "servicename", "service_name", "path", "/private/", "auth.json"} {
			if strings.Contains(strings.ToLower(encoded), forbidden) {
				t.Fatalf("fit response exposes %q", forbidden)
			}
		}
	}
	if after := v1Request(handler, http.MethodGet, capacityPath, host); !bytes.Equal(before.Body.Bytes(), after.Body.Bytes()) || calls != 1 {
		t.Fatalf("capacity changed or cache rebuilt: %d builds", calls)
	}
	unknownInput := strings.ReplaceAll(strings.Replace(string(body), `"estimated_points":5`, `"estimated_points":null`, 1),
		`"confidence":"estimated"`, `"confidence":"unknown"`)
	if w := post(host, []byte(unknownInput)); v1Decode[v1.FitResponse](t, w).Margin != nil {
		t.Fatalf("expected unknown consumption: %s", w.Body)
	}
	missing := bytes.Replace(body, []byte(ap.Account.ID), []byte("absent"), 1)
	if w := post(host, missing); w.Code != http.StatusNotFound {
		t.Fatalf("missing account: %d %s", w.Code, w.Body)
	}
	now = now.Add(time.Minute)
	stale := post(host, body)
	result := v1Decode[v1.FitResponse](t, stale)
	if calls != 2 || result.Fits != nil || result.Margin != nil || result.Confidence != v1.ConfidenceUnknown ||
		!strings.Contains(stale.Body.String(), `"margin":null`) || strings.Contains(stale.Body.String(), "test-secret-token") {
		t.Fatalf("failed refresh: %d builds, response %s", calls, stale.Body)
	}
}
