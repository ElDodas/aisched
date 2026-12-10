package plan

import (
	"math"
	"slices"
	"time"
)

// paceWeek reparte el saldo hasta el reinicio. Primero amplía los laborables y
// después reserva en el fin de semana las ventanas que aún hagan falta.
func paceWeek(st State, reset time.Time, p Params, openedToday int) (slots []Slot, normal float64, pace Params) {
	budget := math.Max(0, 100-st.WeeklyUsed)
	pace = p
	pace.useRiskWeekend, pace.DailyCap = false, 0
	available := func() []Slot {
		opened := map[string]int{st.Now.In(p.Location).Format("2006-01-02"): openedToday}
		return project(st.Now, reset, st.Session, math.Inf(1), pace, opened, nil)
	}
	capacity := available()
	normal = math.Min(budget, Total(capacity))
	if normal < budget-1e-9 {
		pace.WindowsPerDay = p.Stretch().WindowsPerDay
		capacity = available()
	}
	if Total(capacity) < budget-1e-9 && p.WeekendMode == WeekendAtRisk {
		pace.useRiskWeekend = true
		var weekdays, weekend []Slot
		for _, s := range available() {
			day := s.Start.In(p.Location).Weekday()
			if !s.Current && (day == time.Saturday || day == time.Sunday) {
				weekend = append(weekend, s)
			} else {
				weekdays = append(weekdays, s)
			}
		}
		slots = append(weekdays, spreadWeek(weekend, budget-Total(weekdays), pace, false)...)
		slices.SortFunc(slots, func(a, b Slot) int { return a.Start.Compare(b.Start) })
		return slots, normal, pace
	}
	return spreadWeek(capacity, budget, pace, !st.WeeklyStarted), normal, pace
}

// spreadWeek usa las aperturas que caben de verdad, incluidas las parciales justo
// antes del reinicio. Conserva la sesión vigente y, si procede, el primer uso que
// arranca el reloj semanal.
func spreadWeek(capacity []Slot, budget float64, p Params, keepFirst bool) []Slot {
	if budget <= 1e-9 || len(capacity) == 0 {
		return nil
	}
	var slots []Slot
	if capacity[0].Current {
		keepFirst = false
		first := capacity[0]
		first.Points = math.Min(first.Points, budget)
		slots = append(slots, first)
		budget -= first.Points
		capacity = capacity[1:]
	}
	dayOf := func(s Slot) string { return s.Start.In(p.Location).Format("2006-01-02") }
	var days []string
	openings := make(map[string]int)
	for _, s := range capacity {
		day := dayOf(s)
		if openings[day] == 0 {
			days = append(days, day)
		}
		openings[day]++
	}
	needed := math.Ceil(math.Max(0, budget-1e-9) / p.PointsPerWindow)
	count := int(min(float64(len(capacity)), needed))
	for ; count <= len(capacity); count++ {
		limits := spreadWindows(days, openings, count)
		if keepFirst && count > 0 && limits[days[0]] == 0 {
			for _, day := range days[1:] {
				if limits[day] > 0 {
					limits[day]--
					limits[days[0]]++
					break
				}
			}
		}
		plan, left := slots[:len(slots):len(slots)], budget
		for _, s := range capacity {
			if left <= 1e-9 {
				break
			}
			day := dayOf(s)
			if limits[day] > 0 {
				limits[day]--
				s.Points = math.Min(left, s.Points)
				plan = append(plan, s)
				left -= s.Points
			}
		}
		if left <= 1e-9 || count == len(capacity) {
			return plan
		}
	}
	return slots
}
