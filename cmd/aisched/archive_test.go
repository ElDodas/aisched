package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

func TestArchiveCLILeavesPlanAndStatusUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.db")
	t.Setenv("AISCHED_CONFIG", filepath.Join(dir, "no-config.toml"))
	t.Setenv("AISCHED_DB", path)
	sessions := filepath.Join(dir, "sessions")
	t.Setenv("AISCHED_CODEX_SESSIONS", sessions)
	dated := filepath.Join(sessions, "2026", "11", "25")
	if err := os.MkdirAll(dated, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dated, "rollout-test.jsonl"), v1Fixture(t, "codex-rollout.jsonl"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AISCHED_CODEX_AUTH", filepath.Join(dir, "no-auth.json"))
	t.Setenv("AISCHED_CLAUDE_SNAPSHOT", filepath.Join(dir, "no-snapshot.json"))
	t.Setenv("AISCHED_ALLOW_CODEX_API", "false")
	t.Setenv("AISCHED_ALLOW_CLAUDE_API", "false")

	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	old := now.Add(-31 * 24 * time.Hour)
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	usage, resets := v1Fixture(t, "codex-usage.json"), v1Fixture(t, "codex-resets.json")
	for _, at := range []time.Time{old, old.Add(time.Minute), old.Add(2 * time.Minute), old.Add(3 * time.Minute), now.Add(-time.Minute)} {
		sample, err := collect.ParseCodexAPI(usage, resets, at)
		if err != nil {
			t.Fatal(err)
		}
		if added, err := db.Append(context.Background(), sample); err != nil || !added {
			t.Fatalf("seed capture = %v (%v)", added, err)
		}
	}

	run := func(args ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		cmd := newCommand(func() time.Time { return now })
		cmd.SetOut(&out)
		cmd.SetArgs(append(args, "--format", "json"))
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	run("status", "--account", model.PersonalCodex)
	statusBefore := run("status", "--account", model.PersonalCodex)
	planBefore := run("plan", "--account", model.PersonalCodex)
	var first, second store.ArchiveResult
	if err := json.Unmarshal(run("archive"), &first); err != nil || first.Moved != 2 || first.From == nil || first.To == nil {
		t.Fatalf("archive = %+v (%v)", first, err)
	}
	if err := json.Unmarshal(run("archive"), &second); err != nil || second != (store.ArchiveResult{}) {
		t.Fatalf("second archive = %+v (%v)", second, err)
	}
	if after := run("status", "--account", model.PersonalCodex); !bytes.Equal(after, statusBefore) {
		t.Fatal("status changed after archive")
	}
	if after := run("plan", "--account", model.PersonalCodex); !bytes.Equal(after, planBefore) {
		t.Fatal("plan changed after archive")
	}
}
