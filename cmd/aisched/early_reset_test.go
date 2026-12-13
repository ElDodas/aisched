package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

func earlyResetFixture(t *testing.T) []model.Sample {
	t.Helper()
	raw, err := os.ReadFile("testdata/codex-early-reset.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	if err := json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	return samples
}

func TestEarlyResetRequiresConfirmationAndUnchangedInventory(t *testing.T) {
	tests := []struct {
		name   string
		change func([]model.Sample) []model.Sample
		want   int
	}{
		{name: "real episode", want: 1},
		{name: "first reading only", change: func(s []model.Sample) []model.Sample { return s[:2] }},
		{name: "duplicate reading", change: func(s []model.Sample) []model.Sample {
			return []model.Sample{s[0], s[1], s[1]}
		}},
		{name: "natural reset", change: func(s []model.Sample) []model.Sample {
			w := s[0].Windows[0]
			s[0].Windows[0] = model.NewWindow(w.Kind, w.Scope, w.UsedPercent, w.Duration, s[1].CapturedAt, true)
			return s
		}},
		{name: "two hours remaining", change: func(s []model.Sample) []model.Sample {
			w := s[0].Windows[0]
			s[0].Windows[0] = model.NewWindow(w.Kind, w.Scope, w.UsedPercent, w.Duration, s[1].CapturedAt.Add(2*time.Hour), true)
			return s
		}},
		{name: "redeemed credit", change: func(s []model.Sample) []model.Sample {
			w := s[0].Windows[0]
			reset, _ := w.ResetsAt()
			s[0].Windows[0] = model.NewWindow(w.Kind, w.Scope, 95, w.Duration, reset, true)
			left := 1
			for i := 1; i < len(s); i++ {
				s[i].AvailableCount = &left
				s[i].ResetCredits[0].Status = "redeemed"
			}
			return s
		}},
		{name: "changed credit at same total", change: func(s []model.Sample) []model.Sample {
			s[2].ResetCredits[0].ID = "different-credit"
			return s
		}},
		{name: "inventory not observed", change: func(s []model.Sample) []model.Sample {
			s[1].InventoryKnown = false
			return s
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			samples := earlyResetFixture(t)
			now := func() time.Time { return samples[len(samples)-1].CapturedAt }
			if tt.change != nil {
				samples = tt.change(samples)
			}
			for i := range samples {
				samples[i].SetAccount(samples[i].AccountID)
				samples[i].StampWindows()
			}
			result := collect.Result{Provider: model.Codex}
			_, events := observeAccount(&result, samples, nil, now)
			if len(events) != tt.want {
				t.Fatalf("got events %+v, want %d", events, tt.want)
			}
			if tt.want > 0 {
				event := events[0]
				if event.Type != engine.EarlyReset || !event.CapturedAt.Equal(samples[1].CapturedAt) ||
					!event.ConfirmedAt.Equal(samples[2].CapturedAt) || event.Confidence != model.Confirmed ||
					event.Source != "codex-api" {
					t.Fatalf("unexpected event: %+v", event)
				}
			}
		})
	}
}

func TestEarlyResetFromHistoryNotifiesOnce(t *testing.T) {
	samples := earlyResetFixture(t)
	account := model.Account{ID: samples[0].AccountID, Provider: model.Codex, Policy: model.Maximize}
	c := config.Config{DB: filepath.Join(t.TempDir(), "history.db"), Accounts: []model.Account{account}}
	ctx := context.Background()
	db, err := store.Open(c.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range samples {
		if _, err := db.Append(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	at := samples[3].CapturedAt
	now := func() time.Time { return at }
	plans, err := buildPlans(ctx, c, now, account.ID, options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || len(plans[0].Events) != 1 {
		t.Fatalf("expected API plan to include one early reset, got %+v", plans)
	}
	log := sentLog{Sent: map[string]time.Time{}}
	n := decideNote(at, plans, log)
	if n == nil || n.Key != "early_reset/"+account.ID+"/"+samples[1].CapturedAt.Format(time.RFC3339Nano) {
		t.Fatalf("expected early reset notification, got %+v", n)
	}
	log.record(n, at)
	path := filepath.Join(t.TempDir(), "notified.json")
	if err := saveSent(path, log); err != nil {
		t.Fatal(err)
	}
	at = at.Add(2 * time.Hour)
	plans, err = buildPlans(ctx, c, now, account.ID, options{})
	if err != nil {
		t.Fatal(err)
	}
	if again := decideNote(at, plans, loadSent(path, at)); again != nil && again.Key == n.Key {
		t.Fatalf("duplicate notification: %+v", again)
	}
	at = samples[2].CapturedAt.Add(24 * time.Hour)
	plans, err = buildPlans(ctx, c, now, account.ID, options{})
	if err != nil {
		t.Fatal(err)
	}
	if next := decideNote(at, plans, sentLog{}); len(plans[0].Events) != 0 || next != nil && next.Key == n.Key {
		t.Fatal("event still visible after 24 hours")
	}
}

func TestCodexSpontaneousResetRemainsAnEarlyReset(t *testing.T) {
	samples := earlyResetFixture(t)
	now := func() time.Time { return samples[len(samples)-1].CapturedAt }
	monitor := engine.NewMonitor(now)
	for i, s := range samples {
		s.SetAccount(s.AccountID)
		s.StampWindows()
		got, reason := monitor.Record(s)
		if reason != "" || (i == 1 && (!got.PendingWeeklyReset || got.Windows[0].UsedPercent != samples[0].Windows[0].UsedPercent)) {
			t.Fatalf("reading %d: %+v, reason %q", i, got, reason)
		}
	}
	events := monitor.RecentEvents(now())
	if len(events) != 1 || events[0].Type != engine.EarlyReset || !events[0].CapturedAt.Equal(samples[1].CapturedAt) {
		t.Fatalf("unexpected quota events: %+v", events)
	}
	if got := plan.DetectRedemptions(samples); len(got) != 0 {
		t.Fatalf("spontaneous reset classified as a redemption: %+v", got)
	}
}
