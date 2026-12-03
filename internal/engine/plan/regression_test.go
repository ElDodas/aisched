package plan

import (
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

// DayStart es "hora local", pero Project suma una duración a la medianoche. El domingo
// 25-oct-2026 (fin del horario de verano) la medianoche + 9 h son las 08:00 de reloj.
func TestReviewDSTDayStartOctober(t *testing.T) {
	p := Defaults(model.Codex, madrid).Stretch() // el techo usa el fin de semana
	slots := Project(at("2026-10-25 00:30"), at("2026-10-26 00:00"), Session{}, 100, p)
	if len(slots) == 0 {
		t.Fatal("no slots")
	}
	if h := slots[0].Start.In(madrid).Hour(); h != 9 {
		t.Fatalf("first window on DST-end day starts at %v, want 09:00", slots[0].Start.In(madrid))
	}
}

// Mismo defecto en primavera: el 28-mar-2027 la medianoche + 9 h son las 10:00.
func TestReviewDSTDayStartMarch(t *testing.T) {
	p := Defaults(model.Codex, madrid).Stretch()
	slots := Project(at("2027-03-27 23:59").Add(2*time.Minute), at("2027-03-29 00:00"), Session{}, 100, p)
	if len(slots) == 0 {
		t.Fatal("no slots")
	}
	if h := slots[0].Start.In(madrid).Hour(); h != 9 {
		t.Fatalf("first window on DST-start day starts at %v, want 09:00", slots[0].Start.In(madrid))
	}
}

// Una sesión abierta ayer que cruza la medianoche no es una de las ventanas de hoy: a las
// 00:30 con la sesión reiniciando a las 03:00, hoy siguen cabiendo WindowsPerDay ventanas.
func TestReviewSessionSpanningMidnightEatsTodaysWindow(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	now := at("2026-12-08 00:30") // martes
	s := Session{Started: true, UsedPercent: 50, ResetsAt: at("2026-12-08 03:00")}
	slots := Project(now, at("2026-12-09 00:00"), s, 100, p)
	n := 0
	for _, sl := range slots {
		if !sl.Current {
			n++
		}
	}
	if n != p.WindowsPerDay {
		t.Fatalf("Tuesday gets %d new windows after a session opened on Monday, want %d", n, p.WindowsPerDay)
	}
}

// Semana agotada (100 %) con un reinicio que caduca dentro de una semana: lo útil es
// canjearlo ya. ReachAt(nil, 0) devuelve ok=false, así que la semana en curso se descarta y
// el canje se planifica en la semana siguiente.
func TestReviewExhaustedWeekRedeemsInCurrentWeek(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{
		Now:           at("2026-12-05 12:00"),
		WeeklyStarted: true, WeeklyUsed: 100, WeeklyReset: at("2026-12-09 18:40"),
		Credits: []model.ResetCredit{credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10"))},
	}
	c := AnalyzeCredits(st, p.Stretch())[0]
	if c.RedeemAt.IsZero() || !c.RedeemAt.Before(st.WeeklyReset) {
		t.Fatalf("exhausted week: redeem planned at %v (useful %v), want now, before the natural reset %v",
			c.RedeemAt.In(madrid), c.UsefulExpiry.In(madrid), st.WeeklyReset.In(madrid))
	}
}

// Regla 1 de advise: semana agotada a 2 h del reinicio natural y un reinicio que caduca en
// 20 días. Canjear ahora rinde ~2 h de gasto; el motor planifica el canje otra semana, pero
// la instrucción dice "Canjea ahora".
func TestReviewAdviceRedeemNowContradictsPlan(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{
		Now:           at("2026-12-07 12:00"),
		WeeklyStarted: true, WeeklyUsed: 100, WeeklyReset: at("2026-12-07 14:00"),
		Credits: []model.ResetCredit{credit("c1", model.Codex, at("2026-11-27 21:10"), at("2026-12-27 21:10"))},
	}
	r := Analyze(st, p)
	c := r.Credits[0]
	if r.Advice.Text == "Canjea ahora el reinicio" && c.RedeemAt.Sub(st.Now) > time.Hour {
		t.Fatalf("advice says redeem now, but the plan redeems at %v (value %.1f)", c.RedeemAt.In(madrid), c.Value)
	}
}

// Modo equilibrado (el que resuelve el adaptativo sin reinicios): el tope diario divide por
// días naturales, pero el fin de semana no abre ventanas. Lunes 09:00 con 100 puntos y 7
// días: tope 16 × 5 laborables = 80. El plan de la semana deja 20 puntos sin gastar y no lo
// avisa (Stretch=false porque el ritmo normal sin tope sí llega).
func TestReviewBalancedPlanLosesQuota(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{
		Now:           at("2026-12-07 09:00"),
		WeeklyStarted: true, WeeklyUsed: 0, WeeklyReset: at("2026-12-14 09:00"),
	}
	r := Analyze(st, p)
	if r.Mode != Balanced {
		t.Fatalf("mode %s", r.Mode)
	}
	if got := Total(r.Week.Slots); got < r.Week.Reachable-0.5 {
		t.Fatalf("balanced plan spends %.1f of %.1f reachable points (stretch=%v, lost=%.1f)",
			got, r.Week.Reachable, r.Week.Stretch, r.Week.Lost)
	}
}

// El calendario se proyecta al ritmo normal pero las fechas de canje salen del ritmo máximo:
// el canje aparece en el calendario con la semana sin agotar.
func TestReviewCalendarRedeemsBeforeFull(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{
		Now:           at("2026-12-03 09:00"), // jueves
		WeeklyStarted: true, WeeklyUsed: 0, WeeklyReset: at("2026-12-09 09:00"),
		Credits: []model.ResetCredit{credit("c1", model.Codex, at("2026-11-27 21:10"), at("2026-12-20 21:10"))},
	}
	r := Analyze(st, p)
	if len(r.Calendar.Redeems) == 0 {
		t.Fatal("no redeem in calendar")
	}
	first := r.Calendar.Redeems[0]
	spent := 0.0
	for _, s := range r.Calendar.Slots {
		if s.Start.Before(first) {
			spent += s.Points
		}
	}
	if spent < 100-st.WeeklyUsed-1 {
		t.Fatalf("calendar redeems at %v after spending only %.1f of %.1f points",
			first.In(madrid), spent, 100-st.WeeklyUsed)
	}
}

// Dos reinicios de Codex con caducidades distintas (12 y 26 de diciembre) no se canjean en
// la misma semana si el segundo cabe en la siguiente: el usuario quiere el mes parejo.
func TestTwoCreditsSpreadAcrossWeeks(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{Now: at("2026-12-03 09:00"), WeeklyStarted: true, WeeklyUsed: 10, WeeklyReset: at("2026-12-09 18:44"),
		Credits: []model.ResetCredit{
			credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10")),
			credit("c2", model.Codex, at("2026-11-26 05:53"), at("2026-12-26 05:53")),
		}}
	r := Analyze(st, p)
	if len(r.Credits) != 2 {
		t.Fatalf("credits = %d", len(r.Credits))
	}
	if r.Credits[0].UsefulExpiry.Equal(r.Credits[1].UsefulExpiry) {
		t.Fatalf("both credits planned in the same week (useful %v): spread them",
			r.Credits[0].UsefulExpiry.In(madrid))
	}
}
