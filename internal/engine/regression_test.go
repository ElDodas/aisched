package engine_test

import (
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/model"
)

func claudeReading(source string, at time.Time, session float64, sessionReset time.Time) model.Sample {
	s := model.Sample{Provider: model.Claude, Source: source, CapturedAt: at, Confidence: model.Confirmed,
		Windows: []model.Window{model.NewWindow(model.Session, "all", session, 5*time.Hour, sessionReset, true)}}
	s.SetAccount(model.PersonalClaude)
	s.StampWindows()
	return s
}

// The Claude API varies resets_at by fractions of a second between readings of
// the same window, while claude-hud rounds it. These anchors are from local history.
func TestReviewMonitorDecreaseWithJitteredResetAnchor(t *testing.T) {
	at := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	t.Run("same source, sub-second jitter", func(t *testing.T) {
		m := engine.NewMonitor(func() time.Time { return at })
		m.Record(claudeReading("claude-api", at, 38.2, time.Date(2026, 12, 3, 3, 39, 59, 985935000, time.UTC)))
		_, reason := m.Record(claudeReading("claude-api", at.Add(time.Minute), 30, time.Date(2026, 12, 3, 3, 40, 0, 189490000, time.UTC)))
		if reason == "" {
			t.Fatal("usage decreased 38.2 -> 30 in the same 5h window but sample was accepted")
		}
	})
	t.Run("cross source, rounded reset", func(t *testing.T) {
		m := engine.NewMonitor(func() time.Time { return at })
		m.Record(claudeReading("claude-hud", at, 48, time.Date(2026, 12, 3, 3, 40, 0, 0, time.UTC)))
		drop := claudeReading("claude-api", at.Add(time.Minute), 40, time.Date(2026, 12, 3, 3, 39, 59, 985935000, time.UTC))
		got, reason := m.Record(drop)
		if reason != "" || got.Windows[0].UsedPercent != 48 || got.Windows[0].Source != "claude-hud" {
			t.Fatalf("first API reading must wait for confirmation: %+v, reason %q", got.Windows[0], reason)
		}
		next := claudeReading("claude-api", at.Add(2*time.Minute), 41, time.Date(2026, 12, 3, 3, 40, 0, 189490000, time.UTC))
		got, reason = m.Record(next)
		if reason != "" || got.Windows[0].UsedPercent != 41 || got.Windows[0].Source != "claude-api" {
			t.Fatalf("compatible API reading must confirm the drop: %+v, reason %q", got.Windows[0], reason)
		}
	})
}
