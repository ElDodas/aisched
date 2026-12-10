package v1test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/api/v1"
)

func ptr[T any](value T) *T { return &value }

func fixtureState() State {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	provenance := v1.Provenance{Source: "test-quota", ObservedAt: now.Add(-time.Hour), Confidence: v1.ConfidenceConfirmed}
	account := Account{
		Account: v1.Account{ID: "codex", Provider: "codex", Plan: "plus", Owner: "self", Policy: "maximize"},
		Windows: []v1.Window{
			{Kind: "session", Scope: "all", DurationSeconds: 18000, RemainingPercent: 100, Provenance: provenance},
			{Kind: "weekly", Scope: "all", DurationSeconds: 604800, UsedPercent: 30, RemainingPercent: 70,
				Started: true, ResetAt: ptr(now.Add(96 * time.Hour)), Provenance: provenance},
		},
		WindowPoints: v1.WindowPoints{Value: 20, Provenance: v1.Provenance{Source: "configuration"}},
	}
	other := (State{Accounts: []Account{account}}).clone().Accounts[0]
	other.ID, other.Provider, other.Plan = "claude", "claude", "pro"
	return State{Now: now, Accounts: []Account{account, other}}
}

func requestProof(s *Server) v1.Provenance {
	return v1.Provenance{Source: "factory-test", ObservedAt: s.Now(), Confidence: v1.ConfidenceEstimated}
}

func TestStateRoundTrip(t *testing.T) {
	state := fixtureState()
	main, mixed := &state.Accounts[0], &state.Accounts[1]
	since := state.Now.Add(-48 * time.Hour)
	main.AuthStatus = v1.AuthRequired
	main.Auth = &v1.AuthState{Status: v1.AuthRequired, Since: &since, Reason: "expired",
		Provenance: v1.Provenance{Source: "test-auth", ObservedAt: since, Confidence: v1.ConfidenceConfirmed}}
	mixed.AuthStatus = v1.AuthUnknown
	mixed.Policy, mixed.ReservedPoints = "mixed", ptr(60.0)
	mixed.WindowPoints = v1.WindowPoints{Value: 16, IntervalMin: ptr(14.0), IntervalMax: ptr(18.0), Windows: 4,
		Provenance: v1.Provenance{Source: "observation", ObservedAt: state.Now.Add(-2 * time.Hour), Confidence: v1.ConfidenceEstimated}}
	main.Windows[1].Source = "test-weekly"
	main.Windows[1].ObservedAt = state.Now.Add(-2 * time.Hour)
	main.Windows[0].Started, main.Windows[0].ResetAt = true, ptr(state.Now.Add(3*time.Hour))
	main.Windows[0].UsedPercent, main.Windows[0].RemainingPercent = 25, 75
	inventoryProof := v1.Provenance{Source: "test-resets", ObservedAt: state.Now.Add(-time.Hour), Confidence: v1.ConfidenceConfirmed}
	mixed.Inventory = &v1.ResetInventory{AccountID: mixed.ID, Provenance: inventoryProof, Credits: []v1.ResetCredit{
		{ID: "credit", Title: "Extra", Status: "available", GrantedAt: state.Now.Add(-24 * time.Hour),
			ExpiresAt: state.Now.Add(72 * time.Hour), ResetsLeft: ptr(1), ResetsTotal: ptr(2),
			ApplicableNow: ptr(false), UsableNow: ptr(true), Provenance: inventoryProof},
	}}
	s := New(t, state)
	client := s.Client()
	accounts, err := client.Accounts(t.Context())
	if err != nil || len(accounts) != 2 || !reflect.DeepEqual(accounts[0], main.Account) ||
		!reflect.DeepEqual(accounts[1], mixed.Account) {
		t.Fatalf("accounts = %+v, %v", accounts, err)
	}
	for _, a := range state.Accounts {
		capacity, err := client.Capacity(t.Context(), a.ID)
		wantPoints := a.WindowPoints
		if wantPoints.Source == "configuration" {
			wantPoints.ObservedAt, wantPoints.Confidence = state.Now, v1.ConfidenceEstimated
		}
		want := v1.Capacity{AccountID: a.ID, Windows: a.Windows, WindowPoints: wantPoints}
		if err != nil || len(capacity) != 1 || !reflect.DeepEqual(capacity[0], want) {
			t.Fatalf("capacity(%s) = %+v, %v; want %+v", a.ID, capacity, err, want)
		}
	}
	resets, err := client.Resets(t.Context(), mixed.ID)
	if err != nil || len(resets) != 1 || !reflect.DeepEqual(resets[0], *mixed.Inventory) {
		t.Fatalf("resets = %+v, %v; want %+v", resets, err, *mixed.Inventory)
	}
	resets, err = client.Resets(t.Context(), main.ID)
	if err != nil || len(resets) != 1 || resets[0].Credits != nil || resets[0].Confidence != v1.ConfidenceUnknown {
		t.Fatalf("unknown inventory = %+v, %v", resets, err)
	}
	if got := fitMargin(t, client, main.ID, 2, requestProof(s)); got != [3]float64{13, 13, 13} {
		t.Fatalf("configured margin = %v", got)
	}
	if got := fitMargin(t, client, mixed.ID, 2, requestProof(s)); got != [3]float64{8, 8, 8} {
		t.Fatalf("mixed margin = %v", got)
	}
}

func TestRiskUsesEngineAndUpdate(t *testing.T) {
	state := fixtureState()
	a := &state.Accounts[0]
	a.Windows[0].Started, a.Windows[0].ResetAt = true, ptr(state.Now.Add(4*time.Hour))
	a.Windows[0].UsedPercent = 100
	// No queda uso previo que recuperar ni cabe otra sesión antes de caducar.
	a.Windows[1].UsedPercent = 0
	expiry := state.Now.Add(time.Hour)
	a.Inventory = &v1.ResetInventory{Provenance: a.Windows[0].Provenance, Credits: []v1.ResetCredit{
		{ID: "last-chance", Status: "available", GrantedAt: state.Now.Add(-time.Hour), ExpiresAt: expiry},
	}}
	s := New(t, state)
	client := s.Client()
	risk, err := client.Risk(t.Context())
	if err != nil || len(risk) != 2 {
		t.Fatalf("risk = %+v, %v", risk, err)
	}
	var codex v1.AccountRisk
	for _, r := range risk {
		if r.AccountID == "codex" {
			codex = r
		}
	}
	if len(codex.Credits) != 1 || len(codex.WeeklyLoss) == 0 || codex.Source != "plan" {
		t.Fatalf("codex risk = %+v", codex)
	}
	got := codex.Credits[0]
	if got.CreditID != "last-chance" || got.Status != "no_salvable" ||
		got.AtRiskPercent != 100 || !got.UsefulExpiry.Equal(expiry) {
		t.Fatalf("credit risk = %+v", got)
	}
	s.Update(func(state *State) { state.Accounts[0].Windows[0].UsedPercent = 50 })
	if got := fitMargin(t, client, "codex", 0, requestProof(s)); got != [3]float64{10, 10, 10} {
		t.Fatalf("margin after update at the same clock time = %v", got)
	}
}

func TestRiskKeepsConservativeValueAndReportsCeiling(t *testing.T) {
	state := fixtureState()
	state.Now = time.Date(2026, 12, 10, 4, 26, 0, 0, time.UTC)
	state.Accounts = state.Accounts[:1]
	a := &state.Accounts[0]
	a.WindowPoints.Value = 20
	a.Windows[0].Started = true
	a.Windows[0].UsedPercent = 20
	a.Windows[0].ResetAt = ptr(state.Now.Add(4*time.Hour + 34*time.Minute))
	a.Windows[1].UsedPercent = 2
	a.Windows[1].ResetAt = ptr(state.Now.AddDate(0, 0, 7))
	a.Inventory = &v1.ResetInventory{Provenance: a.Windows[0].Provenance, Credits: []v1.ResetCredit{
		{ID: "expiry-day", Status: "available", GrantedAt: state.Now.Add(-time.Hour),
			ExpiresAt: time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)},
	}}
	s := New(t, state)
	client := s.Client()
	risk, err := client.Risk(t.Context())
	if err != nil || len(risk) != 1 || len(risk[0].Credits) != 1 {
		t.Fatalf("risk = %+v, %v", risk, err)
	}
	got := risk[0].Credits[0]
	if math.Abs(got.Value-38) > 1e-9 || got.AtRiskPercent != 100-got.Value || math.Abs(got.ValueAtCeiling-58) > 1e-9 {
		t.Fatalf("credit risk = %+v", got)
	}
	res, err := client.HTTPClient.Get(client.BaseURL + "/v1/risk")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var raw []struct {
		Credits []map[string]json.RawMessage `json:"credits"`
	}
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || len(raw) != 1 || len(raw[0].Credits) != 1 || raw[0].Credits[0]["value_at_ceiling"] == nil {
		t.Fatalf("status = %d, risk JSON = %v", res.StatusCode, raw)
	}
}

func TestReservationLifecycle(t *testing.T) {
	s := New(t, fixtureState())
	client, proof := s.Client(), requestProof(s)
	before := fitMargin(t, client, "codex", 2, proof)
	held := hold(t, client, "codex", 4, 3600, proof)
	if got := fitMargin(t, client, "codex", 2, proof); got != [3]float64{before[0] - 4, before[1] - 4, before[2] - 4} {
		t.Fatalf("held margin = %v, original = %v", got, before)
	}
	assertHeld(t, client, "codex", held, 4)
	released, err := client.ReleaseReservation(t.Context(), held)
	if err != nil || released.State != "released" || released.ID != held {
		t.Fatalf("release = %+v, %v", released, err)
	}
	retry, err := client.ReleaseReservation(t.Context(), held)
	if err != nil || !reflect.DeepEqual(retry, released) {
		t.Fatalf("release retry = %+v, %v", retry, err)
	}
	assertHeld(t, client, "codex", "", 0)
	if got := fitMargin(t, client, "codex", 2, proof); got != before {
		t.Fatalf("released margin = %v, want %v", got, before)
	}
	assertEventCounts(t, s, 2, 0)
}

func TestReservationConflictsWriteNothing(t *testing.T) {
	state := fixtureState()
	state.Accounts[1].WindowPoints = v1.WindowPoints{}
	s := New(t, state)
	client, proof := s.Client(), requestProof(s)
	for _, tc := range []struct {
		account string
		points  float64
		fits    *bool
	}{{"codex", 25, ptr(false)}, {"claude", 1, nil}} {
		t.Run(tc.account, func(t *testing.T) {
			got, err := client.HoldReservation(t.Context(), v1.ReservationRequest{
				AccountID: tc.account, Points: tc.points, TTLSeconds: 3600, Provenance: proof,
			})
			assertHTTPError(t, err, http.StatusConflict)
			if got.AccountID != tc.account || !reflect.DeepEqual(got.Fits, tc.fits) ||
				got.ID != nil || got.State != nil || got.ExpiresAt != nil {
				t.Fatalf("conflict = %+v, want Fits %v and no reservation", got, tc.fits)
			}
			if tc.fits == nil && (got.WindowPoints.Source != "inherited_seed" ||
				got.WindowPoints.Value != 13 || !got.WindowPoints.ObservedAt.IsZero()) {
				t.Fatalf("seed window points = %+v", got.WindowPoints)
			}
			assertHeld(t, client, tc.account, "", 0)
			assertEventCounts(t, s, 0, 0)
		})
	}
}

func TestReservationExpiryUsesClockWithoutWrites(t *testing.T) {
	s := New(t, fixtureState())
	client, proof := s.Client(), requestProof(s)
	before := fitMargin(t, client, "codex", 2, proof)
	result, err := client.HoldReservation(t.Context(), v1.ReservationRequest{
		AccountID: "codex", Points: 4, TTLSeconds: 86400, Provenance: proof,
	})
	expires := s.Now().Add(6 * time.Hour)
	if err != nil || result.ID == nil || result.ExpiresAt == nil || !result.ExpiresAt.Equal(expires) {
		t.Fatalf("reservation = %+v, %v; want expiry %v", result, err, expires)
	}
	s.Advance(6*time.Hour - time.Second)
	assertHeld(t, client, "codex", *result.ID, 4)
	assertEventCounts(t, s, 1, 0)
	s.Advance(2 * time.Second)
	assertHeld(t, client, "codex", "", 0)
	if s.Now() != expires.Add(time.Second) {
		t.Fatalf("clock = %v", s.Now())
	}
	if got := fitMargin(t, client, "codex", 2, proof); got != before {
		t.Fatalf("expired margin = %v, want %v", got, before)
	}
	assertEventCounts(t, s, 1, 0)
}

func TestConsumptionIdempotencyAndReservation(t *testing.T) {
	s := New(t, fixtureState())
	client, proof := s.Client(), requestProof(s)
	before := fitMargin(t, client, "codex", 0, proof)
	id := hold(t, client, "codex", 4, 3600, proof)
	// Actualizar la instantánea del plan conserva las escrituras de la prueba.
	s.Update(func(state *State) { state.Accounts[0].Plan = "pro" })
	assertHeld(t, client, "codex", id, 4)
	request := v1.ConsumptionRequest{AccountID: "codex", ClientEventID: "work", Points: ptr(3.0),
		ReservationID: &id, Provenance: proof}
	event, created, err := client.RecordConsumption(t.Context(), request)
	if err != nil || !created || event.ID == 0 || !event.CreatedAt.Equal(s.Now()) ||
		!reflect.DeepEqual(event.ConsumptionRequest, request) {
		t.Fatalf("first consumption = %+v, created %t, %v", event, created, err)
	}
	assertHeld(t, client, "codex", "", 0)
	if got := fitMargin(t, client, "codex", 0, proof); got != before {
		t.Fatalf("consumed margin = %v, want %v", got, before)
	}
	retry, created, err := client.RecordConsumption(t.Context(), request)
	if err != nil || created || !reflect.DeepEqual(retry, event) {
		t.Fatalf("retry = %+v, created %t, %v", retry, created, err)
	}
	other := request
	other.AccountID, other.ReservationID = "claude", nil
	second, created, err := client.RecordConsumption(t.Context(), other)
	if err != nil || !created || second.ID == event.ID || second.AccountID != "claude" {
		t.Fatalf("other account = %+v, created %t, %v", second, created, err)
	}
	closed := request
	closed.ClientEventID = "new-work"
	if _, created, err := client.RecordConsumption(t.Context(), closed); created {
		t.Fatal("consumption on closed reservation was created")
	} else {
		assertHTTPError(t, err, http.StatusConflict)
	}
	records, err := client.Consumption(t.Context(), v1.ConsumptionQuery{})
	if err != nil || !reflect.DeepEqual(records, []v1.Consumption{second, event}) {
		t.Fatalf("consumption = %+v, %v", records, err)
	}
	assertEventCounts(t, s, 2, 2)
}

func TestUnknownAccount(t *testing.T) {
	s := New(t, fixtureState())
	client, ctx, proof := s.Client(), t.Context(), requestProof(s)
	const unknown = "missing"
	_, capacity := client.Capacity(ctx, unknown)
	_, resets := client.Resets(ctx, unknown)
	_, fit := client.Fit(ctx, v1.FitRequest{AccountID: unknown, EstimatedPoints: ptr(1.0), Provenance: proof})
	_, holdErr := client.HoldReservation(ctx, v1.ReservationRequest{AccountID: unknown, Points: 1, TTLSeconds: 60, Provenance: proof})
	_, reservations := client.Reservations(ctx, unknown)
	_, record, writeErr := client.RecordConsumption(ctx, v1.ConsumptionRequest{
		AccountID: unknown, ClientEventID: "work", Points: ptr(1.0), Provenance: proof,
	})
	if record {
		t.Fatal("event for an unknown account was created")
	}
	_, consumption := client.Consumption(ctx, v1.ConsumptionQuery{Account: unknown})
	_, release := client.ReleaseReservation(ctx, "missing-reservation")
	for route, err := range map[string]error{
		"capacity": capacity, "resets": resets, "fit": fit, "hold": holdErr,
		"reservations": reservations, "record consumption": writeErr, "consumption": consumption, "release": release,
	} {
		t.Run(route, func(t *testing.T) { assertHTTPError(t, err, http.StatusNotFound) })
	}
	assertEventCounts(t, s, 0, 0)
}

func TestIsolatedWithEmptyHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("AISCHED_DB", home+"/must-not-open.db")
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	state := fixtureState()
	originalReset := *state.Accounts[0].Windows[1].ResetAt
	first, second := New(t, state), New(t, state)
	hold(t, first.Client(), "codex", 4, 3600, requestProof(first))
	first.Advance(time.Minute)
	first.Update(func(state *State) { *state.Accounts[0].Windows[1].ResetAt = state.Now.Add(12 * time.Hour) })
	if second.Now() != state.Now {
		t.Fatalf("second clock = %v, want %v", second.Now(), state.Now)
	}
	assertHeld(t, second.Client(), "codex", "", 0)
	for _, tc := range []struct {
		server *Server
		reset  time.Time
	}{{first, first.Now().Add(12 * time.Hour)}, {second, originalReset}} {
		capacity, err := tc.server.Client().Capacity(t.Context(), "codex")
		if err != nil || len(capacity) != 1 || len(capacity[0].Windows) != 2 ||
			capacity[0].Windows[1].ResetAt == nil || !capacity[0].Windows[1].ResetAt.Equal(tc.reset) {
			t.Fatalf("capacity = %+v, %v; want weekly reset %v", capacity, err, tc.reset)
		}
	}
	files, err := os.ReadDir(home)
	if err != nil || len(files) != 0 {
		t.Fatalf("empty HOME = %v, %v", files, err)
	}
}

func TestNoCollectorDependency(t *testing.T) {
	goList := exec.CommandContext(t.Context(), "go", "list", "-deps", ".")
	goList.Env = append(goList.Environ(), "GOPROXY=off", "GOSUMDB=off")
	output, err := goList.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, output)
	}
	for _, path := range strings.Fields(string(output)) {
		const collect = "github.com/eldodas/aisched/internal/collect"
		if path == collect || strings.HasPrefix(path, collect+"/") {
			t.Errorf("v1test reaches %s through its dependencies", path)
		}
	}
}

func TestRealHostMiddleware(t *testing.T) {
	s := New(t, fixtureState())
	client := s.Client()
	client.BaseURL = "http://example.test:8742"
	_, err := client.Accounts(t.Context())
	assertHTTPError(t, err, http.StatusForbidden)
	_, err = client.HoldReservation(t.Context(), v1.ReservationRequest{
		AccountID: "codex", Points: 1, TTLSeconds: 60, Provenance: requestProof(s),
	})
	assertHTTPError(t, err, http.StatusForbidden)
	assertEventCounts(t, s, 0, 0)
}

func TestStartLoopback(t *testing.T) {
	s := New(t, fixtureState())
	client := s.Start()
	id := hold(t, client, "codex", 4, 3600, requestProof(s))
	assertHeld(t, s.Client(), "codex", id, 4)
}

func fitMargin(t *testing.T, client v1.Client, account string, points float64, proof v1.Provenance) [3]float64 {
	t.Helper()
	got, err := client.Fit(t.Context(), v1.FitRequest{AccountID: account, EstimatedPoints: &points, Provenance: proof})
	if err != nil || got.Margin == nil || got.Fits == nil || !*got.Fits {
		t.Fatalf("fit = %+v, %v; want known positive decision", got, err)
	}
	return [3]float64{got.Margin.Value, got.Margin.IntervalMin, got.Margin.IntervalMax}
}

func hold(t *testing.T, client v1.Client, account string, points float64, ttl int64, proof v1.Provenance) string {
	t.Helper()
	got, err := client.HoldReservation(t.Context(), v1.ReservationRequest{
		AccountID: account, Points: points, TTLSeconds: ttl, Provenance: proof,
	})
	if err != nil || got.ID == nil || *got.ID == "" || got.State == nil || *got.State != "held" ||
		got.Fits == nil || !*got.Fits {
		t.Fatalf("hold = %+v, %v", got, err)
	}
	return *got.ID
}

func assertHeld(t *testing.T, client v1.Client, account, id string, points float64) {
	t.Helper()
	want := 0
	if id != "" {
		want = 1
	}
	active, err := client.Reservations(t.Context(), account)
	if err != nil || len(active) != want || (want == 1 && (active[0].ID != id || active[0].Points != points)) {
		t.Fatalf("active = %+v, %v; want %d reservation(s) with %v points", active, err, want, points)
	}
	capacity, err := client.Capacity(t.Context(), account)
	if err != nil || len(capacity) != 1 || capacity[0].HeldPoints != points || capacity[0].HeldReservations != want {
		t.Fatalf("capacity = %+v, %v; want %d reservation(s) with %v points", capacity, err, want, points)
	}
}

func assertHTTPError(t *testing.T, err error, code int) {
	t.Helper()
	var apiErr *v1.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != code {
		t.Fatalf("error = %v; want *v1.APIError with HTTP %d", err, code)
	}
}

// Las lecturas públicas comprueban el resultado funcional. Este SELECT de solo
// lectura comprueba también que no se añadieron eventos invisibles en la API.
func assertEventCounts(t *testing.T, s *Server, reservations, consumption int) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+s.dbPath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var gotReservations, gotConsumption int
	err = db.QueryRowContext(t.Context(), "SELECT (SELECT count(*) FROM reservation_events), (SELECT count(*) FROM consumption_events)").
		Scan(&gotReservations, &gotConsumption)
	if err != nil || gotReservations != reservations || gotConsumption != consumption {
		t.Fatalf("event counts = %d, %d, %v; want %d, %d", gotReservations, gotConsumption, err, reservations, consumption)
	}
}
