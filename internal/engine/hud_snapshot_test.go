package engine_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/model"
)

const staleHUDReason = "stale claude-hud snapshot (no live session window)"

func TestMonitorReplaysStaleClaudeHUDSnapshotsAfterRedemption(t *testing.T) {
	// Captured December 10–12 with the December 17 weekly anchor. See RESEARCH.md §2.9.
	data, err := os.ReadFile("testdata/claude-stale-snapshots.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}
	wantRaw := []float64{52.4, 0, 0, 13, 0, 19, 26, 13, 0, 1}
	wantPublished := []float64{52.4, 52.4, 0, 0, 0, 0, 0, 0, 0, 1}
	if len(samples) != len(wantRaw) {
		t.Fatalf("got %d captures", len(samples))
	}
	m := engine.NewMonitor(func() time.Time { return samples[len(samples)-1].CapturedAt })
	for i, s := range samples {
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		raw := weeklyAll(t, s)
		reset, ok := raw.ResetsAt()
		if raw.UsedPercent != wantRaw[i] || !ok || reset.Round(time.Minute).Format(time.RFC3339) != "2026-12-17T03:00:00Z" {
			t.Fatalf("unexpected capture %d: %+v", i, raw)
		}
		reason := ""
		if i >= 3 && i <= 8 {
			reason = staleHUDReason
		}
		got, discarded := m.Record(s)
		if w := weeklyAll(t, got); w.UsedPercent != wantPublished[i] || discarded != reason {
			t.Errorf("%s: published %g%% (%s), reason %q; want %g%%, reason %q", s.CapturedAt, w.UsedPercent, w.Source, discarded, wantPublished[i], reason)
		}
	}
}

func TestMonitorAppliesMonotonicGuardToLiveClaudeHUD(t *testing.T) {
	before := sourceCorrectionSamples(t)[8]
	now := before.CapturedAt.Add(3 * time.Minute)
	m := engine.NewMonitor(func() time.Time { return now })
	m.Record(before)
	up := laterWeeklyReading(t, before, "claude-hud", 7)
	got, reason := m.Record(up)
	if weeklyAll(t, got).UsedPercent != 7 || reason != "" {
		t.Fatalf("live increase: weekly %+v, reason %q", weeklyAll(t, got), reason)
	}
	down := laterWeeklyReading(t, up, "claude-hud", 5)
	got, reason = m.Record(down)
	if weeklyAll(t, got).UsedPercent != 7 || !strings.HasPrefix(reason, "usage decreased in the same window (") {
		t.Fatalf("live decrease: weekly %+v, reason %q", weeklyAll(t, got), reason)
	}
}

func TestMonitorRetainsAllWindowsForExpiredClaudeHUDSession(t *testing.T) {
	before := sourceCorrectionSamples(t)[8]
	at := before.CapturedAt.Add(time.Minute)
	for _, offset := range []time.Duration{-time.Second, 0} {
		m := engine.NewMonitor(func() time.Time { return at })
		m.Record(before)
		expired := laterWeeklyReading(t, before, "claude-hud", 80)
		expired.Windows[1] = model.NewWindow(model.Session, "all", 95, 5*time.Hour, at.Add(offset), true)
		expired.StampWindows()
		expired.DiscardReason = "usage decreased in same window (legacy)"
		got, reason := m.Record(expired)
		if reason != staleHUDReason || !got.WeeklyHUDRetained || !got.CapturedAt.Equal(before.CapturedAt) ||
			weeklyAll(t, got).UsedPercent != 4 || len(got.Windows) != 2 || got.Windows[0].UsedPercent != 3 {
			t.Fatalf("reset offset %v: got %+v, reason %q", offset, got, reason)
		}
	}
}
