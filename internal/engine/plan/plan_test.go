package plan

import (
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

var madrid = func() *time.Location {
	l, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		panic(err)
	}
	return l
}()

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, madrid)
	if err != nil {
		panic(err)
	}
	return t
}

func credit(id string, p model.Provider, granted, expires time.Time) model.ResetCredit {
	return model.ResetCredit{ID: id, Provider: p, Title: id, Status: "available", GrantedAt: granted, ExpiresAt: expires, ResetsLeft: 1}
}

func near(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if got < want-tol || got > want+tol {
		t.Fatalf("%s = %.2f, want %.2f ± %.2f", name, got, want, tol)
	}
}

// Caso real 1 (RESEARCH.md §8.1): Codex el 2026-12-02 18:40 con las dos ventanas sin
// iniciar y dos reinicios. La semana arranca con el primer uso, así que la caducidad útil
// del primero es hoy + 7 días = 9-dic 18:40, tres días antes de la declarada.
func TestCodexTwoCreditsUnstartedWeek(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{
		Now: at("2026-12-02 18:40"),
		Credits: []model.ResetCredit{
			credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10")),
			credit("c2", model.Codex, at("2026-11-26 05:53"), at("2026-12-26 05:53")),
		},
	}
	r := Analyze(st, p)
	if len(r.Credits) != 2 {
		t.Fatalf("credits = %d", len(r.Credits))
	}
	c1 := r.Credits[0]
	if !c1.UsefulExpiry.Equal(at("2026-12-09 18:40")) {
		t.Fatalf("useful expiry = %v, want 2026-12-09 18:40", c1.UsefulExpiry.In(madrid))
	}
	if !c1.RedeemAt.Before(c1.UsefulExpiry) || c1.RedeemAt.Before(at("2026-12-04 00:00")) {
		t.Fatalf("redeem at %v: must be after spending ~100 points and before useful expiry", c1.RedeemAt.In(madrid))
	}
	if c1.LatestStart.IsZero() || !c1.LatestStart.After(st.Now) || !c1.LatestStart.Before(c1.UsefulExpiry) {
		t.Fatalf("latest start = %v", c1.LatestStart)
	}
	if c1.Status == Unsalvable {
		t.Fatalf("first credit must be recoverable, got %s", c1.Status)
	}
	if r.Week.Started || r.Week.Lost != 0 {
		t.Fatal("an unstarted week loses nothing")
	}
}

// Caso real 2: Claude el 2026-12-02 18:34, semana al 30,4 % con reinicio a las 04:00 del
// día siguiente y ventana de 5 h al 23,6 % hasta las 22:50. El motor no puede decir
// "quedan 70": tiene que separar lo rescatable de lo perdido.
func TestClaudeRescueBeforeNaturalReset(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	st := State{
		Now:           at("2026-12-02 18:34"),
		Session:       Session{Started: true, UsedPercent: 23.6, ResetsAt: at("2026-12-02 22:50")},
		WeeklyStarted: true, WeeklyUsed: 30.4, WeeklyReset: at("2026-12-03 04:00"),
	}
	r := Analyze(st, p)
	near(t, "remaining", r.Week.Remaining, 69.6, 0.01)
	// Antes contaba una ventana nueva a las 22:50. Solo cabe gastar la vigente.
	near(t, "reachable", r.Week.Reachable, 9.932, 0.001)
	near(t, "lost", r.Week.Lost, 59.668, 0.001)
	if r.Advice.Severity != "urgente" || !strings.Contains(r.Advice.Text, "se pierden") {
		t.Fatalf("advice = %+v", r.Advice)
	}
}

// Caso real 3 (RESEARCH.md §8.2): reinicio de Claude con caducidad declarada 10-dic 23:00.
// La semana en la que se puede usar reinicia el 10-dic a las 04:00: esa es la caducidad útil.
func TestClaudeUsefulExpiryIsNaturalReset(t *testing.T) {
	p := Defaults(model.Claude, madrid)
	st := State{
		Now:           at("2026-12-02 18:40"),
		Session:       Session{Started: true, UsedPercent: 24, ResetsAt: at("2026-12-02 22:50")},
		WeeklyStarted: true, WeeklyUsed: 30.4, WeeklyReset: at("2026-12-03 04:00"),
		Credits: []model.ResetCredit{credit("full-reset-2611", model.Claude, at("2026-11-10 22:30"), at("2026-12-10 23:00"))},
	}
	r := Analyze(st, p)
	c := r.Credits[0]
	if !c.UsefulExpiry.Equal(at("2026-12-10 04:00")) {
		t.Fatalf("useful expiry = %v, want 2026-12-10 04:00", c.UsefulExpiry.In(madrid))
	}
	if !c.RedeemAt.After(at("2026-12-03 04:00")) || !c.RedeemAt.Before(at("2026-12-10 04:00")) {
		t.Fatalf("redeem at %v: must fall in the week of 3 to 10 December", c.RedeemAt.In(madrid))
	}
}

// Un reinicio cuya fase de gasto ya no cabe se marca como tal y no genera un plan imposible.
func TestUnsalvableCreditGivesNoImpossiblePlan(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{
		Now:           at("2026-12-09 09:00"),
		WeeklyStarted: true, WeeklyUsed: 0, WeeklyReset: at("2026-12-15 09:00"),
		Credits: []model.ResetCredit{credit("late", model.Codex, at("2026-11-12 09:00"), at("2026-12-09 12:00"))},
	}
	c := Analyze(st, p).Credits[0]
	if c.Status == Salvable || !c.LatestStart.IsZero() {
		t.Fatalf("credit = %+v", c)
	}
}

// Con la semana agotada y un reinicio útil, la instrucción es canjear, no esperar.
func TestAdviceRedeemWhenWeekExhausted(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{
		Now:           at("2026-12-05 12:00"),
		WeeklyStarted: true, WeeklyUsed: 100, WeeklyReset: at("2026-12-09 18:40"),
		Credits: []model.ResetCredit{credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10"))},
	}
	if a := Analyze(st, p).Advice; a.Text != "Canjea ahora el reinicio" {
		t.Fatalf("advice = %+v", a)
	}
}

// Disponibilidad: nunca más de WindowsPerDay ventanas en un mismo día, ni antes de DayStart.
func TestProjectRespectsAvailability(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	slots := Project(at("2026-12-03 07:00"), at("2026-12-10 07:00"), Session{}, 1000, p)
	perDay := map[string]int{}
	for _, s := range slots {
		local := s.Start.In(madrid)
		perDay[local.Format("01-02")]++
		if local.Hour() < 9 && perDay[local.Format("01-02")] == 1 {
			t.Fatalf("window before day start: %v", local)
		}
	}
	for d, n := range perDay {
		if n > p.WindowsPerDay {
			t.Fatalf("%s has %d windows", d, n)
		}
	}
	// Una ventana final que no cabe entera no cuenta como completa.
	last := Project(at("2026-12-03 09:00"), at("2026-12-03 10:00"), Session{}, 100, p)
	if len(last) != 1 || last[0].Points >= p.PointsPerWindow {
		t.Fatalf("partial final window = %+v", last)
	}
}

// Con el supuesto de que canjear reinicia la semana, el valor de un reinicio no se recorta.
func TestRedeemRestartsWeekAssumption(t *testing.T) {
	st := State{
		Now:           at("2026-12-03 09:00"),
		WeeklyStarted: true, WeeklyUsed: 0, WeeklyReset: at("2026-12-09 18:40"),
		Credits: []model.ResetCredit{credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10"))},
	}
	cons := Analyze(st, Defaults(model.Codex, madrid)).Credits[0]
	p := Defaults(model.Codex, madrid)
	p.RedeemRestartsWeek = true
	free := Analyze(st, p).Credits[0]
	if free.Value < cons.Value || free.Value < 99 {
		t.Fatalf("restart value %.1f, conservative %.1f", free.Value, cons.Value)
	}
	if !strings.Contains(cons.Assumption, "conservador") {
		t.Fatal("the assumption in use must be stated")
	}
}

func TestRate(t *testing.T) {
	reset := at("2026-12-02 22:50")
	mk := func(when time.Time, used float64, r time.Time) model.Sample {
		return model.Sample{CapturedAt: when, Windows: []model.Window{model.NewWindow(model.Session, "all", used, 5*time.Hour, r, true)}}
	}
	if r := RateOf([]model.Sample{mk(at("2026-12-02 18:00"), 10, reset)}, model.Session, "all"); r.PerHour != nil || r.Reason != FewSamples {
		t.Fatalf("one sample: %+v", r)
	}
	h := []model.Sample{
		mk(at("2026-12-02 16:00"), 90, at("2026-12-02 17:50")), // ventana anterior: no cuenta
		mk(at("2026-12-02 18:00"), 10, reset),
		mk(at("2026-12-02 20:00"), 50, reset),
	}
	r := RateOf(h, model.Session, "all")
	if r.PerHour == nil || *r.PerHour != 20 || r.Samples != 2 {
		t.Fatalf("rate = %+v", r)
	}
	short := []model.Sample{mk(at("2026-12-02 18:00"), 10, reset), mk(at("2026-12-02 18:00").Add(20*time.Second), 11, reset)}
	if r := RateOf(short, model.Session, "all"); r.Reason != ShortSignal {
		t.Fatalf("short signal: %+v", r)
	}
}

// Encadenar dos reinicios: el segundo no debe canjearse cuando casi no queda tiempo para
// volver a gastarlo. Si otra semana antes de su caducidad rinde más, se elige esa.
func TestSecondCreditPicksBestWeek(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{Now: at("2026-12-02 18:40"), Credits: []model.ResetCredit{
		credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10")),
		credit("c2", model.Codex, at("2026-11-26 05:53"), at("2026-12-26 05:53")),
	}}
	r := Analyze(st, p)
	c2 := r.Credits[1]
	if c2.Status != Salvable || c2.Value < 90 {
		t.Fatalf("second credit = %+v", c2)
	}
	if !c2.RedeemAt.After(r.Credits[0].RedeemAt) || !c2.RedeemAt.Before(c2.UsefulExpiry) {
		t.Fatalf("second redeem %v must follow the first (%v) and precede its useful expiry %v",
			c2.RedeemAt.In(madrid), r.Credits[0].RedeemAt.In(madrid), c2.UsefulExpiry.In(madrid))
	}
	if c2.LatestStart.IsZero() {
		t.Fatal("a salvable credit must have a latest start")
	}
}

// El calendario canjeando tiene menos días muertos y más puntos que sin canjear.
func TestTimelineRedeemBeatsNoRedeem(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	st := State{Now: at("2026-12-02 18:40"), Credits: []model.ResetCredit{
		credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10")),
		credit("c2", model.Codex, at("2026-11-26 05:53"), at("2026-12-26 05:53")),
	}}
	r := Analyze(st, p)
	if !r.Calendar.To.Equal(at("2026-12-14 00:00")) {
		t.Fatalf("calendar ends %v, want Monday 14 00:00", r.Calendar.To.In(madrid))
	}
	if r.Calendar.Points <= r.CalendarNoRedeem.Points {
		t.Fatalf("redeeming %.1f must beat not redeeming %.1f", r.Calendar.Points, r.CalendarNoRedeem.Points)
	}
	if len(r.Calendar.Redeems) == 0 || len(r.CalendarNoRedeem.Redeems) != 0 {
		t.Fatalf("redeems: with %d, without %d", len(r.Calendar.Redeems), len(r.CalendarNoRedeem.Redeems))
	}
	total := 0.0
	for _, s := range r.CalendarNoRedeem.Slots {
		total += s.Points
	}
	if total > 100*float64(1+len(r.CalendarNoRedeem.Resets))+1e-6 {
		t.Fatalf("without redeeming, %.1f points exceed one budget per week", total)
	}
}

// La semana natural se reparte en cualquier modo, incluido el objetivo de hoy.
// Con un reinicio que mantiene el reloj semanal se reparte también ese saldo.
func TestModes(t *testing.T) {
	st := State{
		Now:           at("2026-12-03 09:00"),
		WeeklyStarted: true, WeeklyUsed: 10, WeeklyReset: at("2026-12-09 18:40"),
	}
	p := Defaults(model.Codex, madrid)
	adaptive := Analyze(st, p)
	if adaptive.Mode != Balanced {
		t.Fatalf("no credits: adaptive must balance, got %s", adaptive.Mode)
	}
	p.Mode = Intensive
	intensive := Analyze(st, p)
	if intensive.Mode != Balanced || adaptive.Today.Target != intensive.Today.Target {
		t.Fatalf("natural week must keep the same pacing in both modes: %.1f/%.1f (%s)",
			adaptive.Today.Target, intensive.Today.Target, intensive.Mode)
	}
	if adaptive.Week.Reachable != intensive.Week.Reachable || adaptive.Week.Lost != intensive.Week.Lost {
		t.Fatal("reachable and lost capacity must not depend on the mode")
	}
	// El tope diario nunca planifica menos de una ventana completa.
	if adaptive.Today.Target < p.PointsPerWindow-1e-9 {
		t.Fatalf("balanced target %.1f below one full window", adaptive.Today.Target)
	}

	st.Credits = []model.ResetCredit{credit("c1", model.Codex, at("2026-11-12 21:10"), at("2026-12-12 21:10"))}
	if r := Analyze(st, Defaults(model.Codex, madrid)); r.Mode != Balanced {
		t.Fatalf("a credit without a weekly restart must keep adaptive balanced, got %s (%s)", r.Mode, r.ModeReason)
	}
}

// Perder cuota es peor que trabajar de más: si al ritmo normal de 2 ventanas al día se
// pierden puntos y con 3 se salvan, el motor planifica con 3 y lo dice.
func TestStretchBeatsLosingCapacity(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, loc)
	p := Defaults(model.Codex, loc)
	st := State{
		Now:           now,
		WeeklyStarted: true,
		WeeklyUsed:    10,
		WeeklyReset:   now.Add(48 * time.Hour),
	}
	normal := AnalyzeWeek(st, p)
	stretched := AnalyzeWeek(st, p.Stretch())
	if !(stretched.Reachable > normal.Reachable) {
		t.Fatalf("stretching must reach more: normal %.1f, stretched %.1f", normal.Reachable, stretched.Reachable)
	}

	r := Analyze(st, p)
	if !r.Week.Stretch || r.Week.StretchGain < 0.5 {
		t.Fatalf("the report must flag the extra effort: %+v", r.Week)
	}
	if r.Week.Reachable != stretched.Reachable {
		t.Fatalf("reachable must be the stretched figure: got %.1f, want %.1f", r.Week.Reachable, stretched.Reachable)
	}
	if len(r.Today.Slots) <= p.WindowsPerDay {
		t.Fatalf("today's plan must use the ceiling: %d slots", len(r.Today.Slots))
	}
	if !strings.Contains(r.Advice.Why, "sesiones hoy") {
		t.Fatalf("the advice must say how many sessions are needed: %q", r.Advice.Why)
	}
}

// Sin nada que perder, el plan se queda en el ritmo normal.
func TestNoStretchWhenNothingIsLost(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, loc)
	p := Defaults(model.Codex, loc)
	st := State{Now: now, WeeklyStarted: true, WeeklyUsed: 10, WeeklyReset: now.Add(7 * 24 * time.Hour)}
	r := Analyze(st, p)
	if r.Week.Stretch {
		t.Fatalf("a whole week ahead needs no extra sessions: %+v", r.Week)
	}
	if len(r.Today.Slots) > p.WindowsPerDay {
		t.Fatalf("normal pace must stay at %d windows, got %d", p.WindowsPerDay, len(r.Today.Slots))
	}
}

// Franja horaria y fines de semana: el ritmo normal respeta de 09:00 a 00:00 de lunes a
// viernes; el techo usa el fin de semana solo cuando hay cuota en juego.
func TestDayWindowAndWeekends(t *testing.T) {
	p := Defaults(model.Codex, madrid)
	if p.Bands[time.Monday][0].End != 24*time.Hour || p.WeekendsAvailable() {
		t.Fatalf("defaults: DayEnd %v, Weekends %v", p.Bands[time.Monday][0].End, p.WeekendsAvailable())
	}
	// Viernes a las 20:00: a ritmo normal la siguiente ventana no cae en sábado.
	friday := at("2026-12-04 20:00")
	slots := Project(friday, friday.Add(5*24*time.Hour), Session{}, 100, p)
	for _, s := range slots {
		wd := s.Start.In(madrid).Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			t.Fatalf("normal pace must skip the weekend, got %v", s.Start.In(madrid))
		}
		h := s.Start.In(madrid).Hour()
		if h < 9 {
			t.Fatalf("no window may start before 09:00, got %v", s.Start.In(madrid))
		}
	}
	// Con el techo sí se usa el sábado.
	weekend := false
	for _, s := range Project(friday, friday.Add(5*24*time.Hour), Session{}, 100, p.Stretch()) {
		if wd := s.Start.In(madrid).Weekday(); wd == time.Saturday || wd == time.Sunday {
			weekend = true
		}
	}
	if !weekend {
		t.Fatal("the ceiling must use the weekend when quota is at stake")
	}
}

func TestAdviceWindowAgreement(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		windows int
		want    string
	}{
		{0, "Hoy caben 0 ventanas."},
		{1, "Hoy cabe 1 ventana."},
		{2, "Hoy caben 2 ventanas."},
	} {
		t.Run(test.want, func(t *testing.T) {
			report := Report{Today: Today{Target: 1, Slots: make([]Slot, test.windows)}}
			got := advise(State{Now: now}, report, Params{Location: time.UTC})
			if got.Why != test.want {
				t.Fatalf("advice = %q, want %q", got.Why, test.want)
			}
		})
	}
}
