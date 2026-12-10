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
	// La franja del viernes también debe admitir las 5 h de una ventana completa.
	p.Bands[time.Friday] = []Band{{11 * time.Hour, 16 * time.Hour}}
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
					if start.Hour() < 11 || start.Hour() >= 16 {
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

func TestOpeningRequiresEffectiveTime(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	for _, tt := range []struct {
		name, from, want string
		fraction         float64
	}{
		{"full at closing boundary", "2026-12-10 19:00", "2026-12-10 19:00", 1},
		{"full after closing boundary", "2026-12-10 19:01", "2026-12-11 09:00", 1},
		{"partial at closing boundary", "2026-12-10 22:00", "2026-12-10 22:00", .4},
		{"partial after closing boundary", "2026-12-10 22:01", "2026-12-11 09:00", .4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			points := tt.fraction * p.PointsPerWindow
			slots := Project(at(tt.from), at("2026-12-12 00:00"), Session{}, points, p)
			if len(slots) != 1 || !slots[0].Start.Equal(at(tt.want)) || slots[0].Points != points {
				t.Fatalf("opening = %+v, want %s and %g points", slots, tt.want, points)
			}
		})
	}
	// Un ritmo efectivo de cuatro horas deja abrir a las 20:00.
	p.FillTime = 4 * time.Hour
	start := at("2026-12-10 20:00")
	slots := Project(start, at("2026-12-11 00:00"), Session{}, p.PointsPerWindow, p)
	if len(slots) != 1 || !slots[0].Start.Equal(start) || slots[0].Points != p.PointsPerWindow {
		t.Fatalf("configured effective time: %+v", slots)
	}
}

func TestOpeningAfterCurrentWindow(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	st := State{
		Now:           at("2026-12-10 20:00"),
		Session:       Session{Started: true, ResetsAt: at("2026-12-10 21:29"), UsedPercent: 50},
		WeeklyStarted: true,
		WeeklyReset:   at("2026-12-11 14:00"),
		WeeklyUsed:    60,
	}
	r := Analyze(st, p)
	if slots := r.Week.Slots; len(slots) != 2 || !slots[0].Current || !slots[0].Start.Equal(st.Now) ||
		!slots[0].End.Equal(st.Session.ResetsAt) || !slots[1].Start.Equal(at("2026-12-11 09:00")) {
		t.Fatalf("expected the current window and a full opening next morning: %+v", slots)
	}

	st.WeeklyReset = at("2026-12-11 08:00")
	st.WeeklyUsed = 100 - r.Week.Slots[0].Points - .4*p.PointsPerWindow
	r = Analyze(st, p)
	if slots := r.Week.Slots; len(slots) != 2 || !slots[1].Start.Equal(st.Session.ResetsAt) {
		t.Fatalf("expected a partial opening at 21:29: %+v", slots)
	}
	near(t, "partial points", r.Week.Slots[1].Points, .4*p.PointsPerWindow, 1e-8)
}

func TestOpeningAndLatestStartRespectBandGap(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	p.RedeemRestartsWeek = true
	p.Bands[time.Thursday] = []Band{{9 * time.Hour, 14 * time.Hour}, {16 * time.Hour, 24 * time.Hour}}
	from, expiry := at("2026-12-10 12:00"), at("2026-12-10 22:00")
	slots := Project(from, expiry, Session{}, p.PointsPerWindow, p)
	if len(slots) != 1 || !slots[0].Start.Equal(at("2026-12-10 16:00")) {
		t.Fatalf("expected opening in the second band: %+v", slots)
	}
	for _, tt := range []struct {
		expiry, earliest, latest string
	}{
		{"2026-12-10 15:30", "2026-12-10 11:59", "2026-12-10 12:00"},
		{"2026-12-11 02:00", "2026-12-10 21:59", "2026-12-10 22:00"},
	} {
		from, deadline := at("2026-12-10 09:00"), at(tt.expiry)
		latest := latestStart(from, deadline, deadline, 100-.4*p.PointsPerWindow, p)
		if latest.Before(at(tt.earliest)) || latest.After(at(tt.latest)) {
			t.Errorf("latest start = %v, want between %s and %s", latest, tt.earliest, tt.latest)
		}
	}
}
