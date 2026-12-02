package main

import (
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

func planWith(now time.Time, week plan.Week, credits ...plan.Credit) []accountPlan {
	r := plan.Report{Week: week, Credits: credits}
	return []accountPlan{{Account: model.Account{ID: "personal-codex", Provider: model.Codex}, Report: &r}}
}

func TestNotifyPicksMostImportantAndNeverRepeats(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	c := plan.Credit{ID: "c1", Title: "Full reset", Status: plan.Salvable,
		DeclaredExpiry: now.Add(7 * 24 * time.Hour), UsefulExpiry: now.Add(4*24*time.Hour - time.Hour),
		RedeemAt: now.Add(-time.Minute), LatestStart: now.Add(-48 * time.Hour)}
	plans := planWith(now, plan.Week{}, c)
	log := sentLog{Sent: map[string]time.Time{}}

	n := decideNote(now, plans, log)
	if n == nil || !strings.Contains(n.Title, "canjea") {
		t.Fatalf("redeeming is the most important pending note, got %+v", n)
	}
	log.Sent[n.Key], log.Last = now, now
	if decideNote(now.Add(30*time.Minute), plans, log) != nil {
		t.Fatal("hard cap: at most one note per hour")
	}
	next := decideNote(now.Add(2*time.Hour), plans, log)
	if next == nil || next.Key == n.Key {
		t.Fatalf("a sent note must not repeat, got %+v", next)
	}
}

func TestNotifyLostCapacityOnlyNearReset(t *testing.T) {
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.Local)
	far := planWith(now, plan.Week{Started: true, Lost: 40, Reachable: 20, ResetsAt: now.Add(30 * time.Hour)})
	if n := decideNote(now, far, sentLog{Sent: map[string]time.Time{}}); n != nil {
		t.Fatalf("too early to warn: %+v", n)
	}
	near := planWith(now, plan.Week{Started: true, Lost: 40, Reachable: 20, ResetsAt: now.Add(8 * time.Hour)})
	if n := decideNote(now, near, sentLog{Sent: map[string]time.Time{}}); n == nil || !strings.Contains(n.Title, "se pierden") {
		t.Fatalf("lost capacity must be warned near the reset: %+v", n)
	}
	small := planWith(now, plan.Week{Started: true, Lost: 3, ResetsAt: now.Add(8 * time.Hour)})
	if n := decideNote(now, small, sentLog{Sent: map[string]time.Time{}}); n != nil {
		t.Fatalf("a few points are not worth a notification: %+v", n)
	}
}

func TestNotifyUnsalvableClosesOnce(t *testing.T) {
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.Local)
	c := plan.Credit{ID: "old", Title: "Full reset", Status: plan.Unsalvable, DeclaredExpiry: now.Add(time.Hour)}
	log := sentLog{Sent: map[string]time.Time{}}
	n := decideNote(now, planWith(now, plan.Week{}, c), log)
	if n == nil || !strings.HasPrefix(n.Key, "closed/") {
		t.Fatalf("closing note expected, got %+v", n)
	}
	log.Sent[n.Key] = now
	if decideNote(now.Add(3*time.Hour), planWith(now, plan.Week{}, c), log) != nil {
		t.Fatal("an unsalvable credit is announced once and then forgotten")
	}
}

// Regresión: la API y el snapshot redondean distinto el mismo reinicio (03:59:59 frente a
// 04:00:00); el aviso de capacidad perdida no debe repetirse por eso.
func TestNotifyLostKeyStableAcrossSourceRounding(t *testing.T) {
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.Local)
	reset := time.Date(2026, 12, 3, 4, 0, 0, 0, time.Local)
	log := sentLog{Sent: map[string]time.Time{}}
	n := decideNote(now, planWith(now, plan.Week{Started: true, Lost: 40, ResetsAt: reset}), log)
	if n == nil {
		t.Fatal("expected lost-capacity note")
	}
	log.Sent[n.Key] = now
	again := decideNote(now.Add(2*time.Hour), planWith(now, plan.Week{Started: true, Lost: 40, ResetsAt: reset.Add(-time.Second)}), log)
	if again != nil {
		t.Fatalf("same reset one second apart must not notify twice: %+v", again)
	}
	if !strings.Contains(n.Body, "04:00") {
		t.Fatalf("body should show the rounded reset time: %q", n.Body)
	}
}
