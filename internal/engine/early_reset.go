package engine

import (
	"slices"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type QuotaEvent struct {
	Type              string           `json:"type"`
	AccountID         string           `json:"account_id"`
	Provider          model.Provider   `json:"provider"`
	Source            string           `json:"source"`
	Confidence        model.Confidence `json:"confidence"`
	CapturedAt        time.Time        `json:"captured_at"`
	ConfirmedAt       time.Time        `json:"confirmed_at"`
	WeeklyResetBefore time.Time        `json:"weekly_reset_before"`
}

const EarlyReset = "early_reset"

type weeklyEvidence struct {
	known, pending model.Sample
}

// inventoryDecreased requires consecutive confirmed observations from one account and source.
func inventoryDecreased(before, after model.Sample) bool {
	return before.AccountID == after.AccountID && before.Source == after.Source &&
		before.Provider == after.Provider && after.CapturedAt.After(before.CapturedAt) &&
		before.Confidence == model.Confirmed && after.Confidence == model.Confirmed &&
		!before.Stale && !after.Stale && before.InventoryKnown && after.InventoryKnown &&
		before.AvailableCount != nil && after.AvailableCount != nil &&
		*before.AvailableCount-*after.AvailableCount == 1
}

func (m *Monitor) RecentEvents(now time.Time) []QuotaEvent {
	var events []QuotaEvent
	for _, event := range m.events {
		if age := now.Sub(event.ConfirmedAt); age >= 0 && age < 24*time.Hour {
			events = append(events, event)
		}
	}
	return events
}

// recordEarlyReset se llama al aceptar la segunda lectura compatible de la caída.
func (m *Monitor) recordEarlyReset(before, first, second model.Sample, oldReset, newReset time.Time) {
	if oldReset.Sub(first.CapturedAt) <= 2*time.Hour ||
		!second.CapturedAt.Before(oldReset) ||
		(!newReset.IsZero() && newReset.Sub(oldReset).Abs() <= time.Minute) ||
		!first.CapturedAt.After(before.CapturedAt) ||
		!unchangedInventory(before, first) || !unchangedInventory(first, second) {
		return
	}
	m.events = append(m.events, QuotaEvent{
		Type: EarlyReset, AccountID: second.AccountID, Provider: second.Provider,
		Source: second.Source, Confidence: model.Confirmed, CapturedAt: first.CapturedAt,
		ConfirmedAt: second.CapturedAt, WeeklyResetBefore: oldReset,
	})
}

func unchangedInventory(a, b model.Sample) bool {
	if a.Source != b.Source || a.Confidence != model.Confirmed || b.Confidence != model.Confirmed ||
		a.Stale || b.Stale || !a.InventoryKnown || !b.InventoryKnown ||
		(a.Plan != "" && b.Plan != "" && a.Plan != b.Plan) ||
		(a.AvailableCount == nil) != (b.AvailableCount == nil) ||
		(a.AvailableCount != nil && *a.AvailableCount != *b.AvailableCount) ||
		len(a.ResetCredits) != len(b.ResetCredits) {
		return false
	}
	// La aplicabilidad puede cambiar al caer el consumo. Se comprueba la identidad
	// y el estado de cada crédito, incluso si el total disponible se mantiene.
	for _, credit := range a.ResetCredits {
		if credit.Status == "redeeming" || !slices.ContainsFunc(b.ResetCredits, func(other model.ResetCredit) bool {
			return credit.ID == other.ID && credit.Status == other.Status &&
				credit.ResetsLeft == other.ResetsLeft && credit.ResetsTotal == other.ResetsTotal &&
				credit.Paused == other.Paused && credit.SupportedByPlan == other.SupportedByPlan &&
				credit.ExpiresAt.Equal(other.ExpiresAt) && credit.GrantedAt.Equal(other.GrantedAt)
		}) {
			return false
		}
	}
	return true
}
