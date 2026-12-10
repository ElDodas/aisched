package plan

import (
	"encoding/json"
	"time"
)

type WeekendMode string

const (
	WeekendAlways WeekendMode = "always"
	WeekendAtRisk WeekendMode = "at_risk"
	WeekendNever  WeekendMode = "never"
)

// Band delimita una franja en hora local, desde la medianoche del mismo día.
type Band struct {
	Start, End time.Duration
}

// Availability reúne las franjas ordenadas por día de la semana y el ritmo de aperturas.
type Availability struct {
	Bands            [7][]Band
	WeekendMode      WeekendMode
	WindowsPerDay    int
	MaxWindowsPerDay int
	// FillTime es el tiempo efectivo que requiere agotar una ventana completa.
	FillTime time.Duration
}

// WeekendsAvailable indica si el ritmo efectivo admite aperturas en fin de semana.
func (p Params) WeekendsAvailable() bool {
	return p.WeekendMode == WeekendAlways || p.WeekendMode == WeekendAtRisk && p.useRiskWeekend
}

func (p Params) dayAvailable(day time.Weekday) bool {
	return day != time.Saturday && day != time.Sunday || p.WeekendsAvailable()
}

func (p Params) nextDay(t time.Time) time.Time {
	return p.clockOn(t, 0).AddDate(0, 0, 1)
}

// openingBand devuelve la primera apertura y el cierre de su franja en el mismo día local.
func (p Params) openingBand(t time.Time) (time.Time, time.Time, bool) {
	if p.dayAvailable(t.In(p.Location).Weekday()) {
		return p.bandFrom(t)
	}
	return time.Time{}, time.Time{}, false
}

// bandFrom devuelve la primera franja del día local de t que acaba después de t, sin mirar
// si el ritmo admite ese día. La continuación de una ventana ya abierta no es una apertura.
func (p Params) bandFrom(t time.Time) (time.Time, time.Time, bool) {
	for _, band := range p.Bands[t.In(p.Location).Weekday()] {
		start := maxTime(t, p.clockOn(t, band.Start))
		end := p.clockOn(t, band.End)
		if start.Before(end) {
			return start, end, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// MarshalJSON conserva el contrato histórico del plan. Las aperturas concretas
// del calendario describen la disponibilidad aplicada.
func (p Params) MarshalJSON() ([]byte, error) {
	var start, end time.Duration
	if bands := p.Bands[time.Monday]; len(bands) != 0 {
		start, end = bands[0].Start, bands[len(bands)-1].End
	}
	return json.Marshal(struct {
		PointsPerWindow    float64
		WindowDuration     time.Duration
		FillTime           time.Duration
		WindowsPerDay      int
		MaxWindowsPerDay   int
		DayStart           time.Duration
		DayEnd             time.Duration
		Weekends           bool
		WeekDuration       time.Duration
		RedeemRestartsWeek bool
		Location           *time.Location
		Mode               string
		DailyCap           float64
	}{
		p.PointsPerWindow, p.WindowDuration, p.FillTime, p.WindowsPerDay,
		p.MaxWindowsPerDay, start, end, p.WeekendsAvailable(), p.WeekDuration,
		p.RedeemRestartsWeek, p.Location, p.Mode, p.DailyCap,
	})
}
