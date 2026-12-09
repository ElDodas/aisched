package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

const consumptionPath = "/v1/consumption"

func TestV1ConsumptionLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	ap := reservationPlan(t, now)
	ap.Account.PointsPerWindow = nil
	value, ceiling := 16.0, 20.0
	_, ap.WindowPoints = AccountParams(ap.Account, plan.WindowCalibration{
		State: plan.ObservedSignal, Points: &value, Confidence: model.Confirmed, CapturedAt: now,
		Windows: 2, Interval: &plan.WindowPointsInterval{Min: 12, Max: &ceiling},
	}, time.Local)
	other := ap.Account
	other.ID = "other"
	path := filepath.Join(t.TempDir(), "sched.db")
	handler := (&Server{
		db: openTestStore(t, path), now: func() time.Time { return now }, refresh: time.Hour,
		accounts:     []model.Account{ap.Account, other},
		allowedHosts: []string{"mac.example.ts.net:8742"},
		build: func(context.Context) ([]AccountPlan, error) {
			return []AccountPlan{ap}, nil
		},
	}).Handler()
	hold := func(ttl int64) *string {
		t.Helper()
		w := reservationPost(handler, reservationPath, reservationHost,
			reservationJSON(t, reservationInput(ap, now, 3, ttl)))
		return reservationResponse(t, w, http.StatusCreated).ID
	}
	capacity := func() v1.Capacity {
		return v1Decode[[]v1.Capacity](t, v1Request(handler, http.MethodGet,
			"/v1/capacity?account="+ap.Account.ID, reservationHost))[0]
	}
	provenance := reservationInput(ap, now, 1, 1).Provenance
	provenance.ObservedAt = now.In(time.FixedZone("test", 3600))
	fit := func() [3]float64 {
		points := 1.0
		request := v1.FitRequest{AccountID: ap.Account.ID, EstimatedPoints: &points, Provenance: provenance}
		w := reservationPost(handler, "/v1/fit", reservationHost, reservationJSON(t, request))
		got := v1Decode[v1.FitResponse](t, w)
		if got.Margin == nil {
			t.Fatal("expected a known margin")
		}
		return [3]float64{got.Margin.Value, got.Margin.IntervalMin, got.Margin.IntervalMax}
	}
	event := v1.ConsumptionRequest{
		ClientEventID: "event", AccountID: ap.Account.ID, Points: new(float64), Provenance: provenance,
		Project: "factory", Task: "review", Model: "codex", Role: "reviewer", EndedAt: &provenance.ObservedAt,
	}
	post := func(host string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := reservationPost(handler, consumptionPath, host, reservationJSON(t, event))
		if w.Code != status {
			t.Fatalf("POST = %d, want %d: %s", w.Code, status, w.Body)
		}
		return w
	}
	reservation := hold(60)
	event.ReservationID = reservation
	before := capacity()
	margin := fit()
	first := post(reservationHost, http.StatusCreated)
	assertV1UTC(t, first, http.StatusCreated)
	var got v1.Consumption
	if err := json.Unmarshal(first.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID == 0 || !got.CreatedAt.Equal(now) || !got.ObservedAt.Equal(event.ObservedAt) ||
		got.EndedAt == nil || !got.EndedAt.Equal(*event.EndedAt) {
		t.Fatalf("consumption dates = %+v", got)
	}
	want := event
	want.ObservedAt = now
	want.EndedAt = &now
	if !reflect.DeepEqual(got.ConsumptionRequest, want) {
		t.Fatalf("consumption = %+v", got)
	}
	event.Project = "changed"
	replay := post(reservationHost, http.StatusOK)
	if replay.Body.String() != first.Body.String() {
		t.Fatalf("replay = %s, original = %s", replay.Body, first.Body)
	}
	after := capacity()
	if before.HeldPoints != 3 || after.HeldPoints != 0 || after.HeldReservations != 0 {
		t.Fatalf("held points = %v to %v", before.HeldPoints, after.HeldPoints)
	}
	if before.WindowPoints.Windows != 2 || !reflect.DeepEqual(before.WindowPoints, after.WindowPoints) {
		t.Fatalf("calibration changed: %+v to %+v", before.WindowPoints, after.WindowPoints)
	}
	if got := fit(); got != [3]float64{margin[0] + 3, margin[1] + 3, margin[2] + 3} {
		t.Fatalf("margin = %v, previously %v", got, margin)
	}
	w := v1Request(handler, http.MethodDelete, reservationPath+"/"+*reservation, reservationHost)
	if got := v1Decode[v1.Reservation](t, w); got.State != "consumed" {
		t.Fatalf("reservation = %+v", got)
	}

	event.AccountID, event.ReservationID = other.ID, nil
	post(reservationHost, http.StatusCreated)
	event.ClientEventID, event.AccountID, event.ReservationID = "terminal", ap.Account.ID, reservation
	post(reservationHost, http.StatusConflict)
	event.ReservationID = hold(1)
	now = now.Add(time.Second)
	post(reservationHost, http.StatusConflict)
	event.ReservationID = nil
	event.Points = nil
	post(reservationHost, http.StatusBadRequest)
	event.Points = new(float64)
	post("mac.example.ts.net:8742", http.StatusForbidden)

	w = v1Request(handler, http.MethodGet, consumptionPath+"?account="+ap.Account.ID, "mac.example.ts.net:8742")
	if records := v1Decode[[]v1.Consumption](t, w); len(records) != 1 || records[0].ID != got.ID {
		t.Fatalf("records = %+v", records)
	}
	w = v1Request(handler, http.MethodGet, consumptionPath+"?account=unknown", reservationHost)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown account = %d", w.Code)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM consumption_events").Scan(&count); err != nil || count != 2 {
		t.Fatalf("consumption rows = %d (%v)", count, err)
	}
}

func TestV1ConsumptionFilters(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	ap := reservationPlan(t, now)
	path := filepath.Join(t.TempDir(), "sched.db")
	handler := (&Server{db: openTestStore(t, path), now: func() time.Time { return now }, accounts: []model.Account{ap.Account}}).Handler()
	input := v1.ConsumptionRequest{
		ClientEventID: "seed", AccountID: ap.Account.ID, Points: new(float64),
		Provenance: reservationInput(ap, now, 1, 1).Provenance,
	}
	body := reservationJSON(t, input)
	if w := reservationPost(handler, consumptionPath, reservationHost, body); w.Code != http.StatusCreated {
		t.Fatalf("seed = %d: %s", w.Code, w.Body)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`WITH RECURSIVE seq(n) AS (
		VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<1004
	) INSERT INTO consumption_events(client_event_id, account_id, points, created_at, payload)
	SELECT CAST(n AS TEXT), ?, 0, ?+n*1000000000, json_set(?, '$.client_event_id', CAST(n AS TEXT)) FROM seq`,
		ap.Account.ID, now.UnixNano(), string(body)); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		query       string
		want        int
		first, last string
	}{
		{"", 100, "1004", "905"},
		{"&limit=1001", 1000, "1004", "5"},
		{"&from=2026-12-02T18:00:01Z&to=2026-12-02T18:00:03Z", 3, "3", "1"},
		{"&from=2026-12-02T18:00:01Z&to=2026-12-02T18:00:03Z&limit=2", 2, "3", "2"},
	} {
		w := v1Request(handler, http.MethodGet, consumptionPath+"?account="+ap.Account.ID+test.query, reservationHost)
		got := v1Decode[[]v1.Consumption](t, w)
		if len(got) != test.want || got[0].ClientEventID != test.first || got[len(got)-1].ClientEventID != test.last {
			t.Fatalf("GET %s: %d rows, expected %d from %s to %s", test.query, len(got), test.want, test.first, test.last)
		}
		for i := 1; i < len(got); i++ {
			if !got[i].CreatedAt.Before(got[i-1].CreatedAt) {
				t.Fatalf("GET %s: unordered rows at index %d", test.query, i)
			}
		}
	}
	for _, query := range []string{"from=invalid", "limit=-1", "to=2026-12-01T18:00:00Z&from=2026-12-02T18:00:00Z"} {
		if w := v1Request(handler, http.MethodGet, consumptionPath+"?"+query, reservationHost); w.Code != http.StatusBadRequest {
			t.Fatalf("GET %s = %d", query, w.Code)
		}
	}
}
