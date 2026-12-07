package plan

import (
	"iter"
	"math"
	"sort"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type MonthTotals struct {
	Planned   float64 `json:"planned"`
	Lost      float64 `json:"lost"`
	Carryover float64 `json:"carryover"`
	DeadDays  int     `json:"dead_days"`
}

type MonthWeek struct {
	// From y To delimitan la semana local. To es exclusivo.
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

// ProjectMonth resume cuatro semanas locales de lunes a domingo. La proyección
// de consumo empieza en st.Now, dentro de la primera semana.
func ProjectMonth(st State, credits []Credit, p Params) Month {
	tl := ProjectTimeline(st, credits, CalendarEndWeeks(st.Now, p, 4), p)
	return summarizeMonth(tl, st.WeeklyUsed, p)
}

func summarizeMonth(tl Timeline, used float64, p Params) Month {
	m := Month{Confidence: model.Estimated}
	week := MonthWeek{From: CalendarEndWeeks(tl.From, p, 0)}
	streak := 0
	for d := range timelineDays(tl, used, p) {
		week.Lost += d.lost
		week.Planned += d.planned
		if d.dead {
			week.DeadDays++
			streak++
			m.MaxDeadDays = max(m.MaxDeadDays, streak)
		} else {
			streak = 0
		}
		if d.to.Equal(tl.To) || d.to.Weekday() == time.Monday {
			week.To = d.to
			week.Carryover = max(0, d.balance)
			m.Weeks = append(m.Weeks, week)
			m.Totals.Planned += week.Planned
			m.Totals.Lost += week.Lost
			m.Totals.Carryover = week.Carryover
			m.Totals.DeadDays += week.DeadDays
			week = MonthWeek{From: d.to}
		}
	}
	return m
}

type timelineDay struct {
	from, to               time.Time
	planned, lost, balance float64
	dead                   bool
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
					d.lost += max(0, balance)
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
