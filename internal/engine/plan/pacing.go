package plan

import (
	"math"
	"sort"
	"time"
)

type creditWeek struct {
	from    time.Time
	reset   time.Time
	session Session
	even    bool
	slots   []Slot
	redeems []time.Time
	values  []float64
}

// carry devuelve la ventana de 5 h que sigue abierta en el reinicio natural de la semana.
// Un canje cierra la ventana en curso: solo cuentan los tramos posteriores al último.
func (w *creditWeek) carry(p Params) Session {
	start, slots := w.session, w.slots
	for _, r := range w.redeems {
		if r.IsZero() {
			continue
		}
		start = Session{}
		i := sort.Search(len(slots), func(i int) bool { return !slots[i].Start.Before(r) })
		slots = slots[i:]
	}
	return carrySession(start, slots, w.reset, p)
}

func paceCredits(st State, credits []Credit, p Params) {
	if p.RedeemRestartsWeek || len(credits) == 0 {
		return
	}
	ceiling := p.Stretch()
	reset := st.WeeklyReset
	if !st.WeeklyStarted {
		first := Project(st.Now, st.Now.Add(p.WeekDuration), st.Session, 100-st.WeeklyUsed, ceiling)
		if len(first) == 0 {
			return
		}
		reset = first[0].Start.Add(p.WeekDuration)
	}
	// Semanas ya repartidas, por reinicio: el calendario usa estas en lugar de paceWeek.
	schedules := map[time.Time]*creditWeek{}
	for i := 0; i < len(credits); {
		if credits[i].Status == Unsalvable {
			i++
			continue
		}
		week := State{Now: st.Now, Session: st.Session, WeeklyUsed: st.WeeklyUsed, WeeklyReset: reset}
		var prior []Slot
		for !credits[i].RedeemAt.Before(week.WeeklyReset) {
			// La semana siguiente empieza con la ventana que siga abierta en el reinicio,
			// calculada como la proyecta el calendario.
			var carried Session
			if !p.WeeklyResetRestartsSession {
				var slots []Slot
				if done := schedules[week.WeeklyReset.UTC()]; done != nil {
					slots, carried = done.slots, done.carry(p)
				} else {
					natural := week
					natural.WeeklyStarted = st.WeeklyStarted || !week.Now.Equal(st.Now)
					slots = paceNaturalWeek(natural, week.WeeklyReset, prior, p)
					carried = carrySession(week.Session, slots, week.WeeklyReset, p)
				}
				prior = append(prior, slots...)
			}
			week = State{Now: week.WeeklyReset, Session: carried, WeeklyReset: week.WeeklyReset.Add(p.WeekDuration)}
		}
		var indices []int
		var group []Credit
		j := i
		for ; j < len(credits); j++ {
			if credits[j].Status == Unsalvable {
				continue
			}
			if !credits[j].RedeemAt.Before(week.WeeklyReset) {
				break
			}
			indices = append(indices, j)
			group = append(group, credits[j])
		}
		deadline := group[len(group)-1].UsefulExpiry
		schedule, even := evenCreditWeek(week, group, deadline, p)
		var normal creditWeek
		if !even {
			schedule = projectCreditWeek(week, group, deadline, ceiling, nil)
			normal = projectCreditWeek(week, group, deadline, p, nil)
		}
		schedule.even = even
		for k, index := range indices {
			c := &credits[index]
			c.RedeemAt, c.Value = schedule.redeems[k], schedule.values[k]
			c.ValueAtCeiling = c.Value
			c.Status = statusFor(c.Value)
			if !even && c.Value < 100-1e-9 {
				c.partial = true
				if c.Status == Salvable {
					c.Status = AtRisk
				}
				c.Value = normal.values[k]
			}
			if even {
				c.Assumption = p.RedeemAssumption()
			}
			c.week = &schedule
		}
		schedules[schedule.reset.UTC()] = &schedule
		i = j
	}
}

func evenCreditWeek(st State, credits []Credit, deadline time.Time, p Params) (creditWeek, bool) {
	work := math.Max(0, 100-st.WeeklyUsed) + 100*float64(len(credits))
	needed := math.Ceil(work / p.PointsPerWindow)
	// Probar un límite mayor que las aperturas posibles repetiría el mismo reparto.
	stretched := p.Stretch()
	_, maxCapacity := openingDays(st, deadline, stretched)
	ceiling := 0
	for _, count := range maxCapacity {
		ceiling = max(ceiling, count)
	}
	for limit := min(p.WindowsPerDay, ceiling); limit > 0 && limit <= ceiling; limit++ {
		for _, riskWeekend := range []bool{false, true} {
			if riskWeekend && (p.WeekendMode != WeekendAtRisk || p.useRiskWeekend) {
				continue
			}
			pace := p
			pace.WindowsPerDay, pace.DailyCap = limit, 0
			pace.useRiskWeekend = p.useRiskWeekend || riskWeekend
			days, capacity := openingDays(st, deadline, pace)
			openings := 0
			for _, count := range capacity {
				openings += count
			}
			if float64(openings) < needed {
				continue
			}
			// Una ventana parcial al canjear o al cerrar el plazo puede requerir
			// una apertura más que la división de puntos entre días.
			for count := int(needed); count <= openings; count++ {
				limits := spreadWindows(days, capacity, count)
				schedule := projectCreditWeek(st, credits, deadline, pace, limits)
				if Total(schedule.slots) >= work-1e-9 {
					return schedule, true
				}
			}
		}
	}
	return creditWeek{}, false
}

// openingDays calcula un techo de aperturas hasta el plazo. El gasto de una apertura
// puede ser parcial junto al canje. projectCreditWeek comprueba el tiempo real de cada una.
func openingDays(st State, deadline time.Time, p Params) ([]string, map[string]int) {
	var days []string
	capacity := map[string]int{}
	for d := st.Now; d.Before(deadline); d = p.nextDay(d) {
		day := d.In(p.Location).Format("2006-01-02")
		for t := d; capacity[day] < p.WindowsPerDay; {
			start, _, ok := p.openingBand(t)
			if !ok || !start.Before(deadline) {
				break
			}
			capacity[day]++
			t = start.Add(p.WindowDuration)
			if t.In(p.Location).Format("2006-01-02") != day {
				break
			}
		}
		if capacity[day] > 0 {
			days = append(days, day)
		}
	}
	return days, capacity
}

// spreadWindows reparte aperturas enteras en rondas; las sobrantes van al final.
func spreadWindows(days []string, capacity map[string]int, count int) map[string]int {
	limits := make(map[string]int, len(days))
	for round := 1; count > 0; round++ {
		before := count
		for i := len(days) - 1; i >= 0 && count > 0; i-- {
			day := days[i]
			if capacity[day] >= round {
				limits[day]++
				count--
			}
		}
		if count == before {
			break
		}
	}
	return limits
}

func projectCreditWeek(st State, credits []Credit, deadline time.Time, p Params, limits map[string]int) creditWeek {
	w := creditWeek{from: st.Now, reset: st.WeeklyReset, session: st.Session, redeems: make([]time.Time, len(credits)), values: make([]float64, len(credits))}
	t, session, used := st.Now, st.Session, st.WeeklyUsed
	opened := map[string]int{}
	spent := 100.0
	partial := false
	for i, c := range credits {
		need := math.Max(0, 100-used)
		// El canje parcial deja de gastar en RedeemAt, con margen ante la caducidad.
		spendBy := c.UsefulExpiry
		if c.early {
			spendBy = c.RedeemAt
		}
		slots := project(t, spendBy, session, need, p, opened, limits)
		if i > 0 {
			w.values[i-1] = math.Min(spent, Total(slots))
		}
		at, reached := ReachAt(slots, need, p)
		if need <= 1e-9 {
			at, reached = t, true
			// Project no contabiliza la sesión vigente con presupuesto cero.
			if session.Started && session.ResetsAt.After(t) {
				opened[session.ResetsAt.Add(-p.WindowDuration).In(p.Location).Format("2006-01-02")]++
			} else if session.OpenedToday {
				opened[t.In(p.Location).Format("2006-01-02")]++
			}
		}
		spent = math.Min(100, used+Total(slots))
		if !reached || !at.Before(c.UsefulExpiry) {
			if !c.early || !c.DeclaredExpiry.Before(st.WeeklyReset) {
				w.slots = append(w.slots, slots...)
				return w
			}
			// El canje parcial antes de la caducidad conserva la alternativa existente.
			at, partial = c.RedeemAt, i == len(credits)-1
		}
		// El canje cierra la ventana en la que se alcanza el límite, pero su
		// apertura sigue contando para el tope diario.
		if n := len(slots); n > 0 {
			slots[n-1].End = minTime(slots[n-1].End, at)
		}
		w.slots = append(w.slots, slots...)
		w.redeems[i] = at
		t, session, used = at, Session{}, 0
	}
	if partial {
		// El canje parcial rellena la semana hasta el reinicio natural.
		deadline = st.WeeklyReset
	}
	slots := project(t, deadline, session, 100, p, opened, limits)
	w.values[len(credits)-1] = math.Min(spent, Total(slots))
	w.slots = append(w.slots, slots...)
	return w
}
