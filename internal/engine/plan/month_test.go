package plan

import (
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestProjectMonthLocalWeeksAndTotals(t *testing.T) {
	p := Defaults(model.Codex, madrid).Stretch()
	st := State{Now: at("2026-03-26 00:00"), WeeklyStarted: true, WeeklyUsed: 100, WeeklyReset: at("2026-03-31 00:00")}
	m := ProjectMonth(st, nil, p)
	end := st.Now.AddDate(0, 0, 28)
	if len(m.Weeks) != 5 || !m.Weeks[0].From.Equal(st.Now) || !m.Weeks[4].To.Equal(end) {
		t.Fatalf("month boundaries: %+v", m.Weeks)
	}
	for i, w := range m.Weeks[1:] {
		if w.From.Weekday() != time.Monday || w.From.Hour() != 0 || !w.From.Equal(m.Weeks[i].To) {
			t.Fatalf("week does not start on local Monday: %+v", w)
		}
	}
	near(t, "available", m.Totals.Available, 400, 0.01)
	near(t, "planned", m.Totals.Planned, ProjectTimeline(st, nil, end, p).Points, 0.01)
	if m.Weeks[0].DeadDays != 4 || m.MaxDeadDays != 5 {
		t.Fatalf("expected a five-day streak across the week boundary: %+v", m)
	}
}

func TestProjectMonthDoesNotCountIdleWeekendsWithQuota(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	p.WindowsPerDay = 1
	st := State{Now: at("2026-12-05 00:00")}
	m := ProjectMonth(st, nil, p)
	if m.Totals.DeadDays != 0 {
		t.Fatalf("idle days with quota counted as exhausted: %+v", m)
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
