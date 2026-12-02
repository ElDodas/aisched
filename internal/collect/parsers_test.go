package collect

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

var frozen = time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/" + name)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func doc(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if e := json.Unmarshal(b, &m); e != nil {
		t.Fatal(e)
	}
	return m
}

func encode(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestCodexAPIFixture(t *testing.T) {
	s, e := ParseCodexAPI(fixture(t, "codex-usage.json"), fixture(t, "codex-resets.json"), frozen)
	if e != nil {
		t.Fatal(e)
	}
	if s.Provider != model.Codex || s.Source != "codex-api" || s.Confidence != model.Confirmed || s.Plan != "plus" || len(s.Windows) != 2 || len(s.ResetCredits) != 2 || *s.ApplicableAvailableCount != 0 {
		t.Fatal(s)
	}
	for _, w := range s.Windows {
		if w.Started {
			t.Fatal("inactive window")
		}
		if _, ok := w.ResetsAt(); ok {
			t.Fatal("provisional reset")
		}
	}
	r := s.ResetCredits[0]
	if r.Title != "Full reset (Weekly + 5 hr)" || r.Status != "available" || r.GrantedAt.Format(time.RFC3339) != "2026-11-12T20:10:09Z" || r.ExpiresAt.Format(time.RFC3339) != "2026-12-12T20:10:09Z" || r.ApplicableNow == nil || *r.ApplicableNow {
		t.Fatal(r)
	}
	u := doc(t, fixture(t, "codex-usage.json"))
	limits := u["rate_limit"].(map[string]any)
	limits["secondary_window"] = nil
	primary := limits["primary_window"].(map[string]any)
	primary["used_percent"] = 10
	u["rate_limit_reset_credits"] = map[string]any{"available_count": 2, "applicable_available_count": 1}
	s, e = ParseCodexAPI(encode(u), fixture(t, "codex-resets.json"), frozen)
	if e != nil || len(s.Windows) != 1 || !s.Windows[0].Started || s.ResetCredits[0].ApplicableNow != nil {
		t.Fatal(s, e)
	}
	for _, pair := range [][2][]byte{{[]byte(`{`), []byte(`{}`)}, {[]byte(`{}`), []byte(`{}`)}, {fixture(t, "codex-usage.json"), []byte(`{"credits":null}`)}} {
		if _, e = ParseCodexAPI(pair[0], pair[1], frozen); e == nil {
			t.Fatal("invalid schema accepted")
		}
	}
	primary["used_percent"] = 101
	if _, e = ParseCodexAPI(encode(u), fixture(t, "codex-resets.json"), frozen); e == nil {
		t.Fatal("invalid percentage accepted")
	}
}

func TestSnapshotDatesAndAbsence(t *testing.T) {
	for _, reset := range []any{float64(1796250240), "2026-12-02T22:24:00Z"} {
		b := encode(map[string]any{"updated_at": "2026-12-02T17:59:00Z", "five_hour": map[string]any{"used_percentage": 0, "resets_at": reset}, "seven_day": map[string]any{"used_percentage": nil}, "model_scoped": []any{map[string]any{"display_name": "Fable", "utilization": 38, "resets_at": reset}}})
		s, e := ParseClaudeSnapshot(b, frozen, 0)
		if e != nil || len(s.Windows) != 2 || s.Stale || s.Source != "claude-hud" {
			t.Fatal(s, e)
		}
		for _, w := range s.Windows {
			if at, ok := w.ResetsAt(); !ok || at.Unix() != 1796250240 {
				t.Fatal(w)
			}
		}
		s, e = ParseClaudeSnapshot(b, frozen.Add(time.Hour), time.Minute)
		if e != nil || !s.Stale {
			t.Fatal(s, e)
		}
	}
	s, e := ParseClaudeSnapshot(fixture(t, "claude-snapshot.json"), frozen, 0)
	if e != nil || !s.Stale || len(s.Windows) != 2 {
		t.Fatal(s, e)
	}
	for _, b := range []string{`{}`, `{"updated_at":"bad"}`, `{"updated_at":true}`, `{"updated_at":"2026-12-02T18:00:00Z","five_hour":{"used_percentage":101}}`} {
		if _, e = ParseClaudeSnapshot([]byte(b), frozen, 0); e == nil {
			t.Fatal("invalid snapshot", b)
		}
	}
	s, e = ParseClaudeSnapshot([]byte(`{"updated_at":"2026-12-02T18:00:00Z","five_hour":{},"seven_day":null}`), frozen, 0)
	if e != nil || len(s.Windows) != 0 {
		t.Fatal("missing became zero", s, e)
	}
}

func TestClaudeAPIFixtureAndCounts(t *testing.T) {
	b := fixture(t, "claude-api-real.json")
	s, e := ParseClaudeAPI(b, frozen)
	if e != nil {
		t.Fatal(e)
	}
	if len(s.Windows) != 2 || len(s.ResetCredits) != 1 || s.AvailableCount == nil ||
		*s.AvailableCount != 1 || len(s.SevenDayBreakdown) == 0 || len(s.Warnings) != 0 {
		t.Fatal(s)
	}
	for i, want := range []struct {
		kind model.WindowKind
		used float64
	}{{model.Session, 64.7}, {model.Weekly, 35.8}} {
		w := s.Windows[i]
		if w.Kind != want.kind || w.Scope != "all" || w.UsedPercent != want.used || w.Source != "claude-api" {
			t.Fatalf("ventana %d: %+v", i, w)
		}
	}
	r := s.ResetCredits[0]
	if r.UsableNow == nil || !*r.UsableNow || r.UseRequiresLimit == nil || *r.UseRequiresLimit || len(r.Scope) != 2 {
		t.Fatal(r)
	}
	for _, test := range []struct {
		name  string
		value any
		count int
	}{
		{"usable_now", false, 1}, {"paused", true, 0}, {"starts_at", "2026-12-04T00:00:00Z", 0}, {"ends_at", "2026-12-01T00:00:00Z", 0}, {"resets_left", float64(0), 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			v := doc(t, b)
			cedar := v["cedar_ember"].(map[string]any)
			grant := cedar["grants"].([]any)[0].(map[string]any)
			grant[test.name] = test.value
			s, e := ParseClaudeAPI(encode(v), frozen)
			if e != nil || *s.AvailableCount != test.count {
				t.Fatal(s, e)
			}
		})
	}
	v := doc(t, b)
	v["cedar_ember"].(map[string]any)["eligible"] = false
	s, e = ParseClaudeAPI(encode(v), frozen)
	if e != nil || *s.AvailableCount != 0 {
		t.Fatal(s, e)
	}
	v["cedar_ember"] = map[string]any{"ineligible_reason": "cli_version"}
	if _, e = ParseClaudeAPI(encode(v), frozen); e == nil || !strings.Contains(e.Error(), "cli_version") {
		t.Fatal(e)
	}
	for _, b := range []string{`{}`, `{"limits":"wrong"}`, `{"five_hour":{"utilization":-1}}`} {
		if _, e = ParseClaudeAPI([]byte(b), frozen); e == nil {
			t.Fatal("invalid API schema", b)
		}
	}
}

func TestClaudeCanonicalAndFallbackWindows(t *testing.T) {
	b := fixture(t, "claude-api-real.json")
	v := doc(t, b)
	v["limits"] = []any{
		map[string]any{"kind": "five_hour", "percent": 24, "percent_precise": 23.6},
		map[string]any{"kind": "weekly", "percent": 31, "percent_precise": 30.4},
		map[string]any{"kind": "weekly_scoped", "scope": "opus", "percent": 5, "resets_at": "2026-12-03T03:00:00Z"},
		map[string]any{"kind": "weekly_scoped", "scope": map[string]any{"model": "sonnet"}, "percent": 6},
		map[string]any{"kind": "weekly_scoped", "scope": map[string]any{"display_name": "Fable"}, "percent": 7},
		map[string]any{"kind": "weekly_scoped", "group": "other", "percent": 8},
		map[string]any{"kind": "unknown", "percent": 99}, map[string]any{"kind": "weekly_scoped", "scope": "missing"},
	}
	s, e := ParseClaudeAPI(encode(v), frozen)
	if e != nil || len(s.Windows) != 6 || s.Windows[2].Scope != "opus" || s.Windows[0].UsedPercent != 23.6 {
		t.Fatal(s, e)
	}
	if _, ok := s.Windows[0].ResetsAt(); !ok {
		t.Fatal("legacy reset fallback")
	}
	if !strings.Contains(strings.Join(s.Warnings, "\n"), `unknown limit kind "unknown"`) {
		t.Fatal(s.Warnings)
	}
	delete(v, "limits")
	v["seven_day_oauth_apps"] = v["seven_day"]
	v["seven_day"] = nil
	v["seven_day_opus"] = map[string]any{"utilization": 0, "resets_at": nil}
	v["five_hour"].(map[string]any)["utilization_precise"] = nil
	s, e = ParseClaudeAPI(encode(v), frozen)
	if e != nil || len(s.Windows) != 3 || s.Windows[0].UsedPercent != 65 {
		t.Fatal(s, e)
	}
}

func TestClaudePartialLimits(t *testing.T) {
	b := fixture(t, "claude-api-real.json")
	t.Run("sin ventana semanal", func(t *testing.T) {
		v := doc(t, b)
		v["limits"] = v["limits"].([]any)[:1]
		s, err := ParseClaudeAPI(encode(v), frozen)
		if err != nil || len(s.Windows) != 2 || s.Windows[1].Kind != model.Weekly ||
			s.Windows[1].Source != "claude-api" || s.Windows[1].UsedPercent != 35.8 {
			t.Fatal(s, err)
		}
	})
	t.Run("sin porcentaje de sesión", func(t *testing.T) {
		v := doc(t, b)
		session := v["limits"].([]any)[0].(map[string]any)
		delete(session, "percent")
		delete(session, "percent_precise")
		s, err := ParseClaudeAPI(encode(v), frozen)
		if err != nil || len(s.Windows) != 2 || s.Windows[1].Kind != model.Session ||
			s.Windows[1].Source != "claude-api" || s.Windows[1].UsedPercent != 64.7 {
			t.Fatal(s, err)
		}
	})
}

func TestRolloutParser(t *testing.T) {
	s, e := ParseCodexRollout(fixture(t, "codex-rollout.jsonl"))
	if e != nil || s.Source != "codex-rollout" || len(s.Windows) != 2 || s.Windows[1].UsedPercent != 35 || s.Tokens.Total.TotalTokens == nil || *s.Tokens.Total.TotalTokens != 120 || s.Plan != "plus" || len(s.Credits) == 0 {
		t.Fatal(s, e)
	}
	for _, line := range []string{"broken", `{"type":"event_msg","payload":{"type":"other"}}`, `{}`, `{"type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":500,"window_minutes":300}}}}`} {
		if _, e = ParseCodexRollout([]byte(line)); e == nil {
			t.Fatal(line)
		}
	}
}

func TestRejectInvalidEpochs(t *testing.T) {
	for _, timestamp := range []string{"-1", "1e200", "true", `"bad"`} {
		b := []byte(`{"updated_at":` + timestamp + `}`)
		if _, e := ParseClaudeSnapshot(b, frozen, 0); e == nil {
			t.Fatal("invalid timestamp accepted")
		}
	}
}
