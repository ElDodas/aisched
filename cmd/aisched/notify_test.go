package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
)

func TestNotifyCreditKeysStayStableAcrossRecalculations(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		kind        string
		untilExpiry time.Duration
	}{
		{"start", 12 * 24 * time.Hour},
		{"redeem", 12 * 24 * time.Hour},
		{"remind192", 7 * 24 * time.Hour},
		{"remind96", 3 * 24 * time.Hour},
		{"remind24", 23 * time.Hour},
		{"closed", 12 * 24 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			credit := plan.Credit{ID: "credit", Status: plan.Salvable, DeclaredExpiry: now.Add(14 * 24 * time.Hour),
				UsefulExpiry: now.Add(tt.untilExpiry), RedeemAt: now.Add(20 * time.Hour)}
			switch tt.kind {
			case "start":
				credit.LatestStart = now.Add(time.Hour)
			case "redeem":
				credit.RedeemAt = now.Add(-time.Hour)
			case "closed":
				credit.Status = plan.Unsalvable
			}
			log := sentLog{Sent: map[string]time.Time{}}
			for i := range 10 {
				at := now.Add(time.Duration(i) * time.Hour)
				n := decideNote(at, planWith(at, plan.Week{}, credit), log)
				if i == 0 {
					if n == nil || !strings.HasPrefix(n.Key, tt.kind+"/") {
						t.Fatalf("first recalculation: want %s, got %+v", tt.kind, n)
					}
					log.record(n, at)
				} else if n != nil {
					t.Fatalf("recalculation %d repeated notice: %+v", i+1, n)
				}
				credit.RedeemAt = credit.RedeemAt.Add(-time.Minute)
			}
		})
	}
}

func TestNotifyAdvanceUsesLastAnnouncedDate(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	credit := plan.Credit{ID: "credit", Status: plan.Salvable, DeclaredExpiry: now.Add(14 * 24 * time.Hour),
		UsefulExpiry: now.Add(6 * 24 * time.Hour), RedeemAt: now.Add(4 * 24 * time.Hour)}
	path := filepath.Join(t.TempDir(), "notified.json")
	log := loadSent(path, now)
	n := decideNote(now, planWith(now, plan.Week{}, credit), log)
	if n == nil || !strings.HasPrefix(n.Key, "remind192/") {
		t.Fatalf("first notice must announce the planned date: %+v", n)
	}
	log.record(n, now)
	if err := saveSent(path, log); err != nil {
		t.Fatal(err)
	}

	original := credit.RedeemAt
	for i, shift := range []time.Duration{time.Hour, -12 * time.Hour, -12*time.Hour - time.Minute, -12*time.Hour - 2*time.Minute} {
		at := now.Add(time.Duration(i+1) * time.Hour)
		credit.RedeemAt = original.Add(shift)
		log = loadSent(path, at)
		n := decideNote(at, planWith(at, plan.Week{}, credit), log)
		if i != 2 {
			if n != nil {
				t.Fatalf("shift %s: unexpected notice %+v", shift, n)
			}
			continue
		}
		if n == nil || !strings.HasPrefix(n.Key, "advance/") || !strings.Contains(n.Body, "El plan cambia: canjea") {
			t.Fatalf("shift %s: want an explicit advance notice, got %+v", shift, n)
		}
		log.record(n, at)
		if err := saveSent(path, log); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadSentAcceptsLegacyKeys(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "notified.json")
	key := "remind192/personal-claude/credit/20261210/202612090430"
	if err := os.WriteFile(path, []byte(`{"sent":{"`+key+`":"2026-12-05T12:00:00Z"},"last":"2026-12-05T12:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	log := loadSent(path, now)
	if !log.Last.Equal(now) || !log.Sent[key].Equal(now) {
		t.Fatalf("legacy log did not load: %+v", log)
	}
}

func planWith(now time.Time, week plan.Week, credits ...plan.Credit) []server.AccountPlan {
	r := plan.Report{Week: week, Credits: credits}
	return []server.AccountPlan{{Account: model.Account{ID: "personal-codex", Provider: model.Codex}, Report: &r}}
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
