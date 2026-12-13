package plan

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestDetectRedemptions(t *testing.T) {
	drop := at("2026-12-05 13:30")
	for _, tc := range []struct {
		name    string
		before  time.Time
		after   time.Time
		want    string
		confirm bool
	}{
		{"restart", drop.AddDate(0, 0, 4), drop.AddDate(0, 0, 7).Add(time.Hour), "yes", true},
		{"same anchor", drop.AddDate(0, 0, 4), drop.AddDate(0, 0, 4).Add(10 * time.Minute), "no", true},
		{"ambiguous anchor", drop.AddDate(0, 0, 4), drop.AddDate(0, 0, 5), "unknown", true},
		{"natural reset", drop.Add(-time.Minute), drop.AddDate(0, 0, 7), "", true},
		{"unconfirmed", drop.AddDate(0, 0, 4), drop.AddDate(0, 0, 7), "", false},
		{"missing anchor", drop.AddDate(0, 0, 4), time.Time{}, "unknown", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reading := func(captured time.Time, used float64, reset time.Time) model.Sample {
				s := model.Sample{Provider: model.Codex, CapturedAt: captured, Source: "codex-api",
					Confidence: model.Confirmed, Plan: "plus",
					Windows: []model.Window{model.NewWindow(model.Weekly, "all", used, 168*time.Hour, reset, !reset.IsZero())}}
				s.SetAccount(model.PersonalCodex)
				s.StampWindows()
				return s
			}
			before := reading(drop.Add(-time.Hour), 96, tc.before)
			after := reading(drop, 0, tc.after)
			if tc.want == "no" {
				after.DiscardReason = "usage decreased in the same window"
			}
			// El inventario puede persistirse en un payload separado.
			inventory := func(captured time.Time, n int) model.Sample {
				return model.Sample{AccountID: model.PersonalCodex, Provider: model.Codex,
					CapturedAt: captured, Source: "codex-credit-inventory", Confidence: model.Confirmed, InventoryKnown: true, AvailableCount: &n}
			}
			history := []model.Sample{before, inventory(drop.Add(-30*time.Minute), 2), inventory(drop, 1), after}
			if tc.confirm {
				history = append(history, reading(drop.Add(10*time.Minute), 0, tc.after))
			}
			for _, s := range history {
				if err := s.Validate(); err != nil {
					t.Fatal(err)
				}
			}
			got := DetectRedemptions(history)
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected redemptions: %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("redemptions = %+v, want one", got)
			}
			r := got[0]
			if r.AccountID != model.PersonalCodex || !r.At.Equal(drop) ||
				!r.WeeklyResetBefore.Equal(tc.before) || !r.WeeklyResetAfter.Equal(tc.after) {
				t.Fatalf("incorrect evidence: %+v", r)
			}
			if tc.want == "unknown" {
				if r.Restarted != nil {
					t.Fatalf("restarted = %t, want unknown", *r.Restarted)
				}
			} else if r.Restarted == nil || *r.Restarted != (tc.want == "yes") {
				t.Fatalf("restarted = %v, want %s", r.Restarted, tc.want)
			}
		})
	}
}

func TestDetectClaudeRedemptionBelowNinetyWithFixedWeeklyAnchor(t *testing.T) {
	data, err := os.ReadFile("../testdata/claude-redemption.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}
	// The provider places the same weekly anchor within a second of 03:00.
	// Use the precision of the observed anchor in the C-28 incident report.
	for i := range samples {
		w := &samples[i].Windows[1]
		reset, _ := w.ResetsAt()
		*w = model.NewWindow(w.Kind, w.Scope, w.UsedPercent, w.Duration, reset.Round(time.Minute), w.Started)
		samples[i].SetAccount(samples[i].AccountID)
		samples[i].StampWindows()
	}
	if got := DetectRedemptions(samples[:2]); len(got) != 0 {
		t.Fatalf("unconfirmed redemption: %+v", got)
	}
	got := DetectRedemptions(samples)
	if len(got) != 1 {
		t.Fatalf("want one redemption, got %+v", got)
	}
	r := got[0]
	anchor := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	if r.AccountID != model.PersonalClaude || r.At.Before(samples[0].CapturedAt) || r.At.After(samples[1].CapturedAt) ||
		!r.WeeklyResetBefore.Equal(anchor) || !r.WeeklyResetAfter.Equal(anchor) || r.Restarted == nil || *r.Restarted {
		t.Fatalf("unexpected redemption: %+v", r)
	}
}
