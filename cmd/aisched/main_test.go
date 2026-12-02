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

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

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
	for i := 0;i < 2;i++ {
		out := &bytes.Buffer{}
		if e = run(context.Background(), out, c, clock, "collect", "json", nil); e != nil {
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
	if e = run(context.Background(), out, c, clock, "status", "text", nil); e != nil || !strings.Contains(out.String(), "iniciada=true") || !strings.Contains(out.String(), "UTC") || !strings.Contains(out.String(), "obsoleta=true") {
		t.Fatal(out.String(), e)
	}
	_ = os.Remove(c.Snapshot)
	_ = os.RemoveAll(c.Sessions)
	out.Reset()
	if e = run(context.Background(), out, c, clock, "status", "json", nil); e == nil {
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
	before := model.Sample{Provider: model.Claude, Source: "claude-hud", Confidence: model.Confirmed, CapturedAt: at, Windows: []model.Window{model.NewWindow(model.Weekly, "all", 80, 7 * 24 * time.Hour, at.Add(24 * time.Hour), true)}}
	before.StampWindows()
	if _, e = s.Append(context.Background(), before); e != nil {
		t.Fatal(e)
	}
	s.Close()
	for i := 1;i <= 2;i++ {
		capture := at.Add(time.Duration(i) * time.Minute)
		b, _ := json.Marshal(map[string]any{"updated_at": capture.Format(time.RFC3339), "seven_day": map[string]any{"used_percentage": 0, "resets_at": at.Add(7 * 24 * time.Hour).Format(time.RFC3339)}})
		_ = os.WriteFile(c.Snapshot, b, 0600)
		out := &bytes.Buffer{}
		_ = run(context.Background(), out, c, func() time.Time {
			return capture
		}, "status", "json", nil)
		var report statusReport
		if e = json.Unmarshal(out.Bytes(), &report); e != nil {
			t.Fatal(e)
		}
		used := report.Providers[1].Sample.Windows[0].UsedPercent
		if i == 1 && used != 80 || i == 2 && used != 0 {
			t.Fatal("guard failed across process runs", used)
		}
	}
}
