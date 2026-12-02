// Package engine publica estado confirmado sin conocer los colectores.
package engine

import (
	"math"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type Monitor struct {
	Now     func() time.Time
	state   map[model.Provider]model.Sample
	pending map[string]model.Window
	known   map[string]model.Window
}

func NewMonitor(now func() time.Time) *Monitor {
	return &Monitor{Now: now, state: map[model.Provider]model.Sample{}, pending: map[string]model.Window{}, known: map[string]model.Window{}}
}

// Referencia conceptual: salvaguarda documentada en CodexBar (MIT), RESEARCH.md §3.
// Implementación propia.
// Observe preserva el dato anterior durante la doble confirmación de una caída
// semanal a <=1 %. La confirmación exige otra captura, misma ancla y consumo creciente.

func (m *Monitor) Observe(s model.Sample) model.Sample {
	s = s.Clone()
	s.PendingWeeklyReset = false
	old, exists := m.state[s.Provider]
	if exists && s.CapturedAt.Before(old.CapturedAt) {
		return old.Clone()
	}
	for i, w := range s.Windows {
		key := string(w.Kind) + ":" + w.Scope
		pendingKey := string(s.Provider) + ":" + key
		p, ok := m.known[pendingKey]
		if !ok || w.Kind == model.Session {
			m.known[pendingKey] = w
			continue
		}
		oldReset, oldReal := p.ResetsAt()
		newReset, newReal := w.ResetsAt()
		natural := oldReal && !s.CapturedAt.Before(oldReset) && newReal && newReset.After(oldReset)
		suspicious := w.UsedPercent <= 1 && p.UsedPercent > w.UsedPercent+1 && !natural
		if suspicious {
			candidate, found := m.pending[pendingKey]
			ct, cr := candidate.ResetsAt()
			compatible := found && w.CapturedAt.After(candidate.CapturedAt) && cr == newReal && (!cr || math.Abs(ct.Sub(newReset).Seconds()) <= 60) && w.Started == candidate.Started && w.UsedPercent >= candidate.UsedPercent
			if !compatible {
				m.pending[pendingKey] = w
				s.Windows[i] = p
				s.PendingWeeklyReset = true
				continue
			}
		}
		delete(m.pending, pendingKey)
		m.known[pendingKey] = w
	}
	m.state[s.Provider] = s.Clone()
	return s
}

// View marca la antigüedad sin proyectar consumo ni reinicios no observados.

func (m *Monitor) View(p model.Provider, freshness time.Duration) (model.Sample, bool) {
	s, ok := m.state[p]
	if !ok {
		return model.Sample{}, false
	}
	s = s.Clone()
	s.Stale = s.Stale || m.Now().Sub(s.CapturedAt) > freshness
	return s, true
}
