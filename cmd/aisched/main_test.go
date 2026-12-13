package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

func TestStatusInventoryCooldownText(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 30, 0, 0, time.UTC)
	retry, captured := now.Add(5*time.Minute), now.Add(-2*time.Hour)
	p := providerReport{Result: collect.Result{
		Provider: model.Claude, InventoryRetryAt: &retry,
		Sample:    &model.Sample{CapturedAt: now.Add(-5 * time.Second)},
		Inventory: &model.Sample{Source: "claude-api", CapturedAt: captured, Stale: true},
	}}
	report := statusReport{CapturedAt: now, Providers: []providerReport{p}}
	var out bytes.Buffer
	writeText(&out, report)
	for _, want := range []string{
		"antigüedad 5s", "antigüedad=2h0m0s", "captura=" + captured.Local().Format(time.RFC3339),
		"en espera por 429 hasta las " + retry.Local().Format("15:04"),
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %s", want, out.String())
		}
	}
	out.Reset()
	report.Providers[0].InventoryRetryAt = nil
	writeText(&out, report)
	if strings.Contains(out.String(), "captura=") || strings.Contains(out.String(), "429") {
		t.Fatalf("unexpected cooldown details in %s", out.String())
	}
}

func TestHelpAndValidation(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"status", "--format", "invalid"}, {"collect", "--since", "invalid"}} {
		out := &bytes.Buffer{}
		cmd := newCommand(func() time.Time {
			return time.Unix(1, 0)
		})
		cmd.SetOut(out)
		cmd.SetArgs(args)
		e := cmd.Execute()
		if args[0] == "--help" {
			if e != nil || !strings.Contains(out.String(), "status") || !strings.Contains(out.String(), "collect") {
				t.Fatal(out.String(), e)
			}
		} else if e == nil {
			t.Fatal("invalid flag accepted")
		}
	}
}

func TestLocalCLIIdempotencyAndFallback(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		return now
	}
	dir := t.TempDir()
	c := config.Config{DB: filepath.Join(dir, "aisched.db"), Snapshot: filepath.Join(dir, "snapshot.json"), Sessions: filepath.Join(dir, "sessions"), Freshness: 5 * time.Minute, Timeout: time.Second}
	sessions := filepath.Join(c.Sessions, "2026", "11", "25")
	_ = os.MkdirAll(sessions, 0700)
	b, e := os.ReadFile("../../internal/collect/testdata/codex-rollout.jsonl")
	if e != nil {
		t.Fatal(e)
	}
	_ = os.WriteFile(filepath.Join(sessions, "rollout-test.jsonl"), b, 0600)
	b, e = os.ReadFile("../../internal/collect/testdata/claude-snapshot.json")
	if e != nil {
		t.Fatal(e)
	}
	_ = os.WriteFile(c.Snapshot, b, 0600)
	for i := 0; i < 2; i++ {
		out := &bytes.Buffer{}
		if e = run(context.Background(), out, c, clock, "json", nil, "", true); e != nil {
			t.Fatal(e)
		}
		var report statusReport
		if e = json.Unmarshal(out.Bytes(), &report); e != nil {
			t.Fatal(e)
		}
		want := 2
		if i == 1 {
			want = 0
		}
		if report.Inserted != want || len(report.Providers) != 2 || report.Providers[0].Sample.Source != "codex-rollout" {
			t.Fatal(out.String())
		}
	}
	out := &bytes.Buffer{}
	if e = run(context.Background(), out, c, clock, "text", nil, "", true); e != nil || !strings.Contains(out.String(), "iniciada=true") || !strings.Contains(out.String(), "UTC") || !strings.Contains(out.String(), "obsoleta=true") {
		t.Fatal(out.String(), e)
	}
	_ = os.Remove(c.Snapshot)
	_ = os.RemoveAll(c.Sessions)
	out.Reset()
	if e = run(context.Background(), out, c, clock, "json", nil, "", true); e == nil {
		t.Fatal("all sources down must fail")
	}
	var report statusReport
	if e = json.Unmarshal(out.Bytes(), &report); e != nil {
		t.Fatal(e)
	}
	for _, p := range report.Providers {
		if !p.Failed || !p.FromCache || !p.Sample.Stale || p.AgeSeconds == nil {
			t.Fatal(p)
		}
	}
}

func TestGuardSurvivesProcessRestart(t *testing.T) {
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	c := config.Config{DB: filepath.Join(dir, "aisched.db"), Sessions: filepath.Join(dir, "missing"), Snapshot: filepath.Join(dir, "snapshot.json"), Freshness: time.Minute}
	s, e := store.Open(c.DB)
	if e != nil {
		t.Fatal(e)
	}
	before := model.Sample{Provider: model.Claude, Source: "claude-hud", Confidence: model.Confirmed, CapturedAt: at, Windows: []model.Window{model.NewWindow(model.Weekly, "all", 80, 7*24*time.Hour, at.Add(24*time.Hour), true)}}
	before.Windows = append(before.Windows, model.NewWindow(model.Session, "all", 1, 5*time.Hour, at.Add(time.Hour), true))
	before.SetAccount(model.PersonalClaude)
	before.StampWindows()
	if _, e = s.Append(context.Background(), before); e != nil {
		t.Fatal(e)
	}
	s.Close()
	for i := 1; i <= 2; i++ {
		capture := at.Add(time.Duration(i) * time.Minute)
		b, _ := json.Marshal(map[string]any{"updated_at": capture.Format(time.RFC3339), "five_hour": map[string]any{"used_percentage": 1, "resets_at": at.Add(time.Hour).Format(time.RFC3339)}, "seven_day": map[string]any{"used_percentage": 0, "resets_at": at.Add(7 * 24 * time.Hour).Format(time.RFC3339)}})
		_ = os.WriteFile(c.Snapshot, b, 0600)
		out := &bytes.Buffer{}
		_ = run(context.Background(), out, c, func() time.Time {
			return capture
		}, "json", nil, "", true)
		var report statusReport
		if e = json.Unmarshal(out.Bytes(), &report); e != nil {
			t.Fatal(e)
		}
		used := report.Providers[1].Sample.Windows[1].UsedPercent
		if i == 1 && used != 80 || i == 2 && used != 0 {
			t.Fatal("guard failed across process runs", used)
		}
	}
}

func TestStatusAccountFilterAndMixedBudget(t *testing.T) {
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	now := func() time.Time { return at }
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	t.Setenv("AISCHED_CONFIG", path)
	t.Setenv("AISCHED_DB", filepath.Join(dir, "aisched.db"))
	t.Setenv("AISCHED_ALLOW_CLAUDE_API", "false")
	t.Setenv("AISCHED_FRESHNESS", "5m")
	body := `[[account]]
id = "personal-claude"
provider = "claude"
policy = "maximize"
snapshot = "` + filepath.Join(dir, "own.json") + `"

[[account]]
id = "client"
provider = "claude"
policy = "mixed"
config_dir = "` + filepath.Join(dir, "claude-client") + `"
snapshot = "` + filepath.Join(dir, "client.json") + `"
reserved_points = 35

[[account]]
id = "missing"
provider = "claude"
policy = "mixed"
config_dir = "` + filepath.Join(dir, "claude-missing") + `"
`
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for name, weekly := range map[string]int{"own": 70, "client": 25} {
		snapshot := map[string]any{
			"updated_at": at,
			"five_hour":  map[string]any{"used_percentage": 1, "resets_at": at.Add(time.Hour)},
			"seven_day":  map[string]any{"used_percentage": weekly, "resets_at": at.Add(time.Hour)},
			"project":    name + "-project",
		}
		payload, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".json"), payload, 0600); err != nil {
			t.Fatal(err)
		}
	}
	execute := func(args ...string) (statusReport, string, error) {
		t.Helper()
		var out bytes.Buffer
		cmd := newCommand(now)
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"status", "--format", "json"}, args...))
		err := cmd.Execute()
		var report statusReport
		if out.Len() > 0 {
			if decodeErr := json.Unmarshal(out.Bytes(), &report); decodeErr != nil {
				t.Fatal(decodeErr)
			}
		}
		return report, out.String(), err
	}
	all, raw, err := execute()
	if err == nil || len(all.Providers) != 3 || all.Inserted != 2 {
		t.Fatalf("partial failure should still report healthy accounts: %s (%v)", raw, err)
	}
	own, client, missing := all.Providers[0], all.Providers[1], all.Providers[2]
	if own.Account.ID != model.PersonalClaude || own.Budget != nil || own.Sample.Windows[1].UsedPercent != 70 ||
		client.Account.ID != "client" || client.Account.Policy != model.Mixed ||
		client.Sample.Project != "client-project" || client.Sample.Windows[0].AccountID != "client" ||
		client.Budget == nil || *client.Budget.UsedPoints != 25 || *client.Budget.ReservedPoints != 35 || *client.Budget.SurplusPoints != 40 ||
		!missing.Failed || missing.Sample != nil || missing.Budget == nil || !missing.Budget.ConfigurationIncomplete ||
		missing.Budget.ReservedPoints != nil || missing.Budget.SurplusPoints != nil ||
		!strings.Contains(strings.Join(missing.Warnings, " "), "claude auth login") {
		t.Fatal(raw)
	}
	filtered, raw, err := execute("--account", "client")
	if err != nil || len(filtered.Providers) != 1 || filtered.Providers[0].Account.ID != "client" || filtered.Inserted != 0 {
		t.Fatalf("account filter: %s (%v)", raw, err)
	}
	if _, raw, err = execute("--account", "unknown"); err == nil || raw != "" {
		t.Fatalf("unknown account: %s (%v)", raw, err)
	}
	if err := os.Remove(filepath.Join(dir, "client.json")); err != nil {
		t.Fatal(err)
	}
	fallback, raw, err := execute("--account", "client")
	if err == nil || len(fallback.Providers) != 1 || !fallback.Providers[0].FromCache ||
		fallback.Providers[0].Sample.Project != "client-project" || fallback.Providers[0].Budget.SurplusPoints != nil {
		t.Fatalf("account-specific fallback: %s (%v)", raw, err)
	}
}
