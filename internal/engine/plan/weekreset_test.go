package plan

import (
	"fmt"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

// realCodexState reproduce el plan de personal-codex del 2026-12-10 a las 16:10 (copia de
// /api/plan): semana al 75 %, reinicio natural el sábado 12 a las 16:37 y dos reinicios
// extraordinarios. Con el supuesto antiguo, el sábado salían las ventanas 14:00–19:00 y
// 16:37–21:37. Ver C-25.
func realCodexState(t *testing.T) (State, Params) {
	t.Helper()
	parse := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	applicable := true
	st := State{Now: parse("2026-12-10T16:10:55.583488+01:00"), WeeklyStarted: true, WeeklyUsed: 75,
		WeeklyReset: parse("2026-12-12T15:37:21Z"),
		Credits: []model.ResetCredit{
			{ID: "a", Provider: model.Codex, Status: "available", ExpiresAt: parse("2026-12-12T20:10:09.388651Z"), ApplicableNow: &applicable},
			{ID: "b", Provider: model.Codex, Status: "available", ExpiresAt: parse("2026-12-26T04:53:50.616741Z"), ApplicableNow: &applicable},
		}}
	p := Defaults(model.Codex, madrid)
	p.PointsPerWindow = 15.310077519379844
	return st, p
}

func calendars(r Report) map[string]Timeline {
	return map[string]Timeline{
		"calendar": r.Calendar, "calendar_no_redeem": r.CalendarNoRedeem,
		"calendar_month": r.CalendarMonth, "calendar_month_no_redeem": r.CalendarMonthNoRedeem,
	}
}

// overlapCases cubre el caso real y reinicios naturales a media franja, con y sin sesión
// en curso que cruce el reinicio, con los dos valores del supuesto.
func overlapCases(t *testing.T) map[string]func() (State, Params) {
	return map[string]func() (State, Params){
		"real codex": func() (State, Params) { return realCodexState(t) },
		"codex reset 18:44": func() (State, Params) {
			return State{Now: at("2026-12-10 09:00"), WeeklyStarted: true, WeeklyReset: at("2026-12-16 18:44")}, Defaults(model.Codex, madrid)
		},
		"claude session across reset": func() (State, Params) {
			st := State{Now: at("2026-12-09 12:00"), WeeklyStarted: true, WeeklyUsed: 80, WeeklyReset: at("2026-12-09 13:00"),
				Session: Session{Started: true, UsedPercent: 30, ResetsAt: at("2026-12-09 15:30")}}
			st.Credits = []model.ResetCredit{credit("c1", model.Claude, st.Now.Add(-time.Hour), at("2026-12-20 23:00"))}
			return st, Defaults(model.Claude, madrid)
		},
	}
}

func TestCalendarSlotsNeverOverlap(t *testing.T) {
	for name, build := range overlapCases(t) {
		for _, restarts := range []bool{false, true} {
			for _, fill := range []time.Duration{5 * time.Hour, 3 * time.Hour} {
				for _, redeemRestarts := range []bool{false, true} {
					st, p := build()
					p.WeeklyResetRestartsSession, p.FillTime, p.RedeemRestartsWeek = restarts, fill, redeemRestarts
					for cal, tl := range calendars(Analyze(st, p)) {
						for i := 1; i < len(tl.Slots); i++ {
							prev, next := tl.Slots[i-1], tl.Slots[i]
							if next.Start.Before(prev.End) {
								t.Errorf("%s restarts=%v fill=%v redeemRestarts=%v %s: %s–%s overlaps %s–%s", name, restarts, fill,
									redeemRestarts, cal, prev.Start.In(madrid).Format("Mon 02 15:04"), prev.End.In(madrid).Format("15:04"),
									next.Start.In(madrid).Format("Mon 02 15:04"), next.End.In(madrid).Format("15:04"))
							}
						}
					}
				}
			}
		}
	}
}

// Una ventana de 5 h no da más de PointsPerWindow: se suma lo que empieza dentro de las 5 h
// desde cada apertura, hasta el siguiente canje, que sí reinicia la ventana.
func TestSessionCapHoldsAcrossNaturalReset(t *testing.T) {
	for name, build := range overlapCases(t) {
		st, p := build()
		p.FillTime = 3 * time.Hour
		for cal, tl := range calendars(Analyze(st, p)) {
			for _, s := range tl.Slots {
				opened := s.openedAt()
				end := opened.Add(p.WindowDuration)
				for _, r := range tl.Redeems {
					if r.After(opened) && r.Before(end) {
						end = r
					}
				}
				sum := 0.0
				for _, other := range tl.Slots {
					if !other.Start.Before(opened) && other.Start.Before(end) {
						sum += other.Points
					}
				}
				if s.Current {
					sum += st.Session.UsedPercent / 100 * p.PointsPerWindow
				}
				if sum > p.PointsPerWindow+1e-6 {
					t.Errorf("%s %s: window opened %s has %.2f points, cap %.2f", name, cal,
						opened.In(madrid).Format("Mon 02 15:04"), sum, p.PointsPerWindow)
				}
			}
		}
	}
}

func TestRealCaseSaturdayKeepsSessionAcrossReset(t *testing.T) {
	st, p := realCodexState(t)
	r := Analyze(st, p)
	var got []string
	for _, s := range r.Calendar.Slots {
		if s.Start.In(madrid).Day() == 12 {
			got = append(got, fmt.Sprintf("%s-%s %.2f", s.Start.In(madrid).Format("15:04"), s.End.In(madrid).Format("15:04"), s.Points))
		}
	}
	// El tramo de las 14:00 acaba en el reinicio; la misma ventana sigue hasta las 19:00 y
	// lo que se gasta en ella ya cuenta en la semana nueva. La siguiente se abre a las 19:00.
	want := []string{"09:00-14:00 15.31", "14:00-16:37 8.03", "16:37-19:00 7.28", "19:00-00:00 15.31"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("Saturday 12 = %v, want %v", got, want)
	}
	for _, s := range r.Calendar.Slots {
		if s.Current && !s.Start.Equal(st.Now) {
			t.Fatalf("only the session in progress now is current: %+v", s)
		}
	}
}

// Con el supuesto antiguo y FillTime igual a la ventana, los totales no cambian: el recorte
// de End en el reinicio es solo de presentación.
func TestRestartingSessionKeepsCalendarTotals(t *testing.T) {
	st, p := realCodexState(t)
	p.WeeklyResetRestartsSession = true
	r := Analyze(st, p)
	for cal, want := range map[string]float64{
		"calendar": 278.96036821705417, "calendar_no_redeem": 125,
		"calendar_month": 478.96036821705405, "calendar_month_no_redeem": 325,
	} {
		near(t, cal, calendars(r)[cal].Points, want, 0.01)
	}
	var got []string
	for _, s := range r.Calendar.Slots {
		if s.Start.In(madrid).Day() == 12 && s.Start.In(madrid).Hour() >= 14 {
			got = append(got, s.Start.In(madrid).Format("15:04")+"-"+s.End.In(madrid).Format("15:04"))
		}
	}
	if want := []string{"14:00-16:37", "16:37-21:37"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("Saturday 12 = %v, want %v", got, want)
	}
}

func TestWeeklyResetKeepsSessionByDefault(t *testing.T) {
	for _, provider := range []model.Provider{model.Claude, model.Codex} {
		if Defaults(provider, madrid).WeeklyResetRestartsSession {
			t.Fatalf("%s: the natural weekly reset must not restart the 5 h window by default (RESEARCH.md §2.7)", provider)
		}
	}
}

// La continuación de una ventana planificada se gasta dentro de las franjas, como el resto.
func TestCarriedSessionSpendsInsideBands(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	carried := Session{Started: true, UsedPercent: 20, ResetsAt: at("2026-12-10 03:00"), carried: true}
	if slots := Project(at("2026-12-10 01:00"), at("2026-12-17 01:00"), carried, 100, p); len(slots) == 0 || slots[0].Current {
		t.Fatalf("a continuation outside the bands spends nothing: %+v", slots)
	}
	carried.ResetsAt = at("2026-12-10 10:00")
	slots := Project(at("2026-12-10 08:00"), at("2026-12-17 08:00"), carried, 100, p)
	if len(slots) == 0 || !slots[0].Current || !slots[0].Start.Equal(at("2026-12-10 09:00")) {
		t.Fatalf("the continuation starts with the band: %+v", slots)
	}
	near(t, "continuation points", slots[0].Points, p.PointsPerWindow/5, 1e-9)
	if !slots[1].Start.Equal(at("2026-12-10 10:00")) {
		t.Fatalf("the next window opens when the carried one ends: %+v", slots[1])
	}
}
