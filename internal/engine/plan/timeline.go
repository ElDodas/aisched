package plan

import (
	"math"
	"sort"
	"time"
)

// Timeline es la proyección para el calendario: ventanas de trabajo, canjes y reinicios
// naturales hasta un horizonte. Los días sin ventanas dentro del horizonte son días muertos:
// la cuota está agotada y se espera al reinicio.
type Timeline struct {
	From    time.Time   `json:"from"`
	To      time.Time   `json:"to"`
	Slots   []Slot      `json:"slots"`
	Redeems []time.Time `json:"redeems"`
	Resets  []time.Time `json:"resets"`
	// Points: puntos que se consumirían dentro del horizonte.
	Points float64 `json:"points"`
}

// ProjectTimeline proyecta el calendario hasta to, canjeando los reinicios en las fechas que
// eligió AnalyzeCredits. Con credits vacío es el plan "sin canjear".
func ProjectTimeline(st State, credits []Credit, to time.Time, p Params) Timeline {
	tl := Timeline{From: st.Now, To: to}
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
	for guard := 0; guard < 60 && t.Before(to); guard++ {
		if !started {
			first := Project(t, to, sess, math.Max(0, 100-used), p)
			if len(first) == 0 {
				break
			}
			reset, started = first[0].Start.Add(p.WeekDuration), true
		}
		if week := weeks[reset.UTC()]; week != nil {
			for _, s := range week.slots {
				if !s.Start.Before(to) {
					break
				}
				s.Points = math.Min(s.Points, p.PointsPerWindow*float64(to.Sub(s.Start))/float64(p.FillTime))
				tl.Slots = append(tl.Slots, s)
				tl.Points += s.Points
			}
			for _, r := range week.redeems {
				if !r.IsZero() && !r.After(to) {
					tl.Redeems = append(tl.Redeems, r)
				}
			}
			if !reset.Before(to) {
				break
			}
			tl.Resets = append(tl.Resets, reset)
			t, used, sess, reset = reset, 0, Session{}, reset.Add(p.WeekDuration)
			continue
		}
		end := minTime(reset, to)
		// Si hay un canje previsto dentro de esta semana, la semana "termina" en el canje.
		var redeem *time.Time
		if len(redeems) > 0 && !redeems[0].Before(t) && redeems[0].Before(reset) {
			r := redeems[0]
			redeem, end = &r, minTime(r, to)
		}
		slots := Project(t, end, sess, math.Max(0, 100-used), p)
		tl.Slots = append(tl.Slots, slots...)
		tl.Points += Total(slots)
		if redeem != nil && !redeem.After(to) {
			tl.Redeems = append(tl.Redeems, *redeem)
			redeems = redeems[1:]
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
		t, used, sess = reset, 0, Session{}
		reset = reset.Add(p.WeekDuration)
	}
	return tl
}
