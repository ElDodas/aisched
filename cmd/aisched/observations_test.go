package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

func TestClaudeFallbackPreservesAPIWindows(t *testing.T) {
	ctx := context.Background()
	const weeklyReset = "2026-12-03T03:00:00Z"
	const sessionReset = "2026-12-02T21:50:00Z"
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	c := config.Config{DB: filepath.Join(dir, "usage.db"), Snapshot: filepath.Join(dir, "snapshot.json")}
	s, err := collect.ParseClaudeAPI([]byte(`{
		"five_hour":{"utilization":62,"utilization_precise":62.4,"resets_at":"`+sessionReset+`"},
		"seven_day":{"utilization":35,"utilization_precise":35.5,"resets_at":"`+weeklyReset+`"}
	}`), at)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(c.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Append(ctx, s); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		at          time.Time
		localWeekly int
		weekly      float64
		session     bool
	}{
		{at.Add(time.Minute), 27, 35.5, true},
		{at.Add(2 * time.Minute), 36, 36, true},
		{at.Add(4 * time.Hour), 37, 37, false},
	} {
		snapshot := fmt.Sprintf(`{"updated_at":%q,"five_hour":null,"seven_day":{"used_percentage":%d,"resets_at":%q}}`,
			step.at.Format(time.RFC3339), step.localWeekly, weeklyReset)
		if err := os.WriteFile(c.Snapshot, []byte(snapshot), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := run(ctx, &out, c, func() time.Time { return step.at }, "json", nil, model.PersonalClaude, true); err != nil {
			t.Fatal(err)
		}
		var report statusReport
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		p := report.Providers[0]
		if !p.Fallback || !strings.Contains(strings.Join(p.Warnings, "\n"), "claude-hud fallback: claude-api: internal API disabled") {
			t.Fatal(out.String())
		}
		windows := map[model.WindowKind]model.Window{}
		for _, w := range p.Sample.Windows {
			windows[w.Kind] = w
		}
		session, exists := windows[model.Session]
		if windows[model.Weekly].UsedPercent != step.weekly || exists != step.session {
			t.Fatal(out.String())
		}
		if exists && (session.UsedPercent != 62.4 || session.Source != "claude-api" || !session.CapturedAt.Equal(at) ||
			step.localWeekly >= 36 && !session.Stale) {
			t.Fatal(out.String())
		}
	}
	history, err := db.History(ctx, model.PersonalClaude, time.Time{})
	if err != nil || len(history) != 4 || history[1].DiscardReason == "" || history[1].Windows[0].UsedPercent != 27 ||
		history[2].DiscardReason != "" || len(history[2].Windows) != 1 {
		t.Fatalf("unexpected history: %+v, %v", history, err)
	}
}

func TestCodexRegressionIsPersistedAcrossStatusRuns(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	reset := at.Add(time.Hour)
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	record := func(source string, captured, reset time.Time, used float64, wantInsert int) collect.Result {
		s := model.Sample{Provider: model.Codex, Source: source, CapturedAt: captured, Confidence: model.Confirmed, Windows: []model.Window{
			model.NewWindow(model.Session, "all", used, 5*time.Hour, reset, true),
		}}
		s.SetAccount(model.PersonalCodex)
		s.StampWindows()
		result := collect.Result{Provider: model.Codex, Sample: &s}
		inserted, err := db.AppendObserved(ctx, s.AccountID, func(history []model.Sample) []model.Sample {
			writes, _ := observeAccount(&result, history, []model.Sample{s}, func() time.Time { return captured })
			return writes
		})
		if err != nil || inserted != wantInsert {
			t.Fatalf("inserted=%d, err=%v", inserted, err)
		}
		return result
	}
	record("codex-api", at, reset, 75, 1)
	for _, count := range []int{1, 0} {
		result := record("codex-rollout", at.Add(time.Minute), reset, 52, count)
		if result.Sample.Windows[0].UsedPercent != 75 || !result.Sample.Stale || !result.Sample.CapturedAt.Equal(at) {
			t.Fatalf("unexpected regression view: %+v", result.Sample)
		}
	}
	history, err := db.History(ctx, model.PersonalCodex, time.Time{})
	if err != nil || len(history) != 2 || !strings.Contains(history[1].DiscardReason, "usage decreased in the same window") || history[1].Windows[0].UsedPercent != 52 {
		t.Fatalf("unexpected history: %+v, %v", history, err)
	}
	cached, err := db.Latest(ctx, model.PersonalCodex)
	if err != nil || cached.Windows[0].UsedPercent != 75 {
		t.Fatalf("unexpected cache: %+v, %v", cached, err)
	}
	result := record("codex-api", reset.Add(time.Minute), reset.Add(5*time.Hour), 2, 1)
	if result.Sample.Windows[0].UsedPercent != 2 || result.Sample.Stale {
		t.Fatalf("legitimate reset not published: %+v", result.Sample)
	}
}

func TestStatusReplaysLegacyClaudeDiscardAfterRedemption(t *testing.T) {
	data, err := os.ReadFile("../../internal/engine/testdata/claude-redemption.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	c := config.Config{DB: filepath.Join(dir, "usage.db"), Snapshot: filepath.Join(dir, "missing.json")}
	db, err := store.Open(c.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, sample := range samples {
		if _, err := db.Append(ctx, sample); err != nil {
			t.Fatal(err)
		}
	}
	last := samples[len(samples)-1]
	var out bytes.Buffer
	// An unavailable collector returns an error alongside the cached JSON status.
	err = run(ctx, &out, c, func() time.Time { return last.CapturedAt }, "json", nil, model.PersonalClaude, true)
	if err == nil || err.Error() != "one or more accounts unavailable; review source diagnostics" {
		t.Fatalf("unexpected status error: %v", err)
	}
	var report statusReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	got := report.Providers[0].Sample
	if got == nil || !got.CapturedAt.Equal(last.CapturedAt) || len(got.Windows) != 2 ||
		got.Windows[0].UsedPercent != 1.5 || got.Windows[1].UsedPercent != 0 {
		t.Fatal(out.String())
	}
	history, err := db.History(ctx, model.PersonalClaude, time.Time{})
	if err != nil || len(history) != len(samples) || history[2].DiscardReason != last.DiscardReason {
		t.Fatalf("legacy observation changed: %+v, %v", history, err)
	}
}
