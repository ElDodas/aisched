package plan

import (
	"iter"
	"math"
	"sort"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type MonthTotals struct {
	Available float64 `json:"available"`
	Planned   float64 `json:"planned"`
	DeadDays  int     `json:"dead_days"`
}

type MonthWeek struct {
	// From y To delimitan la parte de la semana local incluida en el horizonte.
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	MonthTotals
}

type Month struct {
	Confidence  model.Confidence `json:"confidence"`
	Weeks       []MonthWeek      `json:"weeks"`
	Totals      MonthTotals      `json:"totals"`
	MaxDeadDays int              `json:"max_consecutive_dead_days"`
}

// ProjectMonth agrupa 28 días móviles por semanas locales de lunes a domingo.
// Cada semana incluye su saldo inicial y los presupuestos abiertos por sus reinicios.
// El total cuenta el saldo inicial del horizonte una sola vez.
func ProjectMonth(st State, credits []Credit, p Params) Month {
	return projectMonth(st, credits, p, p)
}

func projectMonth(st State, credits []Credit, p, creditPace Params) Month {
	from := st.Now.In(p.Location)
	to := from.AddDate(0, 0, 28)
	tl := projectTimeline(st, credits, to, p, creditPace)
	balance := math.Max(0, 100-st.WeeklyUsed)
	m := Month{Confidence: model.Estimated, Totals: MonthTotals{Available: balance}}
	week := MonthWeek{From: from, MonthTotals: MonthTotals{Available: balance}}
	streak := 0
	for d := range timelineDays(tl, st.WeeklyUsed, p) {
		week.Available += d.refilled
		m.Totals.Available += d.refilled
		week.Planned += d.planned
		if d.dead {
			week.DeadDays++
			streak++
			m.MaxDeadDays = max(m.MaxDeadDays, streak)
		} else {
			streak = 0
		}
		if d.to.Equal(to) || d.to.Weekday() == time.Monday {
			week.To = d.to
			m.Weeks = append(m.Weeks, week)
			m.Totals.Planned += week.Planned
			m.Totals.DeadDays += week.DeadDays
			week = MonthWeek{From: d.to, MonthTotals: MonthTotals{Available: math.Max(0, d.balance)}}
		}
	}
	return m
}

type timelineDay struct {
	from, to                   time.Time
	planned, refilled, balance float64
	dead                       bool
}

// timelineDays comparte la definición de día agotado entre el resumen y el calendario.
func timelineDays(tl Timeline, used float64, p Params) iter.Seq[timelineDay] {
	return func(yield func(timelineDay) bool) {
		balance := math.Max(0, 100-used)
		slots := tl.Slots
		refills := append(append([]time.Time(nil), tl.Resets...), tl.Redeems...)
		sort.Slice(refills, func(i, j int) bool { return refills[i].Before(refills[j]) })
		for start := tl.From.In(p.Location); start.Before(tl.To); {
			end := minTime(p.clockOn(start, 0).AddDate(0, 0, 1), tl.To)
			d := timelineDay{from: start, to: end, dead: balance <= 1e-9}
			for (len(refills) > 0 && refills[0].Before(end)) || (len(slots) > 0 && slots[0].Start.Before(end)) {
				if len(refills) > 0 && (len(slots) == 0 || !slots[0].Start.Before(refills[0])) {
					refills = refills[1:]
					d.refilled += 100
					balance = 100
				} else {
					d.planned += slots[0].Points
					balance -= slots[0].Points
					slots = slots[1:]
				}
				d.dead = false
			}
			d.balance = balance
			if !yield(d) {
				return
			}
			start = end
		}
	}
}
