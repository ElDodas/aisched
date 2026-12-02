package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLoopbackOnly(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:8742", "localhost:8742", "[::1]:8742"} {
		if err := loopbackOnly(ok); err != nil {
			t.Fatalf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:8742", ":8742", "192.168.1.10:8742", "example.com:8742", "8742"} {
		if err := loopbackOnly(bad); err == nil {
			t.Fatalf("%s accepted: account data would leave the machine", bad)
		}
	}
}

func TestPlanEndpointCachesAndKeepsLastGood(t *testing.T) {
	clock := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	calls, fail := 0, false
	s := &planServer{now: func() time.Time { return clock }, refresh: time.Minute,
		build: func(context.Context) ([]accountPlan, error) {
			calls++
			if fail {
				return nil, context.DeadlineExceeded
			}
			return []accountPlan{}, nil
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
