package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

// Bug: /api/plan emite null en arrays que index.html recorre sin comprobar
// (r.today.slots.map, r.credits.filter, for..of ap.report.credits, credits.length).
// Semana agotada y sin reinicios: la web lanza TypeError y no pinta nada.
func TestReviewPlanJSONHasNoNullArraysForWeb(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
	st := plan.State{Now: now, WeeklyStarted: true, WeeklyUsed: 100, WeeklyReset: now.Add(48 * time.Hour)}
	r := plan.Analyze(st, plan.Defaults(model.Claude, time.Local))
	b, err := json.Marshal([]AccountPlan{{Account: model.Account{ID: "personal-claude", Provider: model.Claude}, Report: &r}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, bad := range []string{`"credits":null`, `"slots":null`} {
		if strings.Contains(s, bad) {
			t.Errorf("JSON contains %s; index.html dereferences it without a null check", bad)
		}
	}
}

// Bug: tras un fallo, cachedAt no avanza, así que cada petición vuelve a recalcular (y a
// consultar las API) en vez de "como mucho una vez por refresh".
func TestReviewPlanEndpointRebuildsOnEveryRequestAfterFailure(t *testing.T) {
	clock := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	calls, fail := 0, false
	s := &Server{now: func() time.Time { return clock }, refresh: 5 * time.Minute,
		build: func(context.Context) ([]AccountPlan, error) {
			calls++
			if fail {
				return nil, errors.New("boom")
			}
			return []AccountPlan{}, nil
		}}
	get := func() {
		s.handlePlan(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/plan", nil))
	}
	get()
	clock, fail = clock.Add(6*time.Minute), true
	for i := 0; i < 5; i++ {
		get()
	}
	if calls > 2 {
		t.Fatalf("after one failed refresh every request rebuilt the plan: %d builds in the same refresh period", calls)
	}
}
