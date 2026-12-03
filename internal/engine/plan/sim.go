// Package plan es el motor de planificación: convierte el estado de cuota de una cuenta
// en capacidad alcanzable, capacidad perdida, análisis de reinicios extraordinarios y una
// instrucción para el usuario. Son funciones puras: sin red, sin disco y sin time.Now().
package plan

import (
	"math"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

// Params reúne los supuestos del motor. Todos son estimaciones calibrables, salvo
// WindowDuration, que es un dato del proveedor.
type Params struct {
	// PointsPerWindow: puntos de presupuesto semanal que consume una ventana de 5 h completa.
	PointsPerWindow float64
	// WindowDuration: duración de reloj de la ventana corta.
	WindowDuration time.Duration
	// FillTime: tiempo de trabajo necesario para agotar una ventana completa. No es la
	// duración de la ventana: es el tiempo efectivo.
	FillTime time.Duration
	// WindowsPerDay: ventanas que el usuario atiende en un día a ritmo normal.
	WindowsPerDay int
	// MaxWindowsPerDay: techo de ventanas en un día cuando está en juego perder cuota.
	// El usuario lo declaró el 2026-12-03: "me da igual hacer tres sesiones al día si
	// puedo; la cosa es no perder". Tres ventanas de 5 h son 15 horas de reloj.
	MaxWindowsPerDay int
	// DayStart: hora local antes de la cual no se planifica abrir una ventana nueva.
	DayStart time.Duration
	// DayEnd: hora local a partir de la cual ya no se abren ventanas nuevas, contada desde
	// la medianoche anterior. 24 h = hasta las 00:00. Declarado por el usuario el
	// 2026-12-03: de 09:00 a 00:00 entre semana.
	DayEnd time.Duration
	// Weekends: planificar también sábado y domingo. El usuario los reserva para cuando hay
	// cuota en juego, así que el ritmo normal los deja fuera y el techo los usa.
	Weekends bool
	// WeekDuration: duración de la ventana semanal.
	WeekDuration time.Duration
	// RedeemRestartsWeek: si canjear un reinicio arranca una semana nueva. Sin verificar;
	// el valor conservador es false. Ver RESEARCH.md §8.4.
	RedeemRestartsWeek         bool
	RedeemRestartsWeekVerified time.Time `json:"-"`
	// Location: zona horaria para contar días.
	Location *time.Location
	// Mode: modo solicitado por el cliente. Analyze indica el ritmo efectivo.
	Mode string
	// DailyCap: tope de puntos por día. Cero = sin tope (intensivo).
	DailyCap float64
}

// RedeemAssumption describe el valor usado y la fecha de la evidencia, si existe.
func (p Params) RedeemAssumption() string {
	if !p.RedeemRestartsWeekVerified.IsZero() {
		effect := "canjear no reinicia la semana"
		if p.RedeemRestartsWeek {
			effect = "canjear reinicia la semana"
		}
		return effect + " (verificado el " + p.RedeemRestartsWeekVerified.In(p.Location).Format("2006-01-02") + ")"
	}
	if p.RedeemRestartsWeek {
		return "canjear arranca una semana nueva (sin verificar)"
	}
	return "conservador: canjear no reinicia el reloj semanal (sin verificar)"
}

const (
	Intensive = "intensivo"
	Balanced  = "equilibrado"
	Adaptive  = "adaptativo"
)

// Defaults devuelve las semillas del proveedor. Origen: valores por omisión de
// quota-burn-for-t3 (16 y 13) y disponibilidad declarada por el usuario (2 ventanas al día).
func Defaults(p model.Provider, loc *time.Location) Params {
	if loc == nil {
		loc = time.Local
	}
	pp := 16.0
	if p == model.Claude {
		pp = 13
	}
	return Params{
		PointsPerWindow:  pp,
		WindowDuration:   5 * time.Hour,
		FillTime:         5 * time.Hour,
		WindowsPerDay:    2,
		MaxWindowsPerDay: 3,
		DayStart:         9 * time.Hour,
		DayEnd:           24 * time.Hour,
		WeekDuration:     7 * 24 * time.Hour,
		Location:         loc,
		Mode:             Adaptive,
	}
}

// Stretch devuelve los mismos parámetros al ritmo máximo que el usuario acepta: se usa
// para calcular qué se puede rescatar todavía, no para proponerlo como rutina.
func (p Params) Stretch() Params {
	if p.MaxWindowsPerDay > p.WindowsPerDay {
		p.WindowsPerDay = p.MaxWindowsPerDay
	}
	p.DailyCap = 0
	p.Weekends = true
	return p
}

// Stretches indica si el techo deja margen sobre el ritmo normal.
func (p Params) Stretches() bool {
	return p.MaxWindowsPerDay > p.WindowsPerDay || p.DailyCap > 0 || !p.Weekends
}

// opens dice si cabe abrir una ventana nueva en ese instante: dentro de la franja horaria
// y, si los fines de semana están fuera, en día laborable.
func (p Params) opens(t time.Time) bool {
	l := t.In(p.Location)
	if !p.dayAvailable(l) {
		return false
	}
	// Hora de reloj, no tiempo desde medianoche: los días de cambio de hora duran 23 o 25 h.
	clock := time.Duration(l.Hour())*time.Hour + time.Duration(l.Minute())*time.Minute +
		time.Duration(l.Second())*time.Second
	if clock < p.DayStart {
		return false
	}
	return p.DayEnd <= 0 || p.DayEnd >= 24*time.Hour || clock < p.DayEnd
}

// dayAvailable: el día admite ventanas (fin de semana solo si Weekends).
func (p Params) dayAvailable(l time.Time) bool {
	return p.Weekends || (l.Weekday() != time.Saturday && l.Weekday() != time.Sunday)
}

// clockOn devuelve la hora de reloj d del día local de t, construida con time.Date para
// que un día de 23 o 25 horas no desplace la hora.
func (p Params) clockOn(t time.Time, d time.Duration) time.Time {
	l := t.In(p.Location)
	return time.Date(l.Year(), l.Month(), l.Day(), int(d/time.Hour), int(d%time.Hour/time.Minute), 0, 0, p.Location)
}

// Slot es una ventana de trabajo proyectada.
type Slot struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Points  float64   `json:"points"`
	Current bool      `json:"current"`
}

// Session describe la ventana corta vigente. Zero value = sin iniciar o desconocida.
type Session struct {
	Started     bool
	UsedPercent float64
	ResetsAt    time.Time
	// OpenedToday: la ventana vigente cuenta como una de las del día.
	OpenedToday bool
}

// Project simula, a partir de now, las ventanas que el usuario puede atender antes de
// deadline y los puntos que consumiría en cada una, sin pasar de budget.
// Las ventanas son secuenciales: una no empieza hasta que la anterior se reinicia.
func Project(now, deadline time.Time, s Session, budget float64, p Params) []Slot {
	return project(now, deadline, s, budget, p, map[string]int{}, nil)
}

// project comparte el recuento de aperturas entre las fases de un mismo plan.
func project(now, deadline time.Time, s Session, budget float64, p Params, perDay, limits map[string]int) []Slot {
	var slots []Slot
	if budget <= 0 || !deadline.After(now) {
		return slots
	}
	loc := p.Location
	perDayPts := map[string]float64{}
	day := func(t time.Time) string { return t.In(loc).Format("2006-01-02") }
	left := budget
	t := now

	if s.Started && s.ResetsAt.After(now) {
		rem := math.Max(0, 100-s.UsedPercent) / 100
		if rem > 0 {
			end := minTime(s.ResetsAt, deadline)
			need := time.Duration(rem * float64(p.FillTime))
			frac := 1.0
			if need > 0 {
				frac = math.Min(1, float64(end.Sub(now))/float64(need))
			}
			pts := math.Min(left, rem*p.PointsPerWindow*frac)
			if p.DailyCap > 0 {
				pts = math.Min(pts, p.DailyCap)
			}
			if pts > 0 {
				perDayPts[day(now)] += pts
				slots = append(slots, Slot{Start: now, End: s.ResetsAt, Points: pts, Current: true})
				left -= pts
			}
		}
		// Cuenta en el día en que se abrió: una ventana de anoche no gasta una de hoy.
		perDay[day(s.ResetsAt.Add(-p.WindowDuration))]++
		t = s.ResetsAt
	} else if s.OpenedToday {
		perDay[day(now)]++
	}

	for i := 0; i < 400 && left > 1e-9 && t.Before(deadline); i++ {
		local := t.In(loc)
		if dayStart := p.clockOn(t, p.DayStart); local.Before(dayStart) {
			t = dayStart
			continue
		}
		// Fuera de la franja del día, o día no disponible: al día siguiente.
		limit := p.WindowsPerDay
		if limits != nil {
			limit = limits[day(t)]
		}
		if !p.opens(t) || perDay[day(t)] >= limit ||
			(p.DailyCap > 0 && perDayPts[day(t)] >= p.DailyCap-1e-9) {
			next := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, loc)
			t = p.clockOn(next, p.DayStart)
			continue
		}
		frac := math.Min(1, float64(deadline.Sub(t))/float64(p.FillTime))
		pts := math.Min(left, p.PointsPerWindow*frac)
		if p.DailyCap > 0 {
			pts = math.Min(pts, p.DailyCap-perDayPts[day(t)])
		}
		slots = append(slots, Slot{Start: t, End: t.Add(p.WindowDuration), Points: pts})
		perDay[day(t)]++
		perDayPts[day(t)] += pts
		left -= pts
		t = t.Add(p.WindowDuration)
	}
	return slots
}

// Total suma los puntos de un conjunto de ventanas.
func Total(slots []Slot) float64 {
	var sum float64
	for _, s := range slots {
		sum += s.Points
	}
	return sum
}

// ReachAt devuelve cuándo se alcanza target puntos con esas ventanas, suponiendo consumo
// lineal dentro de cada una a lo largo de FillTime. ok=false si no se alcanza.
func ReachAt(slots []Slot, target float64, p Params) (time.Time, bool) {
	if target <= 1e-9 {
		if len(slots) > 0 {
			return slots[0].Start, true
		}
		return time.Time{}, false
	}
	acc := 0.0
	for _, s := range slots {
		if acc+s.Points >= target-1e-9 {
			frac := (target - acc) / p.PointsPerWindow
			return s.Start.Add(time.Duration(frac * float64(p.FillTime))), true
		}
		acc += s.Points
	}
	return time.Time{}, false
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
