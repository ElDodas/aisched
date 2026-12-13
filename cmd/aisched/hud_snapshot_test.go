package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

func TestStatusWarnsAboutClaudeHUDWeeklyQuota(t *testing.T) {
	data, err := os.ReadFile("../../internal/engine/testdata/claude-stale-snapshots.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []model.Sample
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name      string
		history   []model.Sample
		snapshot  model.Sample
		wantLabel string
		redeemed  bool
	}{
		{"retained after redemption", samples[:3], samples[6], "retenida", true},
		{"retained without redemption", samples[2:3], samples[6], "retenida", false},
		{"live after redemption", samples[:3], samples[9], "estimada", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			snapshotPath := filepath.Join(dir, "snapshot.json")
			c := config.Config{
				DB:       filepath.Join(dir, "usage.db"),
				Accounts: []model.Account{{ID: "test-claude", Provider: model.Claude, Policy: model.Maximize, Snapshot: snapshotPath}},
			}
			db, err := store.Open(c.DB)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, s := range test.history {
				if _, err := db.Append(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			payload := map[string]any{"updated_at": test.snapshot.CapturedAt}
			for _, w := range test.snapshot.Windows {
				key := "seven_day"
				if w.Kind == model.Session {
					key = "five_hour"
				}
				reset, _ := w.ResetsAt()
				payload[key] = map[string]any{"used_percentage": w.UsedPercent, "resets_at": reset}
			}
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(snapshotPath, data, 0600); err != nil {
				t.Fatal(err)
			}
			now := func() time.Time { return test.snapshot.CapturedAt }
			var out bytes.Buffer
			if err := run(ctx, &out, c, now, "text", nil, "test-claude", true); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "Aviso: Cuota semanal "+test.wantLabel+": las instantáneas de claude-hud no se pueden ordenar en el tiempo.") ||
				strings.Contains(out.String(), "El valor puede ser anterior al canje.") != test.redeemed {
				t.Fatal(out.String())
			}
			if test.wantLabel == "retenida" {
				history, err := db.History(ctx, "test-claude", time.Time{})
				if err != nil || len(history) != len(test.history)+1 {
					t.Fatalf("read stored observations: %d, %v", len(history), err)
				}
				raw := history[len(history)-1]
				if raw.DiscardReason != "stale claude-hud snapshot (no live session window)" ||
					len(raw.Windows) != 1 || raw.Windows[0].UsedPercent != 26 ||
					!strings.Contains(out.String(), "weekly/all: 0.00%") {
					t.Fatalf("stored observation %+v; status %s", raw, &out)
				}
			}
		})
	}
}

func TestCardRendersWeeklyQuotaWarning(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required to execute the web card")
	}
	data, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	_, script, ok := strings.Cut(string(data), "<script>")
	script, _, cut := strings.Cut(script, "const weekendClass")
	if !ok || !cut {
		t.Fatal("web card script not found")
	}
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(script + `
const assert = require('node:assert/strict');
const account = {id: 'test-claude', provider: 'claude', policy: 'maximize'};
const report = {advice: {severity: 'ok'}, today: {target: 10}};
const retained = 'Cuota semanal retenida: las instantáneas de claude-hud no se pueden ordenar en el tiempo.';
const afterRedemption = 'Cuota semanal estimada: las instantáneas de claude-hud no se pueden ordenar en el tiempo. El valor puede ser anterior al canje.';
for (const warning of [retained, afterRedemption]) {
  const accountPlan = {account, weekly_quota_warning: warning};
  for (const plan of [accountPlan, {...accountPlan, report}]) {
    assert.ok(card(plan).includes('<p class="why">' + warning + '</p>'));
  }
}
assert.ok(!card({account, report}).includes('Cuota semanal'));
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("render card: %v\n%s", err, out)
	}
}
