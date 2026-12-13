package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/model"
)

type clientTransport func(*http.Request) (*http.Response, error)

func (f clientTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func requireAPIError(t *testing.T, err error, code int) {
	t.Helper()
	var apiErr *v1.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != code {
		t.Fatalf("want APIError %d, got %v", code, err)
	}
}

func TestV1ClientReservationsAndConsumption(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 123, time.UTC)
	ap := reservationPlan(t, now)
	known := reservationServer(t, filepath.Join(t.TempDir(), "known.db"), func() time.Time { return now }, ap)
	withoutWindows := ap
	withoutWindows.Windows = nil
	unknown := reservationServer(t, filepath.Join(t.TempDir(), "unknown.db"), func() time.Time { return now }, withoutWindows)

	handler := known
	var checkRequest func(*http.Request)
	httpClient := &http.Client{Transport: clientTransport(func(r *http.Request) (*http.Response, error) {
		if checkRequest != nil {
			checkRequest(r)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Result(), nil
	})}
	client := v1.Client{BaseURL: "http://" + reservationHost + "/", HTTPClient: httpClient}
	ctx := context.Background()

	request := reservationInput(ap, now, 3, 60)
	held, err := client.HoldReservation(ctx, request)
	if err != nil || held.ID == nil || held.Fits == nil || !*held.Fits {
		t.Fatalf("hold = %+v, %v", held, err)
	}
	request.Points = 100
	rejected, err := client.HoldReservation(ctx, request)
	requireAPIError(t, err, http.StatusConflict)
	if rejected.Fits == nil || *rejected.Fits || rejected.ID != nil {
		t.Fatalf("rejected hold = %+v", rejected)
	}
	handler = unknown
	request.Points = 1
	undecided, err := client.HoldReservation(ctx, request)
	requireAPIError(t, err, http.StatusConflict)
	if undecided.Fits != nil || undecided.ID != nil || undecided.AccountID != ap.Account.ID {
		t.Fatalf("undecided hold = %+v", undecided)
	}
	handler = known
	active, err := client.Reservations(ctx, ap.Account.ID)
	if err != nil || len(active) != 1 || active[0].ID != *held.ID {
		t.Fatalf("reservations = %+v, %v", active, err)
	}
	_, err = client.Reservations(ctx, "missing")
	requireAPIError(t, err, http.StatusNotFound)
	released, err := client.ReleaseReservation(ctx, *held.ID)
	if err != nil || released.ID != *held.ID || released.State != "released" {
		t.Fatalf("release = %+v, %v", released, err)
	}
	// El identificador con barra debe llegar al mismo handler como un solo segmento.
	checkRequest = func(r *http.Request) {
		if got := r.URL.EscapedPath(); got != reservationPath+"/missing%2F%3F%23" {
			t.Errorf("escaped path = %q", got)
		}
	}
	_, err = client.ReleaseReservation(ctx, "missing/?#")
	requireAPIError(t, err, http.StatusNotFound)
	checkRequest = nil

	event := v1.ConsumptionRequest{
		ClientEventID: "event", AccountID: ap.Account.ID, Points: &request.Points, Provenance: request.Provenance,
	}
	first, created, err := client.RecordConsumption(ctx, event)
	if err != nil || !created || first.ID == 0 {
		t.Fatalf("first record = %+v, %v, %v", first, created, err)
	}
	replayed, created, err := client.RecordConsumption(ctx, event)
	if err != nil || created || replayed.ID != first.ID {
		t.Fatalf("replayed record = %+v, %v, %v", replayed, created, err)
	}
	event.ClientEventID, event.ReservationID = "closed", held.ID
	_, created, err = client.RecordConsumption(ctx, event)
	requireAPIError(t, err, http.StatusConflict)
	if created {
		t.Fatal("conflicting record reported as created")
	}
	event.AccountID = "missing"
	_, _, err = client.RecordConsumption(ctx, event)
	requireAPIError(t, err, http.StatusNotFound)

	bound := now.In(time.FixedZone("test", 3600))
	checkRequest = func(r *http.Request) {
		query := r.URL.Query()
		if query.Get("from") != "2026-12-02T18:00:00.000000123Z" ||
			query.Get("to") != "2026-12-02T18:00:00.000000123Z" || query.Get("limit") != "1" {
			t.Errorf("consumption query = %s", r.URL.RawQuery)
		}
	}
	items, err := client.Consumption(ctx, v1.ConsumptionQuery{Account: ap.Account.ID, From: &bound, To: &bound, Limit: 1})
	if err != nil || len(items) != 1 || items[0].ID != first.ID {
		t.Fatalf("consumption = %+v, %v", items, err)
	}
	checkRequest = nil
	_, err = client.Consumption(ctx, v1.ConsumptionQuery{Account: "missing"})
	requireAPIError(t, err, http.StatusNotFound)
}

func TestClaudeCapacityAcceptsMixedWindowConfidence(t *testing.T) {
	now := time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)
	account := model.Account{ID: "test-claude", Provider: model.Claude, Policy: model.Mixed}
	session := model.NewWindow(model.Session, "all", 4, 5*time.Hour, now.Add(time.Hour), true)
	session.Source, session.CapturedAt = "claude-hud", now
	weekly := model.NewWindow(model.Weekly, "all", 6.4, 7*24*time.Hour, now.Add(48*time.Hour), true)
	weekly.Source, weekly.CapturedAt = "claude-api", now.Add(-time.Minute)
	sample := model.Sample{
		AccountID: account.ID, Provider: account.Provider, Source: "claude-hud",
		Confidence: model.Confirmed, CapturedAt: now, Windows: []model.Window{session, weekly},
	}
	ap := BuildAccountPlan(now, time.UTC, PlanInput{Account: account, Sample: &sample})
	handler := reservationServer(t, filepath.Join(t.TempDir(), "mixed.db"), func() time.Time { return now }, ap)
	client := v1.Client{
		BaseURL: "http://" + reservationHost,
		HTTPClient: &http.Client{Transport: clientTransport(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w.Result(), nil
		})},
	}
	capacity, err := client.Capacity(context.Background(), account.ID)
	if err != nil || len(capacity) != 1 || len(capacity[0].Windows) != 2 {
		t.Fatalf("capacity = %+v, %v", capacity, err)
	}
	windows := capacity[0].Windows
	if windows[0].Source != "claude-hud" || windows[0].Confidence != v1.ConfidenceEstimated ||
		windows[1].Source != "claude-api" || windows[1].Confidence != v1.ConfidenceConfirmed {
		t.Fatalf("capacity window provenance: %+v", windows)
	}

	response := v1Request(handler, http.MethodGet, "/api/plan", reservationHost)
	legacy := v1Decode[struct{ Accounts []AccountPlan }](t, response)
	if len(legacy.Accounts) != 1 || len(legacy.Accounts[0].Windows) != 2 ||
		legacy.Accounts[0].Windows[0].Confidence != model.Estimated ||
		legacy.Accounts[0].Windows[1].Confidence != model.Confirmed {
		t.Fatalf("plan window provenance: %s", response.Body)
	}
}
