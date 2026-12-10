package plan

import (
	"slices"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestNaturalWeekPacing(t *testing.T) {
	for _, tc := range []struct {
		provider model.Provider
		windows  []int
	}{
		{model.Claude, []int{1, 1, 0, 0, 2, 2, 2}},
		{model.Codex, []int{1, 1, 0, 0, 1, 2, 2}},
	} {
		t.Run(string(tc.provider), func(t *testing.T) {
			st := State{Now: at("2026-12-10 04:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-17 04:00")}
			p := Defaults(tc.provider, madrid)
			p.RedeemRestartsWeek = true
			r := Analyze(st, p)
			for _, tl := range []Timeline{r.Calendar, r.CalendarNoRedeem, r.CalendarMonth, r.CalendarMonthNoRedeem} {
				assertDailyWindows(t, tl, st.Now, tc.windows)
				near(t, "weekly points", pointsBefore(tl.Slots, st.WeeklyReset), 100, 1e-8)
			}
			if r.Week.Stretch || !slices.Equal(r.Today.Slots, r.Calendar.Slots[:tc.windows[0]]) {
				t.Fatalf("today must match the normal calendar pace: %+v", r.Today)
			}
		})
	}
}

func TestWeekPacingAddsWeekdayWindowsBeforeWeekend(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	p.PointsPerWindow = 10
	// Con cinco horas efectivas ya no cabe abrir el lunes a las 20:00. El reparto
	// pasa esa apertura al jueves y el ritmo normal rescata diez puntos menos.
	st := State{Now: at("2026-12-07 20:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-12 04:00")}
	r := Analyze(st, p)
	assertDailyWindows(t, r.Calendar, st.Now, []int{0, 2, 2, 3, 3})
	near(t, "reachable", r.Week.Reachable, 100, 1e-8)
	near(t, "stretch gain", r.Week.StretchGain, 20, 1e-8)
	if !r.Week.Stretch || r.Params.WeekendsAvailable() {
		t.Fatalf("expected stretch on weekdays: %+v", r.Week)
	}

	// Con menos puntos por ventana, la apertura que ya no cabe el lunes se
	// traslada al sábado y allí hacen falta las tres.
	p.PointsPerWindow = 7
	st.WeeklyReset = at("2026-12-13 04:00")
	r = Analyze(st, p)
	assertDailyWindows(t, r.Calendar, st.Now, []int{0, 3, 3, 3, 3, 3})
	near(t, "reachable with weekend", r.Week.Reachable, 100, 1e-8)
}

func TestNaturalResetKeepsDailyWindowLimit(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{Now: at("2026-12-10 09:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-16 18:44")}
	secondReset := st.WeeklyReset.Add(p.WeekDuration)
	tl := ProjectTimeline(st, nil, secondReset, p)
	near(t, "first week", pointsBefore(tl.Slots, st.WeeklyReset), 100, 1e-8)
	near(t, "two weeks", tl.Points, 200, 1e-8)
	assertDailyWindows(t, tl, st.WeeklyReset, []int{2, 1, 1, 0, 0, 1, 2})
}

func TestMonthPacesNaturalWeeksAfterCredit(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	st := State{Now: at("2026-12-03 04:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-10 04:00")}
	st.Credits = []model.ResetCredit{credit("c1", model.Claude, st.Now.Add(-time.Hour), at("2026-12-10 23:00"))}
	r := Analyze(st, p)
	if len(r.CalendarMonth.Redeems) != 1 || !r.CalendarMonth.Redeems[0].Before(st.WeeklyReset) {
		t.Fatalf("expected one credit in the first week, got %v", r.CalendarMonth.Redeems)
	}
	for _, tl := range []Timeline{r.CalendarMonth, r.CalendarMonthNoRedeem} {
		for i := 0; i < 2; i++ {
			start := st.WeeklyReset.AddDate(0, 0, 7*i)
			assertDailyWindows(t, tl, start, []int{1, 1, 0, 0, 2, 2, 2})
			for d := start; d.Before(start.AddDate(0, 0, 7)); d = d.AddDate(0, 0, 1) {
				if slices.Contains(tl.DeadDates, d.Format("2006-01-02")) {
					t.Errorf("unexpected exhausted day: %s", d)
				}
			}
		}
	}
	for _, week := range r.Month.Weeks[:len(r.Month.Weeks)-1] {
		if week.DeadDays != 0 {
			t.Errorf("unexpected exhausted days in week starting %v: %d", week.From, week.DeadDays)
		}
	}
}

func assertDailyWindows(t *testing.T, tl Timeline, from time.Time, want []int) {
	t.Helper()
	counts := make(map[string]int)
	for i, s := range tl.Slots {
		// El tramo que sigue a un reinicio natural continúa la misma ventana: no es otra apertura.
		if i > 0 && s.openedAt().Equal(tl.Slots[i-1].openedAt()) {
			continue
		}
		counts[s.Start.In(madrid).Format("2006-01-02")]++
	}
	for i, n := range want {
		day := from.AddDate(0, 0, i).Format("2006-01-02")
		if counts[day] != n {
			t.Errorf("%s: %d windows, want %d", day, counts[day], n)
		}
	}
}
