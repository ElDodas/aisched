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
	Availability   `json:"-"`
	useRiskWeekend bool
	// WeekDuration: duración de la ventana semanal.
	WeekDuration time.Duration
	// RedeemRestartsWeek: si canjear un reinicio arranca una semana nueva. Sin verificar;
	// el valor conservador es false. Ver RESEARCH.md §8.4.
	RedeemRestartsWeek         bool
	RedeemRestartsWeekVerified time.Time `json:"-"`
	// WeeklyResetRestartsSession: si el reinicio semanal natural reinicia también la ventana
	// de 5 h en curso. Con false, la ventana abierta antes del reinicio sigue hasta su hora,
	// lo que se gasta en ella después cuenta en la semana nueva y la ventana siguiente no se
	// abre hasta que esa termina. Es false para los dos proveedores: en Claude está
	// confirmado y en Codex es el supuesto conservador, sin casos observados. Ver
	// RESEARCH.md §2.7 y C-25.
	WeeklyResetRestartsSession bool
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
	availability := Availability{WindowsPerDay: 2, MaxWindowsPerDay: 3, WeekendMode: WeekendAtRisk, FillTime: 5 * time.Hour}
	for i := range availability.Bands {
		availability.Bands[i] = []Band{{Start: 9 * time.Hour, End: 24 * time.Hour}}
	}
	return Params{
		PointsPerWindow: pp,
		WindowDuration:  5 * time.Hour,
		Availability:    availability,
		WeekDuration:    7 * 24 * time.Hour,
		// Claude: confirmado el 2026-12-03. Codex: sin casos, supuesto conservador.
		WeeklyResetRestartsSession: false,
		Location:                   loc,
		Mode:                       Adaptive,
	}
}

// Stretch devuelve los mismos parámetros al ritmo máximo que el usuario acepta: se usa
// para calcular qué se puede rescatar todavía, no para proponerlo como rutina.
func (p Params) Stretch() Params {
	if p.MaxWindowsPerDay > p.WindowsPerDay {
		p.WindowsPerDay = p.MaxWindowsPerDay
	}
	p.DailyCap = 0
	p.useRiskWeekend = true
	return p
}

// Stretches indica si el techo deja margen sobre el ritmo normal.
func (p Params) Stretches() bool {
	return p.MaxWindowsPerDay > p.WindowsPerDay || p.DailyCap > 0 || p.WeekendMode == WeekendAtRisk && !p.useRiskWeekend
}

// clockOn devuelve la hora de reloj d del día local de t, construida con time.Date para
// que un día de 23 o 25 horas no desplace la hora.
func (p Params) clockOn(t time.Time, d time.Duration) time.Time {
	l := t.In(p.Location)
	return time.Date(l.Year(), l.Month(), l.Day(), int(d/time.Hour), int(d%time.Hour/time.Minute), 0, 0, p.Location)
}

// Slot es un tramo de trabajo proyectado dentro de una ventana de 5 h. Un tramo cortado
// por un canje o por un reinicio natural acaba en el corte, no al cerrar la ventana.
type Slot struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Points  float64   `json:"points"`
	Current bool      `json:"current"`
	// opened: apertura de la ventana de 5 h a la que pertenece el tramo, si no es Start.
	// Lo tienen la sesión vigente y su continuación tras un reinicio natural.
	opened time.Time
}

// openedAt devuelve cuándo se abrió la ventana de 5 h del tramo.
func (s Slot) openedAt() time.Time {
	if s.opened.IsZero() {
		return s.Start
	}
	return s.opened
}

// Session describe la ventana corta vigente. Zero value = sin iniciar o desconocida.
type Session struct {
	Started     bool
	UsedPercent float64
	ResetsAt    time.Time
	// OpenedToday: la ventana vigente cuenta como una de las del día.
	OpenedToday bool
	// carried: es la continuación, tras un reinicio natural proyectado, de una ventana
	// abierta en la semana anterior. Se gasta dentro de las franjas, como las planificadas.
	carried bool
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
		from, end := now, minTime(s.ResetsAt, deadline)
		if s.carried {
			if start, bandEnd, ok := p.bandFrom(now); ok {
				from, end = start, minTime(end, bandEnd)
			} else {
				end = from
			}
		}
		if rem > 0 && end.After(from) {
			need := time.Duration(rem * float64(p.FillTime))
			frac := 1.0
			if need > 0 {
				frac = math.Min(1, float64(end.Sub(from))/float64(need))
			}
			pts := math.Min(left, rem*p.PointsPerWindow*frac)
			if p.DailyCap > 0 {
				pts = math.Min(pts, p.DailyCap)
			}
			if pts > 0 {
				perDayPts[day(from)] += pts
				slots = append(slots, Slot{Start: from, End: minTime(s.ResetsAt, deadline), Points: pts, Current: true,
					opened: s.ResetsAt.Add(-p.WindowDuration)})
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
		limit := p.WindowsPerDay
		if limits != nil {
			limit = limits[day(t)]
		}
		if perDay[day(t)] >= limit || (p.DailyCap > 0 && perDayPts[day(t)] >= p.DailyCap-1e-9) {
			t = p.nextDay(t)
			continue
		}
		start, bandEnd, ok := p.openingBand(t)
		if !ok {
			t = p.nextDay(t)
			continue
		}
		if !start.Before(deadline) {
			break
		}
		t = start
		frac := math.Min(1, float64(deadline.Sub(t))/float64(p.FillTime))
		pts := math.Min(left, p.PointsPerWindow*frac)
		if p.DailyCap > 0 {
			pts = math.Min(pts, p.DailyCap-perDayPts[day(t)])
		}
		if t.Add(p.fillDuration(pts)).After(bandEnd) {
			t = bandEnd
			continue
		}
		slots = append(slots, Slot{Start: t, End: minTime(t.Add(p.WindowDuration), deadline), Points: pts})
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
			return s.Start.Add(p.fillDuration(target - acc)), true
		}
		acc += s.Points
	}
	return time.Time{}, false
}

func (p Params) fillDuration(points float64) time.Duration {
	return time.Duration(points / p.PointsPerWindow * float64(p.FillTime))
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
