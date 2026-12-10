package plan

import (
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestSplitAvailabilityPlanModes(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	for i := range p.Bands {
		p.Bands[i] = []Band{{9 * time.Hour, 14 * time.Hour}, {16 * time.Hour, 24 * time.Hour}}
	}
	p.Bands[time.Friday] = []Band{{11 * time.Hour, 15 * time.Hour}}
	st := State{Now: at("2026-12-10 09:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-12 03:00")}
	for _, mode := range []string{Adaptive, Balanced, Intensive} {
		t.Run(mode, func(t *testing.T) {
			p.Mode = mode
			r := Analyze(st, p)
			seenFriday, seenSecondBand := false, false
			for _, slot := range r.Week.Slots {
				start := slot.Start.In(madrid)
				if start.Weekday() == time.Friday {
					seenFriday = true
					if start.Hour() < 11 || start.Hour() >= 15 {
						t.Errorf("Friday override ignored: %v", start)
					}
				} else if start.Hour() >= 14 && start.Hour() < 16 {
					t.Errorf("opening in the gap: %v", start)
				} else if start.Hour() >= 16 {
					seenSecondBand = true
				}
			}
			if !seenFriday || !seenSecondBand {
				t.Fatalf("missing Friday or second band: %+v", r.Week.Slots)
			}
		})
	}
}

func TestWeekendAvailabilityModes(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	st := State{Now: at("2026-12-12 09:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-13 08:00")}
	p.WeekendMode = WeekendNever
	r := Analyze(st, p)
	if p.Stretch().WeekendsAvailable() || len(r.Week.Slots) != 0 ||
		r.Week.Lost != 100 || !strings.Contains(r.Advice.Text, "se pierden") {
		t.Fatalf("never mode: %+v, advice %+v", r.Week, r.Advice)
	}

	st.WeeklyUsed = 86
	p.WeekendMode = WeekendAlways
	r = Analyze(st, p)
	if len(r.Week.Slots) == 0 || r.Week.Stretch || r.Week.Lost != 0 {
		t.Fatalf("always mode: %+v", r.Week)
	}
	p.WeekendMode = WeekendAtRisk
	r = Analyze(st, p)
	if len(r.Week.Slots) == 0 || !r.Week.Stretch || r.Week.Lost != 0 {
		t.Fatalf("at_risk mode: %+v", r.Week)
	}
}
