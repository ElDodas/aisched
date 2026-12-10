package plan

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

// State es lo que el motor necesita saber de una cuenta en un instante.
type State struct {
	Now           time.Time
	Session       Session
	WeeklyStarted bool
	WeeklyUsed    float64
	WeeklyReset   time.Time
	Credits       []model.ResetCredit
	// DoneToday: puntos semanales consumidos desde DoneSince, la primera lectura de hoy.
	// Puede quedarse corto si hoy se gastó antes de la primera lectura guardada.
	DoneToday *float64
	DoneSince time.Time
}

// Week es el estado de la semana en curso: cuánto queda, cuánto da tiempo a gastar
// antes del reinicio natural y cuánto se pierde sin remedio.
type Week struct {
	Started   bool      `json:"started"`
	Used      float64   `json:"used"`
	Remaining float64   `json:"remaining"`
	Reachable float64   `json:"reachable"`
	Lost      float64   `json:"lost"`
	ResetsAt  time.Time `json:"resets_at,omitempty"`
	Slots     []Slot    `json:"slots"`
	// Stretch: rescatar lo que queda exige pasar del ritmo normal de ventanas al día.
	Stretch bool `json:"stretch"`
	// StretchGain: puntos que se salvan solo gracias a ese esfuerzo extra.
	StretchGain float64 `json:"stretch_gain,omitempty"`
}

// AnalyzeWeek separa capacidad rescatable de capacidad ya perdida.
func AnalyzeWeek(st State, p Params) Week {
	w := Week{Started: st.WeeklyStarted, Used: st.WeeklyUsed, Remaining: math.Max(0, 100-st.WeeklyUsed)}
	if !st.WeeklyStarted {
		// Sin iniciar: el reloj no corre y nada se pierde.
		w.Reachable = w.Remaining
		return w
	}
	w.ResetsAt = st.WeeklyReset
	w.Slots = Project(st.Now, st.WeeklyReset, st.Session, w.Remaining, p)
	w.Reachable = math.Min(w.Remaining, Total(w.Slots))
	w.Lost = math.Max(0, w.Remaining-w.Reachable)
	return w
}

// Credit es el plan de un reinicio extraordinario.
type Credit struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	DeclaredExpiry time.Time `json:"declared_expiry"`
	// UsefulExpiry: lo que llegue antes, la caducidad declarada o el reinicio natural de la
	// semana en la que se canjea. Pasado el reinicio natural la cuota se rellena sola.
	UsefulExpiry time.Time `json:"useful_expiry"`
	RedeemAt     time.Time `json:"redeem_at,omitzero"`
	// LatestStart: último momento para empezar a gastar y llegar al 100 % antes de
	// UsefulExpiry. Cero si ya pasó.
	LatestStart time.Time `json:"latest_start,omitzero"`
	Value       float64   `json:"value"`
	// ValueAtCeiling conserva el valor del plan recomendado cuando exige apretar.
	ValueAtCeiling float64 `json:"value_at_ceiling"`
	Status         string  `json:"status"`
	ApplicableNow  *bool   `json:"applicable_now"`
	Assumption     string  `json:"assumption"`
	// Early: el canje se planifica antes de llegar al 100 %, porque la caducidad llega
	// antes. RedeemAt queda entonces partialRedeemMargin antes de la caducidad declarada.
	// Se exporta para la web (C-26): Value < 100 no lo distingue, porque un canje que llega
	// al 100 % también puede salvar menos de 100, y RedeemAt no dice si es la hora de llegar
	// al 100 % o la de cortar antes de la caducidad. No forma parte de api/v1.
	Early   bool `json:"early,omitempty"`
	week    *creditWeek
	partial bool
}

// partialRedeemMargin separa el canje parcial de la caducidad declarada. Canjear a las
// 23:00 en punto un reinicio que caduca a las 23:00 no es una recomendación que se pueda
// seguir (C-23): el plan deja de gastar y canjea este tiempo antes. Solo se aplica al canje
// parcial; un canje que llega al 100 % antes de la caducidad no se mueve.
const partialRedeemMargin = 15 * time.Minute

const (
	Salvable   = "salvable"
	AtRisk     = "en_riesgo"
	Unsalvable = "no_salvable"
)

// AnalyzeCredits planifica los reinicios disponibles en orden de caducidad, encadenados:
// gastar la semana, canjear, y el siguiente reinicio parte del estado tras el canje.
func AnalyzeCredits(st State, p Params) []Credit {
	credits := selectCredits(st, p)
	paceCredits(st, credits, p)
	return credits
}

func selectCredits(st State, p Params) []Credit {
	return selectCreditsAtPace(st, p, p)
}

func selectCreditsAtPace(st State, normal, p Params) []Credit {
	type unit struct{ c model.ResetCredit }
	var units []unit
	for _, c := range st.Credits {
		for i := 0; i < c.Available(st.Now); i++ {
			units = append(units, unit{c})
		}
	}
	sort.SliceStable(units, func(i, j int) bool { return units[i].c.ExpiresAt.Before(units[j].c.ExpiresAt) })

	assumption := p.RedeemAssumption()
	t, used, reset, started, sess := st.Now, st.WeeklyUsed, st.WeeklyReset, st.WeeklyStarted, st.Session
	var out []Credit
	for _, u := range units {
		exp := u.c.ExpiresAt
		res := Credit{ID: u.c.ID, Title: u.c.Title, DeclaredExpiry: exp, ApplicableNow: u.c.ApplicableNow, Assumption: assumption}
		if !exp.After(t) {
			res.Status, res.UsefulExpiry = Unsalvable, exp
			out = append(out, res)
			continue
		}
		// Se evalúa cada semana en la que se podría canjear antes de la caducidad y se elige
		// la que más rinde: canjear en cuanto se llega al 100 % no siempre es lo mejor si
		// casi no queda tiempo para volver a gastar.
		type option struct {
			redeem, useful, latest time.Time
			value                  float64
			early                  bool
			after                  func()
		}
		var best *option
		var bestStreak int
		for week := 0; week < 12; week++ {
			if !started {
				first := Project(t, exp, sess, 100-used, p)
				if len(first) == 0 {
					break
				}
				reset, started = first[0].Start.Add(p.WeekDuration), true
			}
			deadline := minTime(reset, exp)
			need := math.Max(0, 100-used)
			slots := Project(t, deadline, sess, need, p)
			a, ok := ReachAt(slots, need, p)
			if need <= 1e-9 && t.Before(deadline) {
				// La semana ya está agotada: se puede canjear en este instante.
				a, ok = t, true
			}
			var o option
			if ok {
				o = option{redeem: a, useful: deadline, value: redeemValue(a, reset, 100, p),
					latest: latestStart(t, deadline, reset, used, p)}
				r := reset
				o.after = func() {
					t, used, sess = a, 0, Session{OpenedToday: true}
					reset = r
					if p.RedeemRestartsWeek {
						reset = a.Add(p.WeekDuration)
					}
				}
			} else if !reset.Before(exp) {
				// La caducidad llega antes de agotar la semana: canje parcial en el último
				// momento, con margen. El gasto previsto termina en el canje.
				r, cut := reset, maxTime(t, exp.Add(-partialRedeemMargin))
				spent := used + Total(Project(t, cut, sess, need, p))
				o = option{redeem: cut, useful: exp, value: redeemValue(cut, reset, spent, p), early: true}
				o.after = func() { t, used, sess, reset = cut, 0, Session{}, r }
			}
			if o.after != nil {
				switch {
				case o.value >= 90:
					// Se elige la semana que deja menos días muertos en total en el mes, no la
					// racha más larga: las semanas sin reinicios igualaban la racha de todas
					// las opciones y el desempate por fecha metía los dos reinicios de Codex
					// en la misma semana. A igualdad, la primera opción.
					candidates := append(append([]Credit{}, out...), Credit{RedeemAt: o.redeem})
					horizon := st.Now.In(normal.Location).AddDate(0, 0, 28)
					m := summarizeMonth(projectTimeline(st, candidates, horizon, normal, p), st.WeeklyUsed, normal)
					dead := m.Totals.DeadDays*100 + m.MaxDeadDays
					// Dos reinicios en la misma semana obligan a gastar 300 puntos en días y
					// dejan las semanas siguientes sin ninguno: si hay otra semana válida, se
					// reparte (un reinicio por semana).
					if n := len(out); n > 0 && out[n-1].UsefulExpiry.Equal(o.useful) {
						dead += 1_000_000
					}
					if !p.RedeemRestartsWeek {
						// Dar prioridad a las semanas en que se puede gastar el
						// saldo del canje antes de la caducidad útil.
						week := State{Now: t, Session: sess, WeeklyUsed: used, WeeklyReset: reset}
						c := Credit{UsefulExpiry: o.useful}
						if projectCreditWeek(week, []Credit{c}, o.useful, p, nil).values[0] < 100-1e-9 {
							dead += 2_000_000
						}
					}
					if best == nil || best.value < 90 || dead < bestStreak {
						best, bestStreak = &o, dead
					}
				case best == nil || (best.value < 90 && o.value > best.value+0.5):
					best = &o
				}
			}
			if !reset.Before(exp) {
				break
			}
			// Siguiente semana: la cuota se rellena sola en el reinicio natural.
			t, used, sess = maxTime(t, reset), 0, Session{}
			reset = reset.Add(p.WeekDuration)
		}
		if best == nil {
			res.Status, res.UsefulExpiry = Unsalvable, exp
		} else {
			res.RedeemAt, res.UsefulExpiry, res.LatestStart, res.Value = best.redeem, best.useful, best.latest, best.value
			res.Early = best.early
			res.ValueAtCeiling = res.Value
			res.Status = statusFor(best.value)
			best.after()
		}
		out = append(out, res)
	}
	return out
}

// creditsPace: los reinicios se analizan siempre al ritmo máximo. Un reinicio en juego es
// justo el caso en el que el usuario acepta una tercera ventana o un fin de semana
// (2026-12-03); analizarlos al ritmo cómodo daría por perdidos reinicios que sí se salvan.
func creditsPace(p Params) Params { return p.Stretch() }

// rescueCredits analiza los reinicios al ritmo máximo y deja constancia de ese supuesto
// cuando salvarlos exige pasar del ritmo normal.
func rescueCredits(st State, p Params) []Credit {
	sp := creditsPace(p)
	out := selectCreditsAtPace(st, p, sp)
	if !p.Stretches() {
		return out
	}
	normal := selectCredits(st, p)
	for i := range out {
		if i < len(normal) && normal[i].Status == Salvable && !normal[i].UsefulExpiry.After(out[i].UsefulExpiry) {
			continue
		}
		extra := fmt.Sprintf("exige hasta %d ventanas al día", sp.WindowsPerDay)
		if !p.WeekendsAvailable() && sp.WeekendsAvailable() {
			extra += " y usar el fin de semana"
		}
		out[i].Assumption = extra + "; " + out[i].Assumption
	}
	return out
}

// redeemValue: puntos que aporta canjear en a con spent puntos consumidos.
// Con reinicio de semana, se recupera todo lo gastado. En el supuesto conservador, solo
// lo que dé tiempo a volver a gastar antes del reinicio natural.
func redeemValue(a, reset time.Time, spent float64, p Params) float64 {
	spent = math.Min(100, math.Max(0, spent))
	if p.RedeemRestartsWeek {
		return spent
	}
	again := Total(Project(a, reset, Session{OpenedToday: true}, 100, p))
	return math.Min(spent, again)
}

// latestStart busca el último instante desde el que, empezando de cero en ventanas,
// todavía se llega al 100 % antes de deadline (y, en el supuesto conservador, queda
// tiempo para volver a gastarlo). Búsqueda binaria con resolución de un minuto.
func latestStart(from, deadline, reset time.Time, used float64, p Params) time.Time {
	need := math.Max(0, 100-used)
	if need <= 1e-9 {
		return time.Time{}
	}
	ok := func(x time.Time) bool {
		slots := Project(x, deadline, Session{}, need, p)
		a, reached := ReachAt(slots, need, p)
		if !reached {
			return false
		}
		return redeemValue(a, reset, 100, p) >= 90
	}
	if !ok(from) {
		return time.Time{}
	}
	lo, hi := from, deadline
	for hi.Sub(lo) > time.Minute {
		mid := lo.Add(hi.Sub(lo) / 2)
		if ok(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	// La búsqueda admite esperar hasta la próxima apertura. Devuelve esa
	// apertura si el límite de la búsqueda cae en un hueco.
	return Project(lo, deadline, Session{}, need, p)[0].Start
}

func statusFor(value float64) string {
	switch {
	case value >= 90:
		return Salvable
	case value > 0.5:
		return AtRisk
	default:
		return Unsalvable
	}
}

// Advice es la instrucción única que la interfaz muestra en grande.
type Advice struct {
	Severity string `json:"severity"` // urgente | accion | espera | ok | info
	Text     string `json:"text"`
	// Why es el motivo en una sola cadena, como lo muestran la salida de texto y la app de
	// barra de menús. Su texto no cambia con Reasons: se construye aparte (C-22).
	Why string `json:"why"`
	// Reasons: una frase completa por elemento, con mayúscula inicial y punto final, para
	// que la interfaz pueda pintarlas en líneas distintas. No tienen por qué unirse en Why.
	Reasons []string `json:"reasons"`
}

// newAdvice compone un consejo cuyo Why es la unión de sus frases. Las ramas en las que
// Why no coincide con esa unión construyen el Advice directamente.
func newAdvice(severity, text string, reasons ...string) Advice {
	return Advice{Severity: severity, Text: text, Why: strings.Join(reasons, " "), Reasons: reasons}
}

// addReason añade una frase al final de Reasons y la misma frase al final de Why.
func (a *Advice) addReason(reason string) {
	a.Reasons = append(a.Reasons, reason)
	a.Why += " " + reason
}

// Today: objetivo del día y lo que ya se lleva hecho.
type Today struct {
	Target    float64   `json:"target"`
	Done      *float64  `json:"done"`
	DoneSince time.Time `json:"done_since,omitempty"`
	Slots     []Slot    `json:"slots"`
}

// Report es la salida completa del motor para una cuenta.
type Report struct {
	Week    Week     `json:"week"`
	Credits []Credit `json:"credits"`
	// Calendar y CalendarNoRedeem: el mismo horizonte canjeando y sin canjear, para que se
	// vea lo que aporta cada reinicio en días muertos evitados.
	Calendar         Timeline `json:"calendar"`
	CalendarNoRedeem Timeline `json:"calendar_no_redeem"`
	// CalendarMonth y CalendarMonthNoRedeem cubren cuatro semanas locales completas.
	CalendarMonth              Timeline  `json:"calendar_month"`
	CalendarMonthNoRedeem      Timeline  `json:"calendar_month_no_redeem"`
	Month                      *Month    `json:"month"`
	RedeemRestartsWeekVerified time.Time `json:"redeem_restarts_week_verified,omitzero"`
	Today                      Today     `json:"today"`
	Advice                     Advice    `json:"advice"`
	Params                     Params    `json:"params"`
	// Mode: ritmo efectivo de la semana actual, y por qué.
	Mode       string `json:"mode"`
	ModeReason string `json:"mode_reason"`
}

// Analyze ejecuta todo el motor para una cuenta con política maximize.
func Analyze(st State, p Params) Report {
	r := Report{Credits: rescueCredits(st, p), Params: p}
	paceCredits(st, r.Credits, p)
	horizon := CalendarEnd(st.Now, p)
	monthHorizon := CalendarEndWeeks(st.Now, p, 4)
	creditPace := creditsPace(p)
	r.Calendar = projectTimeline(st, r.Credits, horizon, p, creditPace)
	r.CalendarNoRedeem = ProjectTimeline(st, nil, horizon, p)
	r.CalendarMonth = projectTimeline(st, r.Credits, monthHorizon, p, creditPace)
	r.CalendarMonthNoRedeem = ProjectTimeline(st, nil, monthHorizon, p)
	month := summarizeMonth(r.CalendarMonth, st.WeeklyUsed, p)
	r.Month = &month
	r.RedeemRestartsWeekVerified = p.RedeemRestartsWeekVerified

	reset := st.WeeklyReset
	if !st.WeeklyStarted {
		reset = st.Now.Add(p.WeekDuration)
		if len(r.CalendarNoRedeem.Resets) > 0 {
			reset = r.CalendarNoRedeem.Resets[0]
		}
	}
	slots, normal, pace := paceWeek(st, reset, p, 0)
	r.Week = Week{Started: st.WeeklyStarted, Used: st.WeeklyUsed,
		Remaining: math.Max(0, 100-st.WeeklyUsed)}
	if st.WeeklyStarted {
		r.Week.ResetsAt = reset
		r.Week.Reachable = Total(slots)
		r.Week.Lost = math.Max(0, r.Week.Remaining-r.Week.Reachable)
		r.Week.StretchGain = math.Max(0, r.Week.Reachable-normal)
		r.Week.Stretch = r.Week.StretchGain >= 0.5
	} else {
		r.Week.Reachable = r.Week.Remaining
	}
	r.Mode, r.ModeReason = Balanced, "se reparte el saldo hasta el reinicio natural"
	r.Week.Slots = slots
	for _, c := range r.Credits {
		if c.week != nil && c.week.from.Equal(st.Now) {
			slots = c.week.slots
			r.Week.Slots = slots
			if redeem := c.week.redeems[0]; !redeem.IsZero() {
				i := sort.Search(len(slots), func(i int) bool { return !slots[i].Start.Before(redeem) })
				r.Week.Slots = slots[:i]
			}
			if c.week.even {
				r.ModeReason = "se reparten la cuota semanal y los reinicios hasta la caducidad útil"
			} else {
				r.Mode, r.ModeReason = Intensive, "la cuota y los reinicios no caben repartidos antes de la caducidad útil"
				pace = creditPace
			}
			break
		}
		if p.RedeemRestartsWeek && c.Status != Unsalvable && !c.RedeemAt.IsZero() && c.RedeemAt.Before(reset) {
			r.Mode, r.ModeReason = Intensive, "hay un reinicio que aprovechar; conviene llegar al 100 % cuanto antes"
			pace = creditPace
			slots = r.Calendar.Slots
			i := sort.Search(len(slots), func(i int) bool { return !slots[i].Start.Before(c.RedeemAt) })
			r.Week.Slots = slots[:i]
			break
		}
	}
	r.Today = today(st, slots, p)
	r.Advice = advise(st, r, p)
	for _, c := range r.Credits {
		if c.partial {
			if math.Abs(c.ValueAtCeiling-c.Value) > 1e-9 {
				r.Advice.addReason(fmt.Sprintf("Apretando salvas ~%.0f de 100 puntos del reinicio «%s»; a tu ritmo normal, ~%.0f.", c.ValueAtCeiling, c.Title, c.Value))
			} else {
				r.Advice.addReason(fmt.Sprintf("A tu ritmo normal salvas ~%.0f de 100 puntos del reinicio «%s».", c.Value, c.Title))
			}
		}
	}
	r.Params = pace
	r.fillEmpty()
	return r
}

// fillEmpty cambia las listas nil por listas vacías: en JSON una lista nil sale como null,
// y la web y el panel recorren esas listas sin comprobarlo.
func (r *Report) fillEmpty() {
	if r.Credits == nil {
		r.Credits = []Credit{}
	}
	if r.Week.Slots == nil {
		r.Week.Slots = []Slot{}
	}
	if r.Today.Slots == nil {
		r.Today.Slots = []Slot{}
	}
	for _, tl := range []*Timeline{&r.Calendar, &r.CalendarNoRedeem, &r.CalendarMonth, &r.CalendarMonthNoRedeem} {
		if tl.Slots == nil {
			tl.Slots = []Slot{}
		}
		if tl.Redeems == nil {
			tl.Redeems = []time.Time{}
		}
		if tl.Resets == nil {
			tl.Resets = []time.Time{}
		}
	}
}

// CalendarEnd devuelve el fin exclusivo del calendario de dos semanas.
func CalendarEnd(now time.Time, p Params) time.Time {
	return CalendarEndWeeks(now, p, 2)
}

// CalendarEndWeeks devuelve la medianoche local del lunes tras n semanas de calendario.
func CalendarEndWeeks(now time.Time, p Params, n int) time.Time {
	l := now.In(p.Location)
	monday := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, p.Location).AddDate(0, 0, -((int(l.Weekday()) + 6) % 7))
	return monday.AddDate(0, 0, 7*n)
}

func today(st State, slots []Slot, p Params) Today {
	y, m, d := st.Now.In(p.Location).Date()
	var todays []Slot
	pts := 0.0
	for _, s := range slots {
		if sy, sm, sd := s.Start.In(p.Location).Date(); sy == y && sm == m && sd == d {
			todays = append(todays, s)
			pts += s.Points
		}
	}
	t := Today{Target: pts, Slots: todays}
	if st.DoneToday != nil {
		done := *st.DoneToday
		t.Done = &done
		t.DoneSince = st.DoneSince
		t.Target += done
	}
	return t
}

func advise(st State, r Report, p Params) Advice {
	clock := func(t time.Time) string { return t.In(p.Location).Format("15:04") }
	date := func(t time.Time) string {
		return weekday(t.In(p.Location)) + " " + t.In(p.Location).Format("2") + " a las " + clock(t)
	}
	var next *Credit
	for i := range r.Credits {
		if r.Credits[i].Status != Unsalvable {
			next = &r.Credits[i]
			break
		}
	}

	// 1. Semana agotada con un reinicio útil: canjear ya.
	if st.WeeklyStarted && st.WeeklyUsed >= 99 && next != nil && st.Now.Before(next.UsefulExpiry) &&
		!next.RedeemAt.After(st.Now.Add(30*time.Minute)) {
		return newAdvice("accion", "Canjea ahora el reinicio",
			fmt.Sprintf("La semana está agotada y el reinicio sirve hasta el %s.", date(next.UsefulExpiry)),
			"Cada hora que esperes es tiempo muerto.")
	}
	// 2. Capacidad perdiéndose en menos de 24 h.
	if r.Week.Started && r.Week.Lost >= 1 && r.Week.ResetsAt.Sub(st.Now) <= 24*time.Hour {
		return newAdvice("urgente", fmt.Sprintf("Exprime hasta las %s: se pierden ~%.0f puntos", clock(r.Week.ResetsAt), r.Week.Lost),
			fmt.Sprintf("La semana va al %s %% y se reinicia a las %s.", comma(st.WeeklyUsed), clock(r.Week.ResetsAt)),
			fmt.Sprintf("Caben ~%.0f puntos más; el resto ya no da tiempo.", r.Week.Reachable))
	}
	// 3. Último momento para arrancar la fase de gasto de un reinicio.
	if next != nil && !next.LatestStart.IsZero() && next.LatestStart.Sub(st.Now) <= 24*time.Hour {
		return newAdvice("urgente", "Empieza a gastar hoy para no perder el reinicio",
			fmt.Sprintf("Para llegar al 100 %% antes del %s tienes que empezar como tarde el %s.", date(next.UsefulExpiry), date(next.LatestStart)))
	}
	// 4. Ventana corta agotada.
	if st.Session.Started && st.Session.UsedPercent >= 99 && st.Session.ResetsAt.After(st.Now) {
		return newAdvice("espera", "Espera a las "+clock(st.Session.ResetsAt), "La ventana de 5 h está agotada; a esa hora se abre la siguiente.")
	}
	// 5. Objetivo de hoy pendiente.
	pending := r.Today.Target
	if r.Today.Done != nil {
		pending -= *r.Today.Done
	}
	if pending >= 0.5 {
		why := "Hoy cabe 1 ventana."
		if count := len(r.Today.Slots); count != 1 {
			why = fmt.Sprintf("Hoy caben %d ventanas.", count)
		}
		reasons := []string{why}
		switch {
		case next != nil && next.Early:
			// Canje parcial: no se llega al 100 %. Why es la unión de las frases; el texto
			// anterior decía que se llegaba al 100 % y era falso (C-23).
			first := "No llegarás al 100 % antes de que caduque."
			if reach, ok := reachAt(st, r.CalendarMonth, *next); ok {
				first = fmt.Sprintf("Llegarás al ~%.0f %%", reach)
				// Nunca se presentan como dos momentos distintos dos instantes iguales.
				if date(next.RedeemAt) != date(next.UsefulExpiry) {
					first += " el " + date(next.RedeemAt)
				}
				first += "."
			}
			reasons = []string{first,
				fmt.Sprintf("Canjea antes del %s, aunque no hayas llegado al 100 %%.", date(next.UsefulExpiry))}
			why = strings.Join(reasons, " ")
		case next != nil && !next.RedeemAt.IsZero():
			// Why conserva la frase de siempre; Reasons la parte en dos frases completas:
			// cuándo se llega al 100 % y hasta cuándo sirve el canje.
			why = fmt.Sprintf("Llegando al 100 %% el %s canjeas el reinicio antes del %s.", date(next.RedeemAt), date(next.UsefulExpiry))
			reasons = []string{
				fmt.Sprintf("Llegas al 100 %% el %s.", date(next.RedeemAt)),
				fmt.Sprintf("El canje sirve hasta el %s.", date(next.UsefulExpiry)),
			}
		}
		if r.Week.Stretch && (len(r.Today.Slots) > p.WindowsPerDay || !p.dayAvailable(st.Now.In(p.Location).Weekday())) {
			stretch := fmt.Sprintf("Hacen falta %d sesiones hoy: a ritmo normal se perderían ~%.0f puntos.",
				len(r.Today.Slots), r.Week.StretchGain)
			why = stretch + " " + why
			reasons = append([]string{stretch}, reasons...)
		}
		return Advice{Severity: "accion", Text: fmt.Sprintf("Abre sesión: objetivo de hoy %.0f puntos", r.Today.Target),
			Why: why, Reasons: reasons}
	}
	if !st.WeeklyStarted {
		return newAdvice("info", "Semana sin empezar", "El reloj semanal no corre hasta el primer uso; no se está perdiendo nada.")
	}
	if len(r.Today.Slots) == 0 && r.Today.Target == 0 && st.WeeklyUsed < 100 {
		return newAdvice("ok", "No hay sesiones previstas hoy", "El plan reparte el saldo entre los días que quedan hasta el reinicio.")
	}
	return newAdvice("ok", "Objetivo de hoy cumplido, para", "Gastar más hoy no adelanta nada: el límite de ventanas del día ya está cubierto.")
}

// reachAt devuelve el porcentaje de la semana gastado en el momento de canjear c, según
// el calendario del plan: lo usado al empezar la fase (ahora, o cero tras un reinicio
// natural o un canje anterior) más lo que el calendario gasta hasta el canje. ok es false
// si el canje cae fuera del horizonte del calendario.
func reachAt(st State, tl Timeline, c Credit) (float64, bool) {
	if c.RedeemAt.IsZero() || c.RedeemAt.After(tl.To) {
		return 0, false
	}
	from, used := st.Now, st.WeeklyUsed
	for _, cut := range append(append([]time.Time{}, tl.Resets...), tl.Redeems...) {
		if cut.After(from) && cut.Before(c.RedeemAt) {
			from, used = cut, 0
		}
	}
	for _, s := range tl.Slots {
		if !s.Start.Before(from) && s.Start.Before(c.RedeemAt) {
			used += s.Points
		}
	}
	return math.Min(100, used), true
}

func comma(v float64) string {
	return strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1)
}

func weekday(t time.Time) string {
	return [...]string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"}[t.Weekday()]
}
