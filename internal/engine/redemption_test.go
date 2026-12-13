package engine_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/model"
)

func redemptionSamples(t *testing.T) []model.Sample {
	t.Helper()
	data, err := os.ReadFile("testdata/claude-redemption.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}
	for i := range samples {
		if err := samples[i].Validate(); err != nil {
			t.Fatal(err)
		}
		samples[i].DiscardReason = ""
	}
	return samples
}

func TestMonitorConfirmsClaudeRedemptionWithFixedWeeklyAnchor(t *testing.T) {
	samples := redemptionSamples(t)
	before, drop, confirmation := samples[0], samples[1], samples[2]
	m := engine.NewMonitor(func() time.Time { return confirmation.CapturedAt })
	m.Record(before)
	got, reason := m.Record(drop)
	if reason != "" || !got.PendingWeeklyReset || !reflect.DeepEqual(got.Windows[1], before.Windows[1]) {
		t.Fatalf("unconfirmed weekly reset: %+v, reason %q", got, reason)
	}
	duplicate, _ := m.Record(drop)
	if !reflect.DeepEqual(duplicate.Windows[1], before.Windows[1]) {
		t.Fatal("duplicate observation confirmed the reset")
	}
	got, reason = m.Record(confirmation)
	if reason != "" || got.PendingWeeklyReset || got.Windows[0].UsedPercent != 1.5 ||
		got.Windows[1].UsedPercent != 0 || !got.CapturedAt.Equal(confirmation.CapturedAt) {
		t.Fatalf("confirmed redemption: %+v, reason %q", got, reason)
	}
	if len(m.RecentEvents(confirmation.CapturedAt)) != 0 {
		t.Fatal("redemption reported as an early reset")
	}
}

func TestMonitorRejectsSameAnchorDropWithoutInventoryEvidence(t *testing.T) {
	tests := map[string]func(*model.Sample){
		"unchanged inventory": func(s *model.Sample) { n := 1; s.AvailableCount = &n },
		"other source":        func(s *model.Sample) { s.Source = "other-source"; s.StampWindows() },
		"unknown inventory":   func(s *model.Sample) { s.InventoryKnown = false },
		"stale inventory":     func(s *model.Sample) { s.Stale = true },
		"estimated inventory": func(s *model.Sample) { s.Confidence = model.Estimated },
		"missing count":       func(s *model.Sample) { s.AvailableCount = nil },
		"two credits":         func(s *model.Sample) { n := 2; s.AvailableCount = &n },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			samples := redemptionSamples(t)
			before, drop, confirmation := samples[0], samples[1], samples[2]
			if name == "two credits" {
				change(&before)
			} else {
				change(&drop)
				change(&confirmation)
			}
			m := engine.NewMonitor(func() time.Time { return confirmation.CapturedAt })
			m.Record(before)
			for _, reading := range []model.Sample{drop, confirmation} {
				got, reason := m.Record(reading)
				if !strings.HasPrefix(reason, "usage decreased in the same window (weekly/all: 52.4% to 0%;") ||
					!reflect.DeepEqual(got.Windows[1], before.Windows[1]) {
					t.Fatalf("unexpected weekly view: %+v, reason %q", got, reason)
				}
			}
		})
	}
}

func TestMonitorPublishesHealthySessionWhenWeeklyReadingIsRejected(t *testing.T) {
	samples := redemptionSamples(t)
	before, drop := samples[0], samples[1]
	drop.AvailableCount = before.AvailableCount
	m := engine.NewMonitor(func() time.Time { return drop.CapturedAt })
	m.Record(before)
	got, reason := m.Record(drop)
	if reason == "" || !got.CapturedAt.Equal(drop.CapturedAt) ||
		!reflect.DeepEqual(got.Windows[0], drop.Windows[0]) || !reflect.DeepEqual(got.Windows[1], before.Windows[1]) {
		t.Fatalf("unexpected partial view: %+v, reason %q", got, reason)
	}
}
