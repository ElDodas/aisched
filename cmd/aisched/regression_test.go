package main

import (
	"encoding/json"
	"github.com/eldodas/aisched/internal/engine/plan"
	"strings"
	"testing"
	"time"
)

// Bug: los recordatorios atrasados salen con el plazo equivocado. Un reinicio que aparece
// (o se recalcula) a 50 h de su caducidad útil dispara "reinicio en 4 días" y, una hora
// después, "reinicio en 8 días".
func TestReviewNotifyReminderClaimsMoreTimeThanLeft(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	c := plan.Credit{ID: "c1", Title: "Full reset", Status: plan.AtRisk,
		DeclaredExpiry: now.Add(50 * time.Hour), UsefulExpiry: now.Add(50 * time.Hour),
		RedeemAt: now.Add(30 * time.Hour)}
	log := sentLog{Sent: map[string]time.Time{}}
	for i := 0; i < 3; i++ {
		n := decideNote(now, planWith(now, plan.Week{}, c), log)
		if n == nil {
			return
		}
		if strings.Contains(n.Title, "4 días") || strings.Contains(n.Title, "8 días") {
			t.Fatalf("50 h left but the reminder says %q", n.Title)
		}
		log.Sent[n.Key] = now
	}
}

// Bug: en Claude un reinicio con resets_left=2 se planifica como dos unidades con el mismo
// ID y la misma caducidad declarada, así que comparten clave de aviso. Tras canjear la
// primera, el aviso "canjea" de la segunda no sale nunca.
func TestReviewNotifySecondUnitOfSameCreditIsSilenced(t *testing.T) {
	first := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	declared := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	unit1 := plan.Credit{ID: "c1", Title: "Reset", Status: plan.Salvable, DeclaredExpiry: declared,
		RedeemAt: first.Add(-time.Minute), UsefulExpiry: first.Add(5 * 24 * time.Hour)}
	now := first.Add(7 * 24 * time.Hour)
	unit2 := unit1
	unit2.RedeemAt, unit2.UsefulExpiry = now.Add(-time.Minute), now.Add(5*24*time.Hour)
	log := sentLog{Sent: map[string]time.Time{}}
	n := decideNote(first, planWith(first, plan.Week{}, unit1, unit2), log)
	if n == nil || !strings.Contains(n.Title, "canjea") {
		t.Fatalf("setup: expected first redeem note, got %+v", n)
	}
	log.record(n, first)

	// Una semana después: la primera unidad ya se canjeó y la segunda llega a su canje.
	n2 := decideNote(now, planWith(now, plan.Week{}, unit2), log)
	if n2 == nil || n2.Key == n.Key || !strings.Contains(n2.Title, "canjea") {
		t.Fatalf("second unit's redeem note suppressed by first unit's key; got %+v", n2)
	}
}

// Bug: Round(10 min) solo absorbe el desfase de un segundo si el reinicio no cae cerca de
// xx:x5. Con 14:35:00 frente a 14:34:59 las claves difieren y el aviso se repite.
func TestReviewNotifyLostKeyUnstableNearRoundingBoundary(t *testing.T) {
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.Local)
	reset := time.Date(2026, 12, 3, 4, 35, 0, 0, time.Local)
	log := sentLog{Sent: map[string]time.Time{}}
	n := decideNote(now, planWith(now, plan.Week{Started: true, Lost: 40, ResetsAt: reset}), log)
	if n == nil {
		t.Fatal("setup: expected lost-capacity note")
	}
	log.Sent[n.Key] = now
	again := decideNote(now.Add(2*time.Hour), planWith(now, plan.Week{Started: true, Lost: 40, ResetsAt: reset.Add(-time.Second)}), log)
	if again != nil {
		t.Fatalf("same reset one second apart notified twice: %q vs %q", n.Key, again.Key)
	}
}

// Bug: un instante cero con omitempty no se omite en encoding/json. latest_start llega como
// "0001-01-01T00:00:00Z", que la web y el panel toman como el plazo más urgente posible.
func TestReviewZeroLatestStartIsSerialized(t *testing.T) {
	b, _ := json.Marshal(plan.Credit{ID: "c", Status: plan.Unsalvable})
	if strings.Contains(string(b), `"latest_start":"0001-01-01T00:00:00Z"`) {
		t.Fatalf("zero latest_start serialized; JS deadlineOf/Swift deadline treat it as year 1: %s", b)
	}
}
