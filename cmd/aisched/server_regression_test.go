package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

func TestServerExtractionRegression(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	now := func() time.Time { return at }
	ctx := context.Background()
	dir := t.TempDir()
	snapshot := filepath.Join(dir, "snapshot.json")
	data := v1Fixture(t, "claude-snapshot.json")
	if err := os.WriteFile(snapshot, data, 0600); err != nil {
		t.Fatal(err)
	}
	reserve, midpoint, ceiling := 58.0, 16.0, 20.0
	cfg := config.Config{
		DB: filepath.Join(dir, "sched.db"), Freshness: time.Hour,
		Accounts: []model.Account{
			{ID: "personal", Provider: model.Claude, Plan: "max", Owner: "self", Policy: model.Maximize, Snapshot: snapshot},
			{ID: "mixed", Provider: model.Claude, Plan: "max", Owner: "self", Policy: model.Mixed, Snapshot: snapshot, ReservedPoints: &reserve},
		},
	}
	if err := saveLearned(filepath.Join(dir, "learned.json"), learnedData{
		pointsPerWindow: map[string]plan.WindowCalibration{
			"mixed": {State: plan.ObservedSignal, Points: &midpoint, Confidence: model.Confirmed, Windows: 2,
				Since: at.Add(-24 * time.Hour), CapturedAt: at.Add(-time.Hour),
				Interval: &plan.WindowPointsInterval{Min: 12, Max: &ceiling}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	var status, planText bytes.Buffer
	if err := run(ctx, &status, cfg, now, "text", nil, "", true); err != nil {
		t.Fatal(err)
	}
	if err := runPlan(ctx, &planText, cfg, now, "text", "", options{}); err != nil {
		t.Fatal(err)
	}
	handler, planDB, err := newServeHandler(cfg, now, time.Hour, options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = planDB.Close() })
	request := func(method, path string, input any, want int) []byte {
		t.Helper()
		var body []byte
		if input != nil {
			var err error
			body, err = json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:8742"+path, bytes.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.Bytes()
	}
	provenance := v1.Provenance{Source: "factory", Confidence: v1.ConfidenceEstimated, ObservedAt: at}
	held := v1.ReservationRequest{AccountID: "mixed", Points: 2, TTLSeconds: 3600, Provenance: provenance}
	heldPayload, err := json.Marshal(held)
	if err != nil {
		t.Fatal(err)
	}
	// Se inserta la reserva con un ID fijo, porque el endpoint genera un ID aleatorio.
	db, err := sql.Open("sqlite", cfg.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `INSERT INTO reservation_events
		(reservation_id, account_id, event, points, expires_at, created_at, payload)
		VALUES ('regression-held', ?, 'held', ?, ?, ?, ?)`, held.AccountID, held.Points,
		at.Add(time.Hour).UnixNano(), at.UnixNano(), string(heldPayload)); err != nil {
		t.Fatal(err)
	}
	spent, estimate := 1.0, 8.0
	event := v1.ConsumptionRequest{ClientEventID: "regression-event", AccountID: "mixed", Points: &spent, Provenance: provenance}
	request(http.MethodPost, "/v1/consumption", event, http.StatusCreated)
	fit := v1.FitRequest{AccountID: "mixed", EstimatedPoints: &estimate, Provenance: provenance}

	indexHTML, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if got := request(http.MethodGet, "/", nil, http.StatusOK); !bytes.Equal(got, indexHTML) {
		t.Fatal("embedded web differs from web/index.html")
	}

	outputs := map[string][]byte{
		"api-plan.json":     request(http.MethodGet, "/api/plan", nil, http.StatusOK),
		"accounts.json":     request(http.MethodGet, "/v1/accounts", nil, http.StatusOK),
		"capacity.json":     request(http.MethodGet, "/v1/capacity", nil, http.StatusOK),
		"resets.json":       request(http.MethodGet, "/v1/resets", nil, http.StatusOK),
		"risk.json":         request(http.MethodGet, "/v1/risk", nil, http.StatusOK),
		"reservations.json": request(http.MethodGet, "/v1/reservations", nil, http.StatusOK),
		"consumption.json":  request(http.MethodGet, "/v1/consumption", nil, http.StatusOK),
		"fit.json":          request(http.MethodPost, "/v1/fit", fit, http.StatusOK),
		"plan.txt":          planText.Bytes(),
		"status.txt":        status.Bytes(),
	}
	// Las salidas del plan excluyen la apertura de las 21:50: cinco horas de
	// gasto efectivo no caben antes de medianoche. También sube la pérdida de cuota.
	for name, got := range outputs {
		path := filepath.Join("testdata", "server-regression", name)
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s\ngot:  %q\nwant: %q", name, got, want)
		}
	}
}

func v1Fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "internal", "collect", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestServeReloadsAvailability(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	file, snapshot := filepath.Join(dir, "config.toml"), filepath.Join(dir, "snapshot.json")
	write := func(path string, value []byte) {
		t.Helper()
		if err := os.WriteFile(path, value, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(snapshot, v1Fixture(t, "claude-snapshot.json"))
	write(file, []byte("[availability]\nweekdays = [\"09:00-20:00\"]\nweekend_mode = \"never\"\n"))
	cfg := config.Config{
		File: file, DB: filepath.Join(dir, "test.db"), Freshness: 24 * time.Hour,
		Accounts: []model.Account{
			{ID: "personal", Provider: model.Claude, Plan: "max", Owner: "self", Policy: model.Maximize, Snapshot: snapshot},
		},
	}
	handler, db, err := newServeHandler(cfg, func() time.Time { return at }, time.Hour, options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	check := func(hour int, fillTime time.Duration, warning bool) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8742/api/plan", nil))
		var result struct {
			Accounts []struct {
				Warnings []string
				Report   struct {
					Params   struct{ DayStart, FillTime time.Duration }
					Calendar plan.Timeline `json:"calendar_no_redeem"`
				}
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); w.Code != http.StatusOK || err != nil || len(result.Accounts) != 1 {
			t.Fatalf("plan response status %d, decode error %v", w.Code, err)
		}
		got := result.Accounts[0]
		if got.Report.Params.DayStart != time.Duration(hour)*time.Hour {
			t.Fatalf("band begins at %v, want %d:00", got.Report.Params.DayStart, hour)
		}
		if got.Report.Params.FillTime != fillTime {
			t.Fatalf("effective fill time = %v, want %v", got.Report.Params.FillTime, fillTime)
		}
		for _, slot := range got.Report.Calendar.Slots {
			if !slot.Current && slot.Start.Hour() < hour {
				t.Fatalf("opening before the configured band: %v", slot.Start)
			}
		}
		if has := strings.Contains(strings.Join(got.Warnings, "\n"), "última disponibilidad válida"); has != warning {
			t.Fatalf("warnings = %v, want availability warning: %v", got.Warnings, warning)
		}
	}
	check(9, 5*time.Hour, false)
	write(file, []byte("[availability]\nweekdays = [\"12:00-20:00\"]\nweekend_mode = \"never\"\nfill_time = \"4h\"\n"))
	at = at.Add(5 * time.Minute)
	check(12, 4*time.Hour, false)
	write(file, []byte("[availability]\nweekdays = [\"broken\"]\n"))
	at = at.Add(5 * time.Minute)
	check(12, 4*time.Hour, true)
}
