// Package engine publica estado confirmado sin conocer los colectores.
package engine

import (
	"fmt"
	"math"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type Monitor struct {
	Now      func() time.Time
	state    map[string]model.Sample
	pending  map[windowKey]model.Window
	known    map[windowKey]model.Window
	anchored map[anchoredWindow]windowUsage
	weekly   map[string]weeklyEvidence
	events   []QuotaEvent
}
type anchoredWindow struct {
	windowKey
	reset time.Time
}

type windowUsage struct {
	percent float64
	plan    string
}

type windowKey struct {
	accountID string
	kind      model.WindowKind
	scope     string
}

func NewMonitor(now func() time.Time) *Monitor {
	return &Monitor{Now: now, state: map[string]model.Sample{}, pending: map[windowKey]model.Window{}, known: map[windowKey]model.Window{}, anchored: map[anchoredWindow]windowUsage{}, weekly: map[string]weeklyEvidence{}}
}

// Referencia conceptual: salvaguarda documentada en CodexBar (MIT), RESEARCH.md §3.
// Implementación propia.
// Observe preserva el dato anterior durante la doble confirmación de una caída
// semanal a <=1 %. La confirmación exige otra captura, misma ancla y consumo creciente.
func (m *Monitor) Observe(s model.Sample) model.Sample {
	published, _ := m.Record(s)
	return published
}

// Record devuelve la vista publicable y el motivo que debe quedar en la observación original.
func (m *Monitor) Record(s model.Sample) (model.Sample, string) {
	old, exists := m.state[s.AccountID]
	if s.DiscardReason != "" {
		return old.Clone(), s.DiscardReason
	}
	if exists && s.CapturedAt.Before(old.CapturedAt) {
		return old.Clone(), ""
	}
	for _, w := range s.Windows {
		key := windowKey{s.AccountID, w.Kind, w.Scope}
		if reset, real := w.ResetsAt(); real {
			previous, known := m.anchored[anchoredWindow{key, anchorOf(reset)}]
			// Un cambio de plan explícito cambia el cupo sobre el que se calcula el porcentaje.
			planChanged := previous.plan != "" && s.Plan != "" && previous.plan != s.Plan
			// Tolerancia de un punto: claude-hud redondea a entero y la API da décimas, así que
			// 48 (hud) seguido de 47,7 (API) es la misma lectura, no una bajada.
			if known && !planChanged && w.UsedPercent < previous.percent-decreaseTolerance {
				reason := fmt.Sprintf("usage decreased in the same window (%s/%s: %g%% to %g%%; resets_at=%s)", w.Kind, w.Scope, previous.percent, w.UsedPercent, reset.Format(time.RFC3339Nano))
				return old.Clone(), reason
			}
		}
	}
	s = s.Clone()
	s.PendingWeeklyReset = false
	for i, w := range s.Windows {
		pendingKey := windowKey{s.AccountID, w.Kind, w.Scope}
		p, ok := m.known[pendingKey]
		oldReset, oldReal := p.ResetsAt()
		newReset, newReal := w.ResetsAt()
		natural := oldReal && !s.CapturedAt.Before(oldReset) && newReal && newReset.After(oldReset)
		suspicious := ok && w.Kind != model.Session && w.UsedPercent <= 1 && p.UsedPercent > w.UsedPercent+1 && !natural
		track := w.Kind == model.Weekly && w.Scope == "all"
		evidence := m.weekly[s.AccountID]
		if suspicious {
			candidate, found := m.pending[pendingKey]
			ct, cr := candidate.ResetsAt()
			compatible := found && w.CapturedAt.After(candidate.CapturedAt) && cr == newReal && (!cr || math.Abs(ct.Sub(newReset).Seconds()) <= 60) && w.Started == candidate.Started && w.UsedPercent >= candidate.UsedPercent
			if !compatible {
				m.pending[pendingKey] = w
				if track {
					evidence.pending = s
					m.weekly[s.AccountID] = evidence
				}
				s.Windows[i] = p
				s.PendingWeeklyReset = true
				continue
			}
			if track && oldReal {
				m.recordEarlyReset(evidence.known, evidence.pending, s, oldReset, newReset)
			}
		}
		delete(m.pending, pendingKey)
		m.known[pendingKey] = w
		if track {
			m.weekly[s.AccountID] = weeklyEvidence{known: s}
		}
		if newReal {
			key := anchoredWindow{pendingKey, anchorOf(newReset)}
			plan := s.Plan
			if plan == "" {
				plan = m.anchored[key].plan
			}
			m.anchored[key] = windowUsage{w.UsedPercent, plan}
		}
	}
	m.state[s.AccountID] = s.Clone()
	return s, ""
}

// View marca la antigüedad sin proyectar consumo ni reinicios no observados.

func (m *Monitor) View(accountID string, freshness time.Duration) (model.Sample, bool) {
	s, ok := m.state[accountID]
	if !ok {
		return model.Sample{}, false
	}
	s = s.Clone()
	s.Stale = s.Stale || m.Now().Sub(s.CapturedAt) > freshness
	return s, true
}

// decreaseTolerance: bajada máxima que se atribuye al redondeo de las fuentes.
const decreaseTolerance = 1.0

// anchorOf identifica la ventana por su reinicio al minuto. La API de Claude devuelve
// resets_at con microsegundos que varían entre lecturas (03:39:59.985935, 03:40:00.189490)
// y claude-hud lo redondea a 03:40:00: con el instante exacto como clave el invariante 4
// nunca encontraba la lectura anterior.
func anchorOf(t time.Time) time.Time {
	return t.Add(30 * time.Second).Truncate(time.Minute).UTC()
}
