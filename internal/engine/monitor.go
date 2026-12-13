// Package engine publishes confirmed quota without depending on collectors.
package engine

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type Monitor struct {
	Now       func() time.Time
	state     map[string]model.Sample
	pending   map[windowKey]pendingReset
	known     map[windowKey]model.Window
	anchored  map[anchoredWindow]windowUsage
	weekly    map[string]weeklyEvidence
	inventory map[inventoryKey]model.Sample
	events    []QuotaEvent
}

type pendingReset struct {
	window           model.Window
	redemption       bool
	correctionSource string
}

type inventoryKey struct {
	accountID string
	source    string
}
type anchoredWindow struct {
	windowKey
	reset time.Time
}

type windowUsage struct {
	percent float64
	plan    string
	rank    int
}

type windowKey struct {
	accountID string
	kind      model.WindowKind
	scope     string
}

func NewMonitor(now func() time.Time) *Monitor {
	return &Monitor{
		Now: now, state: map[string]model.Sample{}, pending: map[windowKey]pendingReset{},
		known: map[windowKey]model.Window{}, anchored: map[anchoredWindow]windowUsage{},
		weekly: map[string]weeklyEvidence{}, inventory: map[inventoryKey]model.Sample{},
	}
}

// Referencia conceptual: salvaguarda documentada en CodexBar (MIT), RESEARCH.md §3.
// Implementación propia.
// Observe preserva el dato anterior durante la doble confirmación de una caída
// semanal a <=1 %. La confirmación exige otra captura, misma ancla y consumo creciente.
func (m *Monitor) Observe(s model.Sample) model.Sample {
	published, _ := m.Record(s)
	return published
}

// Record returns the publishable view and the reason to store with the raw observation.
func (m *Monitor) Record(s model.Sample) (model.Sample, string) {
	old, exists := m.state[s.AccountID]
	// Re-evaluate the monotonicity decision during replay. Older versions used both
	// spellings and discarded every window, even when only one regressed.
	if s.DiscardReason != "" && !strings.HasPrefix(s.DiscardReason, decreaseReason) &&
		!strings.HasPrefix(s.DiscardReason, "usage decreased in same window (") && s.DiscardReason != staleHUDReason {
		return old.Clone(), s.DiscardReason
	}
	if exists && s.CapturedAt.Before(old.CapturedAt) {
		return old.Clone(), ""
	}
	// Evaluate the raw capture during live collection and replay alike.
	if s.Source == "claude-hud" && !hasLiveSession(s) {
		if exists {
			for _, w := range old.Windows {
				if w.Kind == model.Weekly && w.Scope == "all" {
					old.WeeklyHUDRetained = true
					m.state[s.AccountID] = old
					break
				}
			}
		}
		return old.Clone(), staleHUDReason
	}
	key := inventoryKey{s.AccountID, s.Source}
	before := m.inventory[key]
	redeemed := inventoryDecreased(before, s)
	if s.CapturedAt.After(before.CapturedAt) {
		m.inventory[key] = s
	}
	s = s.Clone()
	s.DiscardReason = ""
	s.PendingWeeklyReset = false
	s.WeeklyHUDRetained = old.WeeklyHUDRetained
	rank := model.CalibrationRank(s.Source)
	var reason string
	rejected := 0
	for i, w := range s.Windows {
		pendingKey := windowKey{s.AccountID, w.Kind, w.Scope}
		p, ok := m.known[pendingKey]
		oldReset, oldReal := p.ResetsAt()
		newReset, newReal := w.ResetsAt()
		natural := oldReal && !s.CapturedAt.Before(oldReset) && newReal && newReset.After(oldReset)
		suspicious := ok && w.Kind != model.Session && w.UsedPercent <= 1 && p.UsedPercent > w.UsedPercent+1 && !natural
		anchor := anchoredWindow{pendingKey, anchorOf(newReset)}
		previous, known := m.anchored[anchor]
		planChanged := previous.plan != "" && s.Plan != "" && previous.plan != s.Plan
		decreased := newReal && known && !planChanged && w.UsedPercent < previous.percent-decreaseTolerance
		pending, found := m.pending[pendingKey]
		candidateReset, candidateReal := pending.window.ResetsAt()
		compatibleAnchor := found && candidateReal == newReal &&
			(!newReal || math.Abs(candidateReset.Sub(newReset).Seconds()) <= 60) &&
			w.Started == pending.window.Started
		compatible := compatibleAnchor && w.CapturedAt.After(pending.window.CapturedAt) &&
			w.UsedPercent >= pending.window.UsedPercent
		track := w.Kind == model.Weekly && w.Scope == "all"
		evidence := m.weekly[s.AccountID]
		redemptionConfirmed := pending.redemption && compatible
		correction := decreased && rank > previous.rank && !redeemed && !redemptionConfirmed
		if decreased && !redeemed && !redemptionConfirmed && !correction {
			if reason == "" {
				reason = fmt.Sprintf("%s%s/%s: %g%% to %g%%; resets_at=%s)", decreaseReason, w.Kind, w.Scope, previous.percent, w.UsedPercent, newReset.Format(time.RFC3339Nano))
			}
			s.Windows[i] = p
			rejected++
			s.PendingWeeklyReset = s.PendingWeeklyReset || (pending.redemption || pending.correctionSource != "") && w.Kind != model.Session
			continue
		}
		if decreased || suspicious {
			switch {
			case correction:
				compatible = compatible && pending.correctionSource == s.Source
			case decreased:
				compatible = redemptionConfirmed
			default:
				compatible = compatible && pending.correctionSource == ""
			}
			if !compatible {
				candidate := pendingReset{window: w, redemption: decreased && !correction}
				if correction {
					candidate.correctionSource = s.Source
				}
				m.pending[pendingKey] = candidate
				if track {
					evidence.pending = s
					m.weekly[s.AccountID] = evidence
				}
				s.Windows[i] = p
				s.PendingWeeklyReset = s.PendingWeeklyReset || w.Kind != model.Session
				continue
			}
			if track && oldReal && !pending.redemption && !correction {
				m.recordEarlyReset(evidence.known, evidence.pending, s, oldReset, newReset)
			}
		}
		delete(m.pending, pendingKey)
		m.known[pendingKey] = w
		if track {
			s.WeeklyHUDRetained = false
			m.weekly[s.AccountID] = weeklyEvidence{known: s}
		}
		if newReal {
			plan := s.Plan
			if plan == "" {
				plan = previous.plan
			}
			m.anchored[anchor] = windowUsage{percent: w.UsedPercent, plan: plan, rank: rank}
		}
	}
	if rejected > 0 && rejected == len(s.Windows) {
		return old.Clone(), reason
	}
	m.state[s.AccountID] = s.Clone()
	return s, reason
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
const decreaseReason = "usage decreased in the same window ("
const staleHUDReason = "stale claude-hud snapshot (no live session window)"

func hasLiveSession(s model.Sample) bool {
	for _, w := range s.Windows {
		if w.Kind == model.Session && w.Scope == "all" {
			reset, ok := w.ResetsAt()
			return ok && reset.After(s.CapturedAt)
		}
	}
	return false
}

// anchorOf identifica la ventana por su reinicio al minuto. La API de Claude devuelve
// resets_at con microsegundos que varían entre lecturas (03:39:59.985935, 03:40:00.189490)
// y claude-hud lo redondea a 03:40:00: con el instante exacto como clave el invariante 4
// nunca encontraba la lectura anterior.
func anchorOf(t time.Time) time.Time {
	return t.Add(30 * time.Second).Truncate(time.Minute).UTC()
}
