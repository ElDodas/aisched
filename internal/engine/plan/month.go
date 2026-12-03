package plan

import (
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
	from := st.Now.In(p.Location)
	to := from.AddDate(0, 0, 28)
	tl := ProjectTimeline(st, credits, to, p)
	balance := math.Max(0, 100-st.WeeklyUsed)
	m := Month{Confidence: model.Estimated, Totals: MonthTotals{Available: balance}}
	week := MonthWeek{From: from, MonthTotals: MonthTotals{Available: balance}}
	slots := tl.Slots
	refills := append(tl.Resets, tl.Redeems...)
	sort.Slice(refills, func(i, j int) bool { return refills[i].Before(refills[j]) })
	streak := 0
	for start := from; start.Before(to); {
		end := minTime(p.clockOn(start, 0).AddDate(0, 0, 1), to)
		// El día solo está muerto si no se abre ninguna ventana y el saldo
		// permanece agotado durante toda la parte del día que se proyecta.
		dead := balance <= 1e-9
		for (len(refills) > 0 && refills[0].Before(end)) || (len(slots) > 0 && slots[0].Start.Before(end)) {
			if len(refills) > 0 && (len(slots) == 0 || !slots[0].Start.Before(refills[0])) {
				refills = refills[1:]
				week.Available += 100
				m.Totals.Available += 100
				balance = 100
			} else {
				week.Planned += slots[0].Points
				balance -= slots[0].Points
				slots = slots[1:]
			}
			dead = false
		}
		if dead {
			week.DeadDays++
			streak++
			m.MaxDeadDays = max(m.MaxDeadDays, streak)
		} else {
			streak = 0
		}
		if end.Equal(to) || end.Weekday() == time.Monday {
			week.To = end
			m.Weeks = append(m.Weeks, week)
			m.Totals.Planned += week.Planned
			m.Totals.DeadDays += week.DeadDays
			week = MonthWeek{From: end, MonthTotals: MonthTotals{Available: math.Max(0, balance)}}
		}
		start = end
	}
	return m
}
