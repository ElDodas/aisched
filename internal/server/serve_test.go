package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var testWeb = fstest.MapFS{"web/index.html": {Data: []byte("<html></html>")}}

func TestServerRequiresLoopbackHost(t *testing.T) {
	calls := 0
	s := &Server{
		web:     testWeb,
		now:     func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) },
		refresh: time.Minute,
		build: func(context.Context) ([]AccountPlan, error) {
			calls++
			return []AccountPlan{}, nil
		},
	}
	handler := s.Handler()
	for _, tt := range []struct {
		host string
		want int
	}{
		{"ejemplo.test", http.StatusForbidden},
		{"ejemplo.test:8742", http.StatusForbidden},
		{"", http.StatusForbidden},
		{"127.0.0.1", http.StatusForbidden},
		{"127.0.0.2:8742", http.StatusForbidden},
		{"localhost:", http.StatusForbidden},
		{"localhost:http", http.StatusForbidden},
		{"localhost:65536", http.StatusForbidden},
		{"[localhost]:8742", http.StatusForbidden},
		{"[0:0:0:0:0:0:0:1]:8742", http.StatusForbidden},
		{"127.0.0.1:8742", http.StatusOK},
		{"localhost:8742", http.StatusOK},
		{"[::1]:8742", http.StatusOK},
	} {
		for _, path := range []string{"/", "/api/plan"} {
			t.Run(tt.host+path, func(t *testing.T) {
				before := calls
				r := httptest.NewRequest(http.MethodGet, path, nil)
				r.Host = tt.host
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if w.Code != tt.want {
					t.Fatalf("status = %d, want %d", w.Code, tt.want)
				}
				if tt.want == http.StatusForbidden && (calls != before || w.Body.String() != "Forbidden\n") {
					t.Fatalf("invalid host reached application: calls=%d, body=%q", calls, w.Body)
				}
			})
		}
	}
	if calls != 1 {
		t.Fatalf("expected one build for the valid requests, got %d", calls)
	}
}

func TestServerAllowsConfiguredHosts(t *testing.T) {
	for _, tt := range []struct {
		host string
		want int
	}{
		{"mac.example.ts.net:8742", http.StatusOK},
		{"MAC.example.ts.net:8742", http.StatusOK},
		{"mac.example.ts.net", http.StatusForbidden},
		{"mac.example.ts.net:8743", http.StatusForbidden},
		{"mac.example.ts.net:08742", http.StatusForbidden},
		{"evil.mac.example.ts.net:8742", http.StatusForbidden},
		{"mac.example.ts.net.evil.test:8742", http.StatusForbidden},
		{"ejemplo.test:8742", http.StatusForbidden},
	} {
		for _, path := range []string{"/", "/api/plan"} {
			t.Run(tt.host+path, func(t *testing.T) {
				calls := 0
				s := &Server{
					web:          testWeb,
					allowedHosts: []string{"mac.example.ts.net:8742"},
					now:          func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) },
					build: func(context.Context) ([]AccountPlan, error) {
						calls++
						return []AccountPlan{}, nil
					},
				}
				r := httptest.NewRequest(http.MethodGet, path, nil)
				r.Host = tt.host
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, r)
				if w.Code != tt.want {
					t.Fatalf("status = %d, want %d", w.Code, tt.want)
				}
				wantCalls := 0
				if path == "/api/plan" && tt.want == http.StatusOK {
					wantCalls = 1
				}
				if calls != wantCalls {
					t.Fatalf("plan builder called %d times, want %d", calls, wantCalls)
				}
			})
		}
	}
}

// Un cliente HTTPS no escribe el puerto 443 en Host: la entrada "host:443" lo admite sin él.
func TestServerAllowsConfiguredDefaultHTTPSPort(t *testing.T) {
	s := &Server{
		web:          testWeb,
		allowedHosts: []string{"mac.example.ts.net:443"},
		now:          func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) },
		build:        func(context.Context) ([]AccountPlan, error) { return []AccountPlan{}, nil },
	}
	for _, tt := range []struct {
		method, path, host string
		want               int
	}{
		{http.MethodGet, "/", "mac.example.ts.net", http.StatusOK},
		{http.MethodGet, "/", "MAC.example.ts.net", http.StatusOK},
		{http.MethodGet, "/", "mac.example.ts.net:443", http.StatusOK},
		{http.MethodGet, "/", "mac.example.ts.net:8742", http.StatusForbidden},
		{http.MethodGet, "/", "evil.mac.example.ts.net", http.StatusForbidden},
		{http.MethodGet, "/", "", http.StatusForbidden},
		{http.MethodPost, "/v1/reservations", "mac.example.ts.net", http.StatusForbidden},
		{http.MethodPost, "/v1/consumption", "mac.example.ts.net", http.StatusForbidden},
	} {
		t.Run(tt.method+" "+tt.path+" "+tt.host, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.path, nil)
			r.Host = tt.host
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}

func TestPlanEndpointCachesAndKeepsLastGood(t *testing.T) {
	clock := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	calls, fail := 0, false
	s := &Server{now: func() time.Time { return clock }, refresh: time.Minute,
		build: func(context.Context) ([]AccountPlan, error) {
			calls++
			if fail {
				return nil, context.DeadlineExceeded
			}
			return []AccountPlan{}, nil
		}}
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.handlePlan(w, httptest.NewRequest(http.MethodGet, "/api/plan", nil))
		return w
	}
	if w := get(); w.Code != 200 || !strings.Contains(w.Body.String(), `"accounts":[]`) {
		t.Fatalf("first: %d %s", w.Code, w.Body)
	}
	get()
	if calls != 1 {
		t.Fatalf("within refresh the plan must not be rebuilt: %d builds", calls)
	}
	clock, fail = clock.Add(2*time.Minute), true
	w := get()
	var body map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || calls != 2 {
		t.Fatalf("a failed refresh must serve the last good plan: %d, %d builds", w.Code, calls)
	}
}
