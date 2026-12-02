package engine_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/model"
)

var epoch = time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)

func reading(at time.Time, session, weekly float64, sessionReset, weekReset time.Time) model.Sample {
	s := model.Sample{Provider: model.Codex, Source: "fixture", CapturedAt: at, Confidence: model.Confirmed, Plan: "plus", Windows: []model.Window{model.NewWindow(model.Session, "all", session, 5*time.Hour, sessionReset, true), model.NewWindow(model.Weekly, "all", weekly, 7*24*time.Hour, weekReset, true)}}
	s.SetAccount(model.PersonalCodex)
	s.StampWindows()
	return s
}

func initial() model.Sample {
	return reading(epoch, 90, 80, epoch.Add(time.Hour), epoch.Add(24*time.Hour))
}

func TestScenario1Unstarted(t *testing.T) {
	usage, e := os.ReadFile("../collect/testdata/codex-usage.json")
	if e != nil {
		t.Fatal(e)
	}
	credits, e := os.ReadFile("../collect/testdata/codex-resets.json")
	if e != nil {
		t.Fatal(e)
	}
	s, e := collect.ParseCodexAPI(usage, credits, epoch)
	if e != nil {
		t.Fatal(e)
	}
	state := engine.NewMonitor(func() time.Time {
		return epoch
	}).Observe(s)
	for _, w := range state.Windows {
		if _, ok := w.ResetsAt(); ok || w.Started {
			t.Fatal("invented reset")
		}
	}
	b, _ := json.Marshal(state)
	if strings.Contains(string(b), `"resets_at":"`) {
		t.Fatal(string(b))
	}
}

func TestScenario2SessionResetDuringSampling(t *testing.T) {
	m := engine.NewMonitor(func() time.Time {
		return epoch
	})
	m.Observe(initial())
	next := reading(epoch.Add(2*time.Hour), 2, 85, epoch.Add(7*time.Hour), epoch.Add(24*time.Hour))
	state := m.Observe(next)
	if state.Windows[0].UsedPercent != 2 || state.Windows[1].UsedPercent != 85 {
		t.Fatal(state)
	}
}

func TestScenario3LegitimateWeeklyReset(t *testing.T) {
	m := engine.NewMonitor(func() time.Time {
		return epoch
	})
	m.Observe(initial())
	next := reading(epoch.Add(25*time.Hour), 4, 0, epoch.Add(28*time.Hour), epoch.Add(8*24*time.Hour))
	state := m.Observe(next)
	if state.Windows[1].UsedPercent != 0 {
		t.Fatal("natural reset held")
	}
}

func TestScenario4SuspiciousWeeklyReset(t *testing.T) {
	m := engine.NewMonitor(func() time.Time {
		return epoch
	})
	first := initial()
	m.Observe(first)
	next := reading(epoch.Add(time.Minute), 91, 0, epoch.Add(time.Hour), epoch.Add(7*24*time.Hour))
	state := m.Observe(next)
	if state.Windows[1].UsedPercent != 80 || !state.Windows[1].CapturedAt.Equal(epoch) {
		t.Fatal("unconfirmed reset published")
	}
	state = m.Observe(next)
	if state.Windows[1].UsedPercent != 80 {
		t.Fatal("duplicate confirmed reset")
	}
	next.CapturedAt = next.CapturedAt.Add(time.Minute)
	next.StampWindows()
	next.Windows[1].UsedPercent = 0.5
	state = m.Observe(next)
	if state.Windows[1].UsedPercent != 0.5 {
		t.Fatal("second compatible read held")
	}
}

func TestScenario5UnusedCreditExpires(t *testing.T) {
	clock := epoch
	m := engine.NewMonitor(func() time.Time {
		return clock
	})
	s := initial()
	s.ResetCredits = []model.ResetCredit{{ID: "credit", Provider: model.Codex, Status: "available", GrantedAt: epoch.Add(-time.Hour), ExpiresAt: epoch.Add(time.Hour)}}
	m.Observe(s)
	clock = epoch.Add(2 * time.Hour)
	s.CapturedAt = clock
	s.ResetCredits[0].Status = "expired"
	state := m.Observe(s)
	if state.ResetCredits[0].Status != "expired" || state.ResetCredits[0].Available(clock) != 0 {
		t.Fatal("expired credit published as available")
	}
}

func TestScenario6AvailableNotApplicable(t *testing.T) {
	usage, _ := os.ReadFile("../collect/testdata/codex-usage.json")
	credits, _ := os.ReadFile("../collect/testdata/codex-resets.json")
	s, e := collect.ParseCodexAPI(usage, credits, epoch)
	if e != nil {
		t.Fatal(e)
	}
	state := engine.NewMonitor(func() time.Time {
		return epoch
	}).Observe(s)
	if state.AvailableCount == nil || *state.AvailableCount != 2 || state.ApplicableAvailableCount == nil || *state.ApplicableAvailableCount != 0 || len(state.ResetCredits) != 2 {
		t.Fatal(state)
	}
}

func TestScenario7TwoCompleteWindowsInDay(t *testing.T) {
	at := epoch.Add(-10 * time.Hour)
	m := engine.NewMonitor(func() time.Time {
		return epoch
	})
	s := reading(at, 100, 16, at.Add(time.Hour), at.Add(7*24*time.Hour))
	m.Observe(s)
	s = reading(at.Add(2*time.Hour), 0, 16, at.Add(7*time.Hour), at.Add(7*24*time.Hour))
	m.Observe(s)
	s = reading(at.Add(6*time.Hour), 100, 32, at.Add(7*time.Hour), at.Add(7*24*time.Hour))
	state := m.Observe(s)
	if state.Windows[0].UsedPercent != 100 || state.Windows[1].UsedPercent != 32 || state.CapturedAt.Day() != at.Day() {
		t.Fatal(state)
	}
}

func TestScenario8UnavailableStaleData(t *testing.T) {
	m := engine.NewMonitor(func() time.Time {
		return epoch.Add(48 * time.Hour)
	})
	m.Observe(initial())
	state, ok := m.View(model.PersonalCodex, 5*time.Minute)
	if !ok || !state.Stale || !state.CapturedAt.Equal(epoch) || state.Windows[1].UsedPercent != 80 {
		t.Fatal(state)
	}
}

func TestScenario9PlanChangeMidweek(t *testing.T) {
	m := engine.NewMonitor(func() time.Time {
		return epoch
	})
	m.Observe(initial())
	s := reading(epoch.Add(time.Hour), 40, 42, epoch.Add(2*time.Hour), epoch.Add(24*time.Hour))
	s.Plan = "pro"
	state := m.Observe(s)
	if state.Plan != "pro" || state.Windows[1].UsedPercent != 42 {
		t.Fatal(state)
	}
}

func TestMonitorIncompatibleAndOutOfOrder(t *testing.T) {
	m := engine.NewMonitor(func() time.Time {
		return epoch
	})
	if _, ok := m.View(model.PersonalClaude, time.Hour); ok {
		t.Fatal("invented provider")
	}
	m.Observe(initial())
	first := reading(epoch.Add(time.Minute), 91, 0, epoch.Add(time.Hour), epoch.Add(7*24*time.Hour))
	m.Observe(first)
	changed := reading(epoch.Add(2*time.Minute), 92, 0, epoch.Add(time.Hour), epoch.Add(6*24*time.Hour))
	if s := m.Observe(changed); s.Windows[1].UsedPercent != 80 {
		t.Fatal("incompatible reset confirmed")
	}
	changed.CapturedAt = changed.CapturedAt.Add(time.Minute)
	changed.StampWindows()
	if s := m.Observe(changed); s.Windows[1].UsedPercent != 0 {
		t.Fatal("compatible confirmation held")
	}
	old := m.Observe(initial())
	if old.Windows[1].UsedPercent != 0 {
		t.Fatal("old sample replaced published state")
	}
	old.Windows[0].UsedPercent = 99
	v, _ := m.View(model.PersonalCodex, time.Hour)
	if v.Windows[0].UsedPercent == 99 {
		t.Fatal("state alias")
	}
}

func TestMissingWeeklyWindowDoesNotEraseResetGuard(t *testing.T) {
	m := engine.NewMonitor(func() time.Time {
		return epoch
	})
	m.Observe(initial())
	partial := initial()
	partial.CapturedAt = epoch.Add(time.Minute)
	partial.Windows = partial.Windows[:1]
	partial.StampWindows()
	if got := m.Observe(partial); len(got.Windows) != 1 {
		t.Fatal("absent weekly window invented")
	}
	next := reading(epoch.Add(2*time.Minute), 91, 0, epoch.Add(time.Hour), epoch.Add(7*24*time.Hour))
	if got := m.Observe(next); got.Windows[1].UsedPercent != 80 || !got.PendingWeeklyReset {
		t.Fatal("reset guard lost across a missing window")
	}
}

func TestMonitorKeepsSameProviderAccountsSeparate(t *testing.T) {
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	m := engine.NewMonitor(func() time.Time { return at })
	first := model.Sample{Provider: model.Codex, CapturedAt: at}
	first.Windows = []model.Window{model.NewWindow(model.Weekly, "all", 85, 7*24*time.Hour, at.Add(time.Hour), true)}
	first.SetAccount(model.PersonalCodex)
	first.StampWindows()
	m.Observe(first)

	second := first.Clone()
	second.SetAccount("client")
	second.CapturedAt = at.Add(time.Minute)
	second.Windows[0].UsedPercent = 0
	second.StampWindows()
	published := m.Observe(second)
	own, ok := m.View(model.PersonalCodex, time.Hour)
	if !ok || own.Windows[0].UsedPercent != 85 || published.PendingWeeklyReset || published.Windows[0].UsedPercent != 0 {
		t.Fatalf("accounts share reset state: %+v, %+v", own, published)
	}
}
