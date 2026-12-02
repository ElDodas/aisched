package plan

import (
	"time"

	"github.com/eldodas/aisched/internal/model"
)

// Rate es el ritmo de consumo dentro de la ventana vigente, en puntos de esa ventana por
// hora. Patrón de claude-quota-planner (MIT): se filtra el histórico por el mismo
// reinicio para que un reinicio no contamine la pendiente.
type Rate struct {
	PerHour *float64 `json:"per_hour"`
	Samples int      `json:"samples"`
	// Reason explica por qué no hay ritmo. Pocas muestras y poco tiempo son problemas
	// distintos: lo primero se arregla muestreando, lo segundo esperando.
	Reason string `json:"reason,omitempty"`
}

const (
	FewSamples  = "pocas muestras en la ventana vigente"
	ShortSignal = "menos de un minuto de señal: esperar"
)

// RateOf calcula el ritmo de la ventana kind/scope a partir del histórico de una cuenta.
// Solo usa muestras de la misma ventana que la más reciente (mismo reinicio).
func RateOf(history []model.Sample, kind model.WindowKind, scope string) Rate {
	type point struct {
		at   time.Time
		used float64
	}
	var latestReset time.Time
	var pts []point
	for _, s := range history {
		for _, w := range s.Windows {
			if w.Kind != kind || w.Scope != scope || w.Stale {
				continue
			}
			r, ok := w.ResetsAt()
			if !ok {
				continue
			}
			if r.After(latestReset) {
				latestReset, pts = r, nil
			}
			if r.Equal(latestReset) {
				pts = append(pts, point{s.CapturedAt, w.UsedPercent})
			}
		}
	}
	if len(pts) < 2 {
		return Rate{Samples: len(pts), Reason: FewSamples}
	}
	first, last := pts[0], pts[0]
	for _, p := range pts {
		if p.at.Before(first.at) {
			first = p
		}
		if p.at.After(last.at) {
			last = p
		}
	}
	hours := last.at.Sub(first.at).Hours()
	if hours < 1.0/60 {
		return Rate{Samples: len(pts), Reason: ShortSignal}
	}
	v := (last.used - first.used) / hours
	if v < 0 {
		v = 0
	}
	return Rate{PerHour: &v, Samples: len(pts)}
}
