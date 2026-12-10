package plan

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestCreditPacingSpreadsWorkUntilNaturalReset(t *testing.T) {
	for _, tc := range []struct {
		provider model.Provider
		used     float64
		reset    string
	}{
		{model.Claude, 0, "2026-12-10 04:00"},
		{model.Codex, 10, "2026-12-09 09:00"},
	} {
		t.Run(string(tc.provider), func(t *testing.T) {
			p := Defaults(tc.provider, madrid)
			st := State{Now: at("2026-12-03 09:00"), WeeklyStarted: true,
				WeeklyUsed: tc.used, WeeklyReset: at(tc.reset)}
			st.Credits = []model.ResetCredit{credit("c1", tc.provider, st.Now.Add(-time.Hour), st.WeeklyReset.Add(time.Hour))}

			r := Analyze(st, p)
			c := r.Credits[0]
			if r.Mode != Balanced || c.Status != Salvable || !c.UsefulExpiry.Equal(st.WeeklyReset) {
				t.Fatalf("mode = %s, credit = %+v", r.Mode, c)
			}
			near(t, "credit value", c.Value, 100, 1e-8)
			if c.ValueAtCeiling != c.Value || !reflect.DeepEqual(r.Advice, advise(st, r, p)) {
				t.Fatalf("balanced credit = %+v, advice = %+v", c, r.Advice)
			}
			if len(r.Today.Slots) != 2 || !reflect.DeepEqual(r.Today.Slots, r.Calendar.Slots[:2]) {
				t.Fatalf("today = %+v, first calendar slots = %+v", r.Today, r.Calendar.Slots[:2])
			}
			assertCreditWeek(t, st, r, p)
			near(t, "work before reset", pointsBefore(r.Calendar.Slots, st.WeeklyReset), 200-tc.used, 1e-8)
			near(t, "weekly balance before redeem", pointsBefore(r.Calendar.Slots, c.RedeemAt), 100-tc.used, 1e-8)
			fast := selectCredits(st, p.Stretch())[0]
			if !c.RedeemAt.After(fast.RedeemAt) || !c.LatestStart.Equal(fast.LatestStart) {
				t.Fatalf("paced redeem/latest = %v/%v, ceiling = %v/%v",
					c.RedeemAt, c.LatestStart, fast.RedeemAt, fast.LatestStart)
			}
		})
	}
}

func TestCreditPacingFallsBackAndReportsNormalPartialValue(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{Now: at("2026-12-03 09:00"), WeeklyStarted: true,
		WeeklyUsed: 65, WeeklyReset: at("2026-12-06 04:00")}
	st.Credits = []model.ResetCredit{credit("c1", model.Codex, st.Now.Add(-time.Hour), st.WeeklyReset.Add(time.Hour))}
	r := Analyze(st, p)
	c := r.Credits[0]
	if r.Mode != Intensive || len(r.Today.Slots) != p.MaxWindowsPerDay || c.Status != AtRisk {
		t.Fatalf("mode = %s, today = %+v, credit = %+v", r.Mode, r.Today, c)
	}
	near(t, "normal credit value", c.Value, 16, 1e-8)
	near(t, "work before reset at the ceiling", pointsBefore(r.Calendar.Slots, st.WeeklyReset), 35+6*16, 1e-8)
	near(t, "ceiling credit value", c.ValueAtCeiling, 96, 1e-8)
	if !strings.Contains(r.Advice.Why, "Apretando salvas ~96 de 100 puntos del reinicio «c1»; a tu ritmo normal, ~16.") {
		t.Fatalf("advice = %+v", r.Advice)
	}
}

func TestCreditPacingReportsBothEstimatesOnExpiryDay(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	p.PointsPerWindow = 19.1
	st := State{
		Now: at("2026-12-10 04:26"), WeeklyStarted: true, WeeklyUsed: 2.1,
		WeeklyReset: at("2026-12-17 04:00"),
		Session:     Session{Started: true, UsedPercent: 15.4, ResetsAt: at("2026-12-10 09:00")},
	}
	st.Credits = []model.ResetCredit{credit("c1", model.Claude, st.Now.Add(-time.Hour), at("2026-12-10 23:00"))}
	r := Analyze(st, p)
	c := r.Credits[0]
	if r.Mode != Intensive || len(r.Today.Slots) != 3 || c.ValueAtCeiling <= c.Value {
		t.Fatalf("mode = %s, today = %+v, credit = %+v", r.Mode, r.Today, c)
	}
	want := fmt.Sprintf("Apretando salvas ~%.0f de 100 puntos del reinicio «c1»; a tu ritmo normal, ~%.0f.", c.ValueAtCeiling, c.Value)
	if !strings.Contains(r.Advice.Why, want) {
		t.Fatalf("advice = %q, want %q", r.Advice.Why, want)
	}

	p.WindowsPerDay = p.MaxWindowsPerDay
	p.WeekendMode = WeekendNever
	r = Analyze(st, p)
	c = r.Credits[0]
	want = fmt.Sprintf("A tu ritmo normal salvas ~%.0f de 100 puntos del reinicio «c1».", c.Value)
	if c.ValueAtCeiling != c.Value || !strings.Contains(r.Advice.Why, want) {
		t.Fatalf("equal partial values = %+v, advice = %q", c, r.Advice.Why)
	}
}

func TestCreditPacingFrontLoadsWhenRedeemRestartsWeek(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	p.RedeemRestartsWeek = true
	st := State{Now: at("2026-12-03 09:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-10 04:00")}
	st.Credits = []model.ResetCredit{credit("c1", model.Claude, st.Now.Add(-time.Hour), st.WeeklyReset.Add(time.Hour))}
	r := Analyze(st, p)
	c := r.Credits[0]
	fast := selectCredits(st, p.Stretch())[0]
	if r.Mode != Intensive || len(r.Today.Slots) != p.MaxWindowsPerDay || !c.RedeemAt.Equal(fast.RedeemAt) {
		t.Fatalf("mode = %s, today = %+v, credit = %+v", r.Mode, r.Today, c)
	}
	if c.ValueAtCeiling != c.Value {
		t.Fatalf("credit with a new weekly clock = %+v", c)
	}
	if len(r.Calendar.Resets) == 0 || !r.Calendar.Resets[0].Equal(c.RedeemAt.Add(p.WeekDuration)) {
		t.Fatalf("resets = %v, redeem = %v", r.Calendar.Resets, c.RedeemAt)
	}
}

func assertCreditWeek(t *testing.T, st State, r Report, p Params) {
	t.Helper()
	days := map[string]int{}
	for _, s := range r.Calendar.Slots {
		if s.Start.Before(st.WeeklyReset) {
			days[s.Start.In(p.Location).Format("2006-01-02")]++
		}
	}
	for day, n := range days {
		if n > p.MaxWindowsPerDay {
			t.Fatalf("%s has %d windows, ceiling = %d", day, n, p.MaxWindowsPerDay)
		}
	}
	for date := p.clockOn(st.Now, p.Bands[st.Now.In(p.Location).Weekday()][0].Start); date.Before(st.WeeklyReset); date = date.AddDate(0, 0, 1) {
		if days[date.Format("2006-01-02")] < 2 {
			t.Fatalf("fewer than two windows on %s: %v", date, days)
		}
	}
}

func pointsBefore(slots []Slot, cutoff time.Time) float64 {
	var points float64
	for _, s := range slots {
		if s.Start.Before(cutoff) {
			points += s.Points
		}
	}
	return points
}
