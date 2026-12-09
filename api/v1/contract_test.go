package v1

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func TestPublicContractImports(t *testing.T) {
	packages, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for name, file := range packages["v1"].Files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains("/"+path+"/", "/internal/") || path == "os" || path == "os/exec" {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
}

func TestPublicContractFields(t *testing.T) {
	forbidden := []string{"credential", "token", "secret", "password", "configdir", "snapshot", "path", "keychain", "servicename", "sharedscopeid"}
	seen := map[reflect.Type]bool{}
	var check func(reflect.Type)
	check = func(typ reflect.Type) {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice:
			check(typ.Elem())
		case reflect.Struct:
			if typ.PkgPath() != reflect.TypeFor[Account]().PkgPath() || seen[typ] {
				return
			}
			seen[typ] = true
			for i := 0; i < typ.NumField(); i++ {
				field := typ.Field(i)
				names := strings.ToLower(field.Name + " " + field.Tag.Get("json"))
				names = strings.ReplaceAll(names, "_", "")
				for _, name := range forbidden {
					if strings.Contains(names, name) {
						t.Errorf("%s contains forbidden field %s", typ.Name(), field.Name)
					}
				}
				check(field.Type)
			}
		}
	}
	for _, value := range []any{Account{}, Capacity{}, FitRequest{}, FitResponse{}, ResetInventory{}, AccountRisk{}, Client{}, APIError{}} {
		check(reflect.TypeOf(value))
	}
}

func TestContractJSON(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	w := Window{ResetAt: &now, Provenance: Provenance{"codex-api", now, ConfidenceConfirmed}}
	if err := w.Validate(); err == nil {
		t.Fatal("accepted a provisional reset")
	}
	data, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &w); err == nil {
		t.Fatal("decoded a provisional reset")
	}
	w.ResetAt = nil
	if err := w.Validate(); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(ResetCredit{})
	if err != nil || !strings.Contains(string(body), `"applicable_now":null`) {
		t.Fatalf("unexpected credit JSON: %s (%v)", body, err)
	}
	for _, want := range []Confidence{ConfidenceConfirmed, ConfidenceEstimated, ConfidenceUnknown} {
		raw := strconv.Quote(string(want))
		var confidence Confidence
		if err := json.Unmarshal([]byte(raw), &confidence); err != nil || confidence != want {
			t.Fatalf("confidence %s decoded as %q: %v", raw, confidence, err)
		}
	}
	for _, raw := range []string{`"unexpected"`, `null`} {
		var confidence Confidence
		if err := json.Unmarshal([]byte(raw), &confidence); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func TestClientRejectsInvalidRequestsWithoutTransport(t *testing.T) {
	c := Client{BaseURL: "http://127.0.0.1:8742", HTTPClient: &http.Client{
		Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
			return nil, nil
		}),
	}}
	ctx := context.Background()
	if _, err := c.HoldReservation(ctx, ReservationRequest{}); err == nil {
		t.Error("invalid reservation accepted")
	}
	if _, err := c.ReleaseReservation(ctx, ""); err == nil {
		t.Error("empty reservation id accepted")
	}
	if _, created, err := c.RecordConsumption(ctx, ConsumptionRequest{}); err == nil || created {
		t.Errorf("invalid consumption: created = %v, err = %v", created, err)
	}
	if _, err := c.Consumption(ctx, ConsumptionQuery{Limit: -1}); err == nil {
		t.Error("invalid consumption query accepted")
	}
}

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestClientFit(t *testing.T) {
	estimate := 5.0
	input := FitRequest{AccountID: "example", EstimatedPoints: &estimate, Provenance: Provenance{
		Source: "factory", ObservedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC), Confidence: ConfidenceEstimated,
	}}
	status := http.StatusOK
	c := Client{BaseURL: "http://127.0.0.1:8742/", HTTPClient: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/fit" || r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected fit request: %s %s (%s)", r.Method, r.URL, r.Header.Get("Content-Type"))
		}
		var got FitRequest
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, input) {
			t.Fatalf("unexpected fit body: %+v (%v)", got, err)
		}
		w := httptest.NewRecorder()
		w.WriteHeader(status)
		if status == http.StatusOK {
			io.WriteString(w, `{"account_id":"example","fits":false,"confidence":"estimated"}`)
		}
		return w.Result(), nil
	})}}
	result, err := c.Fit(context.Background(), input)
	if err != nil || result.AccountID != input.AccountID || result.Fits == nil || *result.Fits {
		t.Fatalf("unexpected fit response: %+v (%v)", result, err)
	}
	status = http.StatusNotFound
	_, err = c.Fit(context.Background(), input)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != status {
		t.Fatalf("expected APIError, got %v", err)
	}
	c.HTTPClient.Transport = transportFunc(func(*http.Request) (*http.Response, error) { return nil, syscall.ECONNREFUSED })
	if _, err := c.Fit(context.Background(), input); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}

func exerciseClientHTTP(t *testing.T, c Client) {
	t.Helper()
	ctx := context.Background()
	if _, err := c.Accounts(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Capacity(ctx, "a+b & c"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Risk(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := c.Resets(ctx, "")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 500 || apiErr.Body != "failed to load\n" || errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected APIError, got %v", err)
	}
}

func clientHandler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %s", r.Method)
		}
		switch r.URL.Path {
		case "/v1/accounts", "/v1/risk":
			io.WriteString(w, "[]")
		case "/v1/capacity":
			if got := r.URL.Query().Get("account"); got != "a+b & c" {
				t.Errorf("account = %q", got)
			}
			io.WriteString(w, "[]")
		case "/v1/resets":
			http.Error(w, "failed to load", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func TestClientHTTP(t *testing.T) {
	handler := clientHandler(t)
	c := Client{BaseURL: "http://127.0.0.1:8742/", HTTPClient: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Result(), nil
	})}}
	exerciseClientHTTP(t, c)
	c.HTTPClient.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		return nil, syscall.ECONNREFUSED
	})
	_, err := c.Accounts(context.Background())
	var apiErr *APIError
	if !errors.Is(err, ErrUnavailable) || errors.As(err, &apiErr) {
		t.Fatalf("expected ErrUnavailable on connection refusal, got %v", err)
	}
}

func TestClientTimeout(t *testing.T) {
	for _, timeout := range []time.Duration{0, 20 * time.Millisecond} {
		synctest.Test(t, func(t *testing.T) {
			want := timeout
			if want == 0 {
				want = DefaultTimeout
			}
			c := Client{BaseURL: "http://127.0.0.1:8742", HTTPClient: &http.Client{
				Timeout: timeout,
				Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
					<-r.Context().Done()
					return nil, r.Context().Err()
				}),
			}}
			start := time.Now()
			if _, err := c.Accounts(context.Background()); !errors.Is(err, ErrUnavailable) || time.Since(start) != want {
				t.Fatalf("timeout at %v, want %v: %v", time.Since(start), want, err)
			}
		})
	}
}

func TestClientLoopback(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("loopback bind unavailable: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(clientHandler(t))
	server.Listener = listener
	server.Start()
	defer server.Close()
	c := Client{BaseURL: server.URL}
	exerciseClientHTTP(t, c)
	server.Close()
	if _, err := c.Accounts(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable on closed port, got %v", err)
	}
}
