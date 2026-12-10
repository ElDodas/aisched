package plan

import (
	"slices"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestAnalyzeMonthCalendarHorizons(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	// La segunda semana incluye el cambio de hora de marzo.
	st := State{Now: at("2026-03-19 14:30").UTC()}
	r := Analyze(st, p)
	for _, tc := range []struct {
		name string
		tl   Timeline
		want time.Time
	}{
		{"calendar", r.Calendar, at("2026-03-30 00:00")},
		{"calendar_no_redeem", r.CalendarNoRedeem, at("2026-03-30 00:00")},
		{"calendar_month", r.CalendarMonth, at("2026-04-13 00:00")},
		{"calendar_month_no_redeem", r.CalendarMonthNoRedeem, at("2026-04-13 00:00")},
	} {
		if !tc.tl.To.Equal(tc.want) {
			t.Errorf("%s ends at %v, want %v", tc.name, tc.tl.To, tc.want)
		}
		if tc.tl.Slots == nil || tc.tl.Redeems == nil || tc.tl.Resets == nil {
			t.Errorf("%s has a nil list", tc.name)
		}
	}
}

func TestAnalyzeMonthCalendarIncludesLaterRedeems(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{Now: at("2026-12-03 09:00"), WeeklyStarted: true, WeeklyUsed: 10,
		WeeklyReset: at("2026-12-09 18:44"),
		Credits: []model.ResetCredit{
			credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10")),
			credit("c2", model.Codex, at("2026-11-26 05:53"), at("2026-12-26 05:53")),
			credit("c3", model.Codex, at("2026-12-01 09:00"), at("2026-12-27 21:10")),
		},
	}
	r := Analyze(st, p)
	var want []time.Time
	var later bool
	for _, c := range r.Credits {
		if c.Status != Unsalvable && !c.RedeemAt.IsZero() && c.RedeemAt.Before(r.CalendarMonth.To) {
			want = append(want, c.RedeemAt)
			later = later || !c.RedeemAt.Before(r.Calendar.To)
		}
	}
	if !later {
		t.Fatalf("expected a planned redeem after the two-week horizon, got %+v", r.Credits)
	}
	if !slices.EqualFunc(r.CalendarMonth.Redeems, want, time.Time.Equal) {
		t.Errorf("month redeems = %v, want %v", r.CalendarMonth.Redeems, want)
	}
	if len(r.CalendarMonthNoRedeem.Redeems) != 0 {
		t.Errorf("month without redeems has %v", r.CalendarMonthNoRedeem.Redeems)
	}
}

func TestProjectMonthLocalWeeksAndTotals(t *testing.T) {
	p := Defaults(model.Codex, madrid).Stretch()
	st := State{Now: at("2026-03-26 00:00"), WeeklyStarted: true, WeeklyUsed: 100, WeeklyReset: at("2026-03-31 00:00")}
	m := ProjectMonth(st, nil, p)
	end := at("2026-04-20 00:00")
	if len(m.Weeks) != 4 || !m.Weeks[0].From.Equal(at("2026-03-23 00:00")) || !m.Weeks[3].To.Equal(end) {
		t.Fatalf("month boundaries: %+v", m.Weeks)
	}
	for i, w := range m.Weeks[1:] {
		if w.From.Weekday() != time.Monday || w.From.Hour() != 0 || !w.From.Equal(m.Weeks[i].To) {
			t.Fatalf("week does not start on local Monday: %+v", w)
		}
	}
	near(t, "planned", m.Totals.Planned, ProjectTimeline(st, nil, end, p).Points, 0.01)
	if m.Weeks[0].DeadDays != 4 || m.MaxDeadDays != 5 {
		t.Fatalf("expected a five-day streak across the week boundary: %+v", m)
	}
}

func TestMonthSeparatesCarryoverFromExpiredPoints(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{Now: at("2026-12-03 09:00"), WeeklyStarted: true,
		WeeklyReset: at("2026-12-09 18:44"), WeeklyUsed: 20}
	m := ProjectMonth(st, nil, p)
	if w := m.Weeks[0]; w.Lost != 0 || w.Carryover <= 0 || w.Planned+w.Carryover != 80 {
		t.Fatalf("balance should carry over the first weekend: %+v", w)
	}
	near(t, "lost after next reset", m.Weeks[1].Lost, 0, 1e-9)
	st.Now, st.WeeklyReset = at("2026-12-06 22:00"), at("2026-12-07 02:00")
	for i := range p.Bands {
		p.Bands[i][0].End = 21 * time.Hour
	}
	m = ProjectMonth(st, nil, p)
	if m.Weeks[0].Lost != 0 || m.Weeks[0].Carryover != 80 || m.Weeks[1].Lost != 80 {
		t.Fatalf("balance should expire in the week of the reset: %+v", m.Weeks[:2])
	}
}
func TestProjectMonthDoesNotCountIdleWeekendsWithQuota(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{Now: at("2026-12-03 04:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-10 04:00")}
	m := ProjectMonth(st, nil, p)
	if m.Weeks[0].DeadDays != 0 {
		t.Fatalf("idle days with quota counted as exhausted: %+v", m.Weeks[0])
	}
}

func TestCreditSmoothingChoosesLaterWeek(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	p.RedeemRestartsWeek = true
	st := State{Now: at("2026-12-07 00:00"), WeeklyStarted: true,
		WeeklyReset: at("2026-12-08 00:00"), WeeklyUsed: 70}
	st.Credits = []model.ResetCredit{credit("c1", model.Codex, st.Now.Add(-time.Hour), st.WeeklyReset.Add(-time.Second))}
	early := AnalyzeCredits(st, p)[0]
	if early.Value < 90 || !early.RedeemAt.Before(st.WeeklyReset) {
		t.Fatalf("expected exactly one qualifying option in the current week: %+v", early)
	}
	st.Credits[0].ExpiresAt = at("2026-12-21 23:59")
	smoothed := AnalyzeCredits(st, p)[0]
	if smoothed.Value < 90 || !smoothed.RedeemAt.Equal(at("2026-12-11 10:15")) {
		t.Fatalf("expected the later qualifying option: %+v", smoothed)
	}
	earlyMonth := ProjectMonth(st, []Credit{early}, p)
	smoothedMonth := ProjectMonth(st, []Credit{smoothed}, p)
	if earlyMonth.MaxDeadDays != 3 || smoothedMonth.MaxDeadDays != 1 {
		t.Fatalf("dead streaks before/after smoothing = %d/%d, want 3/1", earlyMonth.MaxDeadDays, smoothedMonth.MaxDeadDays)
	}
}
