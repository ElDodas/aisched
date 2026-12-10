package plan

import (
	"math"
	"sort"
	"time"
)

// Timeline es la proyección para el calendario: ventanas de trabajo, canjes y reinicios
// naturales hasta un horizonte. DeadDates recoge los días locales con el saldo
// agotado durante toda su parte proyectada.
type Timeline struct {
	From      time.Time   `json:"from"`
	To        time.Time   `json:"to"`
	Slots     []Slot      `json:"slots"`
	Redeems   []time.Time `json:"redeems"`
	Resets    []time.Time `json:"resets"`
	DeadDates []string    `json:"dead_dates"`
	// Points: puntos que se consumirían dentro del horizonte.
	Points float64 `json:"points"`
}

// ProjectTimeline proyecta el calendario hasta to, canjeando los reinicios en las fechas que
// eligió AnalyzeCredits. Con credits vacío es el plan "sin canjear".
func ProjectTimeline(st State, credits []Credit, to time.Time, p Params) Timeline {
	return projectTimeline(st, credits, to, p, p)
}

func projectTimeline(st State, credits []Credit, to time.Time, p, creditPace Params) Timeline {
	tl := Timeline{From: st.Now, To: to, DeadDates: []string{}}
	var redeems []time.Time
	weeks := map[time.Time]*creditWeek{}
	for _, c := range credits {
		if c.week != nil {
			weeks[c.week.reset.UTC()] = c.week
			continue
		}
		if c.Status != Unsalvable && !c.RedeemAt.IsZero() {
			redeems = append(redeems, c.RedeemAt)
		}
	}
	sort.Slice(redeems, func(i, j int) bool { return redeems[i].Before(redeems[j]) })

	t, used, reset, started, sess := st.Now, st.WeeklyUsed, st.WeeklyReset, st.WeeklyStarted, st.Session
	redeemed := false
	for guard := 0; guard < 60 && t.Before(to); guard++ {
		if !started {
			firstPace := p
			if len(redeems) > 0 || len(weeks) > 0 {
				firstPace = creditPace
			}
			first := Project(t, t.Add(p.WeekDuration), sess, math.Max(0, 100-used), firstPace)
			if len(first) == 0 {
				break
			}
			reset, started = first[0].Start.Add(p.WeekDuration), true
		}
		if week := weeks[reset.UTC()]; week != nil {
			tl.addSlots(week.slots, p)
			for _, r := range week.redeems {
				if !r.IsZero() && !r.After(to) {
					tl.Redeems = append(tl.Redeems, r)
				}
			}
			if !reset.Before(to) {
				break
			}
			tl.Resets = append(tl.Resets, reset)
			t, used, sess, reset = reset, 0, week.carry(p), reset.Add(p.WeekDuration)
			continue
		}
		end := reset
		// Si hay un canje previsto dentro de esta semana, la semana "termina" en el canje.
		var redeem *time.Time
		if len(redeems) > 0 && !redeems[0].Before(t) && redeems[0].Before(reset) {
			r := redeems[0]
			redeem, end = &r, r
		}
		var slots []Slot
		if redeem != nil || redeemed {
			slots = Project(t, end, sess, math.Max(0, 100-used), creditPace)
		} else {
			week := State{Now: t, Session: sess, WeeklyUsed: used, WeeklyStarted: st.WeeklyStarted || !t.Equal(st.Now)}
			slots = paceNaturalWeek(week, reset, tl.Slots, p)
		}
		tl.addSlots(slots, p)
		if redeem != nil && !redeem.After(to) {
			tl.Redeems = append(tl.Redeems, *redeem)
			redeems = redeems[1:]
			redeemed = true
			t, used, sess = *redeem, 0, Session{OpenedToday: true}
			if p.RedeemRestartsWeek {
				reset = redeem.Add(p.WeekDuration)
			}
			continue
		}
		if !reset.Before(to) {
			break
		}
		tl.Resets = append(tl.Resets, reset)
		t, used, sess = reset, 0, carrySession(sess, slots, reset, p)
		reset = reset.Add(p.WeekDuration)
		redeemed = false
	}
	for d := range timelineDays(tl, st.WeeklyUsed, p) {
		if d.dead {
			tl.DeadDates = append(tl.DeadDates, d.from.Format("2006-01-02"))
		}
	}
	return tl
}

// addSlots recorta la vista sin cambiar el reparto hasta el reinicio.
func (tl *Timeline) addSlots(slots []Slot, p Params) {
	for _, s := range slots {
		if !s.Start.Before(tl.To) {
			break
		}
		// Current marca la ventana en curso ahora. La continuación de una ventana tras
		// un reinicio natural futuro sale como un tramo planificado más.
		if s.Current && !s.Start.Equal(tl.From) {
			s.Current = false
		}
		s.Points = math.Min(s.Points, p.PointsPerWindow*float64(tl.To.Sub(s.Start))/float64(p.FillTime))
		tl.Slots = append(tl.Slots, s)
		tl.Points += s.Points
	}
}

// paceNaturalWeek reparte una semana sin canjes como la pinta el calendario. prior son los
// tramos ya proyectados: si el reinicio cae a media jornada, siguen contando las aperturas
// de la semana anterior de ese día.
func paceNaturalWeek(week State, reset time.Time, prior []Slot, p Params) []Slot {
	slots, _, _ := paceWeek(week, reset, p, openedOn(prior, week.Now, week.Session, p))
	return slots
}

// openedOn cuenta las ventanas de 5 h de slots abiertas el día local de t. No cuenta la
// que sigue abierta en sess: project ya la apunta en su día de apertura.
func openedOn(slots []Slot, t time.Time, sess Session, p Params) int {
	day := t.In(p.Location).Format("2006-01-02")
	var carried, last time.Time
	if sess.Started {
		carried = sess.ResetsAt.Add(-p.WindowDuration)
	}
	count := 0
	for i := len(slots) - 1; i >= 0; i-- {
		opened := slots[i].openedAt()
		if opened.In(p.Location).Format("2006-01-02") != day {
			break
		}
		// Los tramos de una misma ventana, antes y después del reinicio, son una apertura.
		if !opened.Equal(last) && !opened.Equal(carried) {
			count++
		}
		last = opened
	}
	return count
}

// carrySession devuelve la ventana de 5 h que sigue abierta en el reinicio natural cut.
// start es la sesión con la que empezó el tramo de semana y slots sus tramos, sin canjes
// por medio. Lo gastado en ella cuenta para su tope: entre los dos lados del reinicio no
// pasa de PointsPerWindow. Con WeeklyResetRestartsSession, el reinicio la cierra.
func carrySession(start Session, slots []Slot, cut time.Time, p Params) Session {
	if p.WeeklyResetRestartsSession {
		return Session{}
	}
	var sess Session
	if start.Started {
		sess = start
	}
	for _, s := range slots {
		if !s.Start.Before(cut) {
			break
		}
		opened := s.openedAt()
		if !sess.Started || !opened.Equal(sess.ResetsAt.Add(-p.WindowDuration)) {
			sess = Session{Started: true, ResetsAt: opened.Add(p.WindowDuration)}
		}
		sess.UsedPercent += s.Points / p.PointsPerWindow * 100
	}
	if !sess.Started || !sess.ResetsAt.After(cut) {
		return Session{}
	}
	sess.UsedPercent, sess.OpenedToday, sess.carried = math.Min(100, sess.UsedPercent), false, true
	return sess
}
