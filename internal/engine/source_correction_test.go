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

func sourceCorrectionSamples(t *testing.T) []model.Sample {
	t.Helper()
	data, err := os.ReadFile("testdata/claude-source-correction.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}
	for _, sample := range samples {
		if err := sample.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	return samples
}

func weeklyAll(t *testing.T, sample model.Sample) model.Window {
	t.Helper()
	for _, w := range sample.Windows {
		if w.Kind == model.Weekly && w.Scope == "all" {
			return w
		}
	}
	t.Fatal("expected a weekly/all window")
	return model.Window{}
}

func TestMonitorConfirmsClaudeAPISourceCorrection(t *testing.T) {
	samples := sourceCorrectionSamples(t)
	firstAPI := len(samples) - 4
	now := samples[len(samples)-1].CapturedAt
	m := engine.NewMonitor(func() time.Time { return now })
	for i, s := range samples[:firstAPI] {
		got, reason := m.Record(s)
		// With C-29 (ADR-010), the stale snapshots never anchor 26%.
		if i >= 3 && i < firstAPI-1 && (weeklyAll(t, got).UsedPercent != 0 || reason != "stale claude-hud snapshot (no live session window)") {
			t.Fatalf("reading %d: weekly %+v, reason %q", i, weeklyAll(t, got), reason)
		}
		if i == firstAPI-1 && (weeklyAll(t, got).UsedPercent != 4 || reason != "") {
			t.Fatalf("live HUD reading: weekly %+v, reason %q", weeklyAll(t, got), reason)
		}
	}
	for i, want := range []struct {
		percent float64
		source  string
		pending bool
	}{
		{3.9, "claude-api", false},
		{4.1, "claude-api", false},
		{4.3, "claude-api", false},
		{4.5, "claude-api", false},
	} {
		got, reason := m.Record(samples[firstAPI+i])
		w := weeklyAll(t, got)
		if w.UsedPercent != want.percent || w.Source != want.source || got.PendingWeeklyReset != want.pending || reason != "" {
			t.Fatalf("reading %d: weekly %+v, pending %t, reason %q", i, w, got.PendingWeeklyReset, reason)
		}
	}
	if len(m.RecentEvents(now)) != 0 {
		t.Fatal("source correction reported as an early reset")
	}
}

func TestMonitorSourceCorrectionRequiresCompatibleSecondCapture(t *testing.T) {
	samples := sourceCorrectionSamples(t)
	firstAPI := len(samples) - 4
	drop := samples[firstAPI]
	for _, test := range []struct {
		name      string
		duplicate bool
		source    string
		percent   float64
	}{
		{name: "single reading"},
		{name: "replayed reading", duplicate: true},
		{name: "different source", source: "claude-hud", percent: 4.1},
		{name: "decreasing usage", source: "claude-api", percent: 3.8},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := engine.NewMonitor(func() time.Time { return drop.CapturedAt })
			m.Record(withLiveSession(samples[6]))
			m.Record(drop)
			switch {
			case test.duplicate:
				m.Record(drop)
			case test.source != "":
				m.Record(laterWeeklyReading(t, drop, test.source, test.percent))
			}
			got, _ := m.View(drop.AccountID, time.Minute)
			w := weeklyAll(t, got)
			if w.UsedPercent != 26 || w.Source != "claude-hud" || !got.PendingWeeklyReset {
				t.Fatalf("unconfirmed correction: weekly %+v, pending %t", w, got.PendingWeeklyReset)
			}
		})
	}
}

func TestMonitorGuardsCorrectedAPIAnchor(t *testing.T) {
	samples := sourceCorrectionSamples(t)
	last := samples[len(samples)-1]
	for _, test := range []struct {
		name    string
		source  string
		percent float64
		discard bool
	}{
		{name: "HUD below tolerance", source: "claude-hud", percent: 3, discard: true},
		{name: "HUD within tolerance", source: "claude-hud", percent: 4},
		{name: "HUD increases", source: "claude-hud", percent: 5},
		{name: "API cannot correct its own anchor by rank", source: "claude-api", percent: 3, discard: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := laterWeeklyReading(t, last, test.source, test.percent)
			m := engine.NewMonitor(func() time.Time { return next.CapturedAt })
			for _, s := range samples {
				m.Record(s)
			}
			got, reason := m.Record(next)
			w := weeklyAll(t, got)
			if test.discard {
				if !strings.HasPrefix(reason, "usage decreased in the same window (weekly/all: 4.5% to 3%;") ||
					w.UsedPercent != 4.5 || w.Source != "claude-api" || got.PendingWeeklyReset {
					t.Fatalf("expected rejected drop: weekly %+v, pending %t, reason %q", w, got.PendingWeeklyReset, reason)
				}
			} else if reason != "" || w.UsedPercent != test.percent || w.Source != test.source || got.PendingWeeklyReset {
				t.Fatalf("expected accepted reading: weekly %+v, pending %t, reason %q", w, got.PendingWeeklyReset, reason)
			}
		})
	}
}

func TestMonitorRejectsHUDDropUnderAPIAnchor(t *testing.T) {
	samples := sourceCorrectionSamples(t)
	before := samples[0]
	next := laterWeeklyReading(t, before, "claude-hud", 3)
	m := engine.NewMonitor(func() time.Time { return next.CapturedAt })
	m.Record(before)
	got, reason := m.Record(next)
	w := weeklyAll(t, got)
	if !strings.HasPrefix(reason, "usage decreased in the same window (weekly/all: 52.4% to 3%;") ||
		w.UsedPercent != 52.4 || w.Source != "claude-api" || got.PendingWeeklyReset {
		t.Fatalf("expected rejected HUD drop: weekly %+v, pending %t, reason %q", w, got.PendingWeeklyReset, reason)
	}
}

func laterWeeklyReading(t *testing.T, before model.Sample, source string, percent float64) model.Sample {
	t.Helper()
	w := weeklyAll(t, before)
	at := before.CapturedAt.Add(time.Minute)
	w.UsedPercent = percent
	w.Source = source
	w.CapturedAt = at
	s := model.Sample{
		AccountID: before.AccountID, Provider: before.Provider, Source: source,
		CapturedAt: at, Confidence: before.Confidence, Windows: []model.Window{w},
	}
	if source == "claude-hud" {
		s = withLiveSession(s)
	}
	return s
}

func withLiveSession(s model.Sample) model.Sample {
	s = s.Clone()
	s.Windows = append(s.Windows, model.NewWindow(model.Session, "all", 2, 5*time.Hour, s.CapturedAt.Add(time.Hour), true))
	s.StampWindows()
	return s
}

func TestMonitorConfirmsSourceCorrectionAfterLiveClaudeHUD(t *testing.T) {
	samples := sourceCorrectionSamples(t)
	hud := withLiveSession(samples[6])
	first, second := samples[len(samples)-4], samples[len(samples)-3]
	m := engine.NewMonitor(func() time.Time { return second.CapturedAt })
	m.Record(hud)
	got, reason := m.Record(first)
	if w := weeklyAll(t, got); w.UsedPercent != 26 || w.Source != "claude-hud" || !got.PendingWeeklyReset || reason != "" {
		t.Fatalf("first API reading: weekly %+v, pending %t, reason %q", w, got.PendingWeeklyReset, reason)
	}
	got, reason = m.Record(second)
	if w := weeklyAll(t, got); w.UsedPercent != 4.1 || w.Source != "claude-api" || got.PendingWeeklyReset || reason != "" {
		t.Fatalf("second API reading: weekly %+v, pending %t, reason %q", w, got.PendingWeeklyReset, reason)
	}
}
