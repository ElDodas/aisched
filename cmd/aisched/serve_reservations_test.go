package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

const reservationPath = "/v1/reservations"
const reservationHost = "127.0.0.1:8742"

func reservationPlan(t *testing.T, now time.Time) accountPlan {
	t.Helper()
	ap := fitPlan(t, now)
	for i, w := range ap.Windows {
		if w.Kind == model.Weekly && w.Scope == "all" {
			weekly := model.NewWindow(w.Kind, w.Scope, w.UsedPercent, w.Duration, now.Add(24*time.Hour), true)
			weekly.Source, weekly.CapturedAt = w.Source, w.CapturedAt
			ap.Windows[i] = weekly
		}
	}
	value := 16.0
	ap.Account.PointsPerWindow = &value
	_, ap.WindowPoints = accountParams(ap.Account, plan.WindowCalibration{})
	return ap
}

func openTestStore(t *testing.T, path string) *store.Store {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func reservationServer(t *testing.T, path string, now func() time.Time, ap accountPlan) http.Handler {
	t.Helper()
	c := config.Config{DB: path, Accounts: []model.Account{ap.Account}, ServeAllowedHosts: []string{"mac.example.ts.net:8742"}}
	server, err := newServer(c, now, time.Hour, options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.db.Close() })
	server.build = func(context.Context) ([]accountPlan, error) {
		return []accountPlan{ap}, nil
	}
	return server.handler()
}

func reservationInput(ap accountPlan, now time.Time, points float64, ttl int64) v1.ReservationRequest {
	return v1.ReservationRequest{
		AccountID: ap.Account.ID, Points: points, TTLSeconds: ttl, Project: "factory", Task: "review",
		Provenance: v1.Provenance{Source: "factory", ObservedAt: now, Confidence: v1.ConfidenceEstimated},
	}
}

func reservationPost(handler http.Handler, path, host string, body []byte) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	r.Host = host
	handler.ServeHTTP(w, r)
	return w
}

func reservationJSON(t *testing.T, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func reservationResponse(t *testing.T, w *httptest.ResponseRecorder, status int) v1.ReservationResponse {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, want %d: %s", w.Code, status, w.Body)
	}
	var result v1.ReservationResponse
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func reservationEventCount(t *testing.T, path string, want int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got int
	if err := db.QueryRow("SELECT COUNT(*) FROM reservation_events").Scan(&got); err != nil || got != want {
		t.Fatalf("reservation events = %d, want %d (%v)", got, want, err)
	}
}

// Dos servidores comparten el archivo. SQLite serializa las reservas entre ambos.
func TestV1ReservationConcurrentHold(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	ap := reservationPlan(t, now)
	path := filepath.Join(t.TempDir(), "sched.db")
	body := reservationJSON(t, reservationInput(ap, now, 6, 60))
	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		handler := reservationServer(t, path, func() time.Time { return now }, ap)
		go func() {
			<-start
			responses <- reservationPost(handler, reservationPath, reservationHost, body)
		}()
	}
	close(start)
	statuses := map[int]int{}
	for range 2 {
		w := <-responses
		statuses[w.Code]++
		switch w.Code {
		case http.StatusCreated:
			out := reservationResponse(t, w, http.StatusCreated)
			if out.ID == nil || *out.ID == "" || out.State == nil || *out.State != "held" ||
				out.Fits == nil || !*out.Fits || out.Margin == nil || out.Margin.Value != 2 {
				t.Fatalf("created: %s", w.Body)
			}
		case http.StatusConflict:
			out := reservationResponse(t, w, http.StatusConflict)
			if out.ID != nil || out.State != nil || out.ExpiresAt != nil || out.Fits == nil || *out.Fits ||
				out.Margin == nil || out.Margin.IntervalMax != -4 {
				t.Fatalf("conflict: %s", w.Body)
			}
		default:
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
	}
	if statuses[201] != 1 || statuses[409] != 1 {
		t.Fatalf("statuses: %v", statuses)
	}
	reservationEventCount(t, path, 1)
}

func TestV1ReservationLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	ap := reservationPlan(t, now)
	ap.Account.PointsPerWindow = nil
	value, ceiling := 16.0, 20.0
	_, ap.WindowPoints = accountParams(ap.Account, plan.WindowCalibration{
		State: plan.ObservedSignal, Points: &value, Confidence: model.Confirmed, CapturedAt: now,
		Windows: 2, Interval: &plan.WindowPointsInterval{Min: 12, Max: &ceiling},
	})
	path := filepath.Join(t.TempDir(), "sched.db")
	clock := func() time.Time { return now }
	handler := reservationServer(t, path, clock, ap)
	fit := func() [3]float64 {
		points := 1.0
		input := v1.FitRequest{AccountID: ap.Account.ID, EstimatedPoints: &points,
			Provenance: reservationInput(ap, now, points, 1).Provenance}
		body := reservationJSON(t, input)
		got := v1Decode[v1.FitResponse](t, reservationPost(handler, "/v1/fit", reservationHost, body))
		if got.Margin == nil {
			t.Fatal("expected a known margin")
		}
		return [3]float64{got.Margin.Value, got.Margin.IntervalMin, got.Margin.IntervalMax}
	}
	capacity := func() v1.Capacity {
		return v1Decode[[]v1.Capacity](t, v1Request(handler, http.MethodGet,
			"/v1/capacity?account="+ap.Account.ID, reservationHost))[0]
	}
	hold := func(points float64, ttl int64) string {
		body := reservationJSON(t, reservationInput(ap, now, points, ttl))
		result := reservationResponse(t, reservationPost(handler, reservationPath, reservationHost, body), http.StatusCreated)
		if result.ID == nil {
			t.Fatal("missing reservation ID")
		}
		return *result.ID
	}
	list := func(accountID string) []v1.Reservation {
		return v1Decode[[]v1.Reservation](t, v1Request(handler, http.MethodGet, reservationPath+"?account="+accountID, reservationHost))
	}
	release := func(id string) *httptest.ResponseRecorder {
		return v1Request(handler, http.MethodDelete, reservationPath+"/"+id, reservationHost)
	}

	baseline := fit()
	expiring := hold(3, 10)
	if got := fit(); got != [3]float64{baseline[0] - 3, baseline[1] - 3, baseline[2] - 3} {
		t.Fatalf("margin with a hold = %v, baseline = %v", got, baseline)
	}
	if got := capacity(); got.HeldPoints != 3 || got.HeldReservations != 1 {
		t.Fatalf("capacity with a hold: %+v", got)
	}
	released := hold(2, 60)
	handler = reservationServer(t, path, clock, ap)
	for range 2 {
		if got := v1Decode[v1.Reservation](t, release(released)); got.State != "released" || got.ID != released {
			t.Fatalf("release: %+v", got)
		}
	}
	if w := release("missing"); w.Code != http.StatusNotFound {
		t.Fatalf("unknown ID: %d %s", w.Code, w.Body)
	}
	if got := list(ap.Account.ID); len(got) != 1 || got[0].ID != expiring || got[0].Points != 3 ||
		!got[0].ExpiresAt.Equal(now.Add(10*time.Second)) || got[0].Project != "factory" || got[0].Task != "review" ||
		got[0].State != "held" || got[0].Source != "factory" {
		t.Fatalf("active list: %+v", got)
	}
	if w := v1Request(handler, http.MethodGet, reservationPath+"?account=other", reservationHost); w.Code != http.StatusNotFound {
		t.Fatalf("unknown account: %d %s", w.Code, w.Body)
	}
	reservationEventCount(t, path, 3)

	now = now.Add(10 * time.Second)
	if got := fit(); got != baseline {
		t.Fatalf("margin after expiry = %v, want %v", got, baseline)
	}
	if got := capacity(); got.HeldPoints != 0 || got.HeldReservations != 0 {
		t.Fatalf("capacity after expiry: %+v", got)
	}
	if got := list(""); len(got) != 0 {
		t.Fatalf("active list after expiry: %+v", got)
	}
	if got := v1Decode[v1.Reservation](t, release(expiring)); got.State != "expired" {
		t.Fatalf("release expired: %+v", got)
	}
	if got := v1Decode[v1.Reservation](t, release(released)); got.State != "released" {
		t.Fatalf("closed reservation after expiry: %+v", got)
	}
	reservationEventCount(t, path, 3)
}

func TestV1ReservationTTL(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 123, time.UTC)
	for _, tt := range []struct {
		name      string
		requested int64
		reset     time.Duration
		started   bool
		want      time.Duration
	}{
		{"requested", 90, 24 * time.Hour, true, 90 * time.Second},
		{"six hours", 30 * 24 * 3600, 24 * time.Hour, true, 6 * time.Hour},
		{"weekly reset", 30 * 24 * 3600, 30 * time.Minute, true, 30 * time.Minute},
		{"unstarted weekly", 30 * 24 * 3600, 30 * time.Minute, false, 6 * time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ap := reservationPlan(t, now)
			for i, w := range ap.Windows {
				if w.Kind == model.Weekly && w.Scope == "all" {
					weekly := model.NewWindow(w.Kind, w.Scope, w.UsedPercent, w.Duration, now.Add(tt.reset), tt.started)
					weekly.Source, weekly.CapturedAt = w.Source, w.CapturedAt
					ap.Windows[i] = weekly
				}
			}
			handler := reservationServer(t, filepath.Join(t.TempDir(), "sched.db"), func() time.Time { return now }, ap)
			body := reservationJSON(t, reservationInput(ap, now, 2, tt.requested))
			result := reservationResponse(t, reservationPost(handler, reservationPath, reservationHost, body), http.StatusCreated)
			if result.ExpiresAt == nil || !result.ExpiresAt.Equal(now.Add(tt.want)) {
				t.Fatalf("expiry = %v, want %v", result.ExpiresAt, now.Add(tt.want))
			}
		})
	}
}

func TestV1ReservationUnknownCapacity(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	for name, change := range map[string]func(*accountPlan){
		"missing windows": func(ap *accountPlan) { ap.Windows = nil },
		"uncertain fit": func(ap *accountPlan) {
			ap.Account.PointsPerWindow = nil
			_, ap.WindowPoints = accountParams(ap.Account, plan.WindowCalibration{})
		},
	} {
		t.Run(name, func(t *testing.T) {
			ap := reservationPlan(t, now)
			change(&ap)
			path := filepath.Join(t.TempDir(), "sched.db")
			handler := reservationServer(t, path, func() time.Time { return now }, ap)
			body := reservationJSON(t, reservationInput(ap, now, 1, 60))
			w := reservationPost(handler, reservationPath, reservationHost, body)
			out := reservationResponse(t, w, http.StatusConflict)
			if out.Fits != nil || out.ID != nil || out.State != nil || out.ExpiresAt != nil || !bytes.Contains(w.Body.Bytes(), []byte(`"fits":null`)) {
				t.Fatalf("unknown capacity: %s", w.Body)
			}
			reservationEventCount(t, path, 0)
		})
	}
}

func TestV1ReservationHostAsymmetry(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	ap := reservationPlan(t, now)
	path := filepath.Join(t.TempDir(), "sched.db")
	handler := reservationServer(t, path, func() time.Time { return now }, ap)
	const tailnet = "mac.example.ts.net:8742"
	input := reservationInput(ap, now, 2, 60)
	body := reservationJSON(t, input)
	for _, host := range []string{reservationHost, "localhost:8742", "[::1]:8742"} {
		held := reservationResponse(t, reservationPost(handler, reservationPath, host, body), http.StatusCreated)
		if held.ID == nil {
			t.Fatal("missing ID")
		}
		url := reservationPath + "/" + *held.ID
		if w := v1Request(handler, http.MethodDelete, url, tailnet); w.Code != http.StatusForbidden {
			t.Fatalf("tailnet DELETE = %d", w.Code)
		}
		if w := v1Request(handler, http.MethodDelete, url, host); w.Code != http.StatusOK {
			t.Fatalf("loopback DELETE = %d", w.Code)
		}
	}
	if w := reservationPost(handler, reservationPath, tailnet, body); w.Code != http.StatusForbidden {
		t.Fatalf("tailnet POST = %d", w.Code)
	}
	for _, path := range []string{"/v1/accounts", "/v1/capacity", "/v1/resets", "/v1/risk", reservationPath} {
		if w := v1Request(handler, http.MethodGet, path, tailnet); w.Code != http.StatusOK {
			t.Fatalf("tailnet GET %s = %d: %s", path, w.Code, w.Body)
		}
	}
	fit := reservationJSON(t, v1.FitRequest{AccountID: input.AccountID, EstimatedPoints: &input.Points, Provenance: input.Provenance})
	if w := reservationPost(handler, "/v1/fit", tailnet, fit); w.Code != http.StatusOK {
		t.Fatalf("tailnet fit = %d", w.Code)
	}
	reservationEventCount(t, path, 6)
}

func TestV1ReservationReadDuringHold(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	ap := reservationPlan(t, now)
	h := reservationServer(t, filepath.Join(t.TempDir(), "sched.db"), func() time.Time { return now }, ap)
	for _, path := range []string{reservationPath, "/v1/capacity"} {
		if w := v1Request(h, http.MethodGet, path+"?account=unknown", reservationHost); w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	body := reservationJSON(t, reservationInput(ap, now, 6, 60))
	start := make(chan struct{})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		<-start
		done <- reservationPost(h, reservationPath, reservationHost, body)
	}()
	close(start)
	for range 50 {
		for _, path := range []string{reservationPath, "/v1/capacity"} {
			if w := v1Request(h, http.MethodGet, path+"?account="+ap.Account.ID, reservationHost); w.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", path, w.Code, w.Body)
			}
		}
	}
	reservationResponse(t, <-done, http.StatusCreated)
}
