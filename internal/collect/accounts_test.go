package collect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestClaudeKeychainService(t *testing.T) {
	for _, tt := range []struct{ directory, service string }{
		{"", "Claude Code-credentials"},
		{"/home/usuario/.claude-cliente", "Claude Code-credentials-c0ea7e44"},
		{"/home/usuario/.claude-trabajo", "Claude Code-credentials-0b347b51"},
		{"/tmp/cafe\u0301", "Claude Code-credentials-0873cca0"},
	} {
		got, err := ClaudeKeychainService(tt.directory)
		if err != nil || got != tt.service {
			t.Errorf("%q: got %q, %v; want %q", tt.directory, got, err, tt.service)
		}
	}
}

func TestAccountLoginDiagnostics(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	executable(t, dir, "security", `test "$1" = find-generic-password && test "$2" = -s && test "$3" = Claude\ Code-credentials-c0ea7e44 && test "$4" = -w && exit 44
	echo '{"claudeAiOauth":{"accessToken":"wrong-account"}}'`)
	var unavailable *SourceUnavailable
	claude := ClaudeAPI{Enabled: true, ConfigDir: "/home/usuario/.claude-cliente"}
	if _, err := claude.Collect(context.Background()); !errors.As(err, &unavailable) ||
		unavailable.Reason != "Keychain credentials unavailable" ||
		!strings.Contains(unavailable.Remedy, "CLAUDE_CONFIG_DIR='/home/usuario/.claude-cliente' claude auth login") {
		t.Fatalf("Claude login diagnostic: %v", err)
	}

	codexDir := filepath.Join(dir, "client's codex")
	codex := CodexAPI{Enabled: true, ConfigDir: codexDir}
	if _, err := codex.Collect(context.Background()); !errors.As(err, &unavailable) ||
		unavailable.Remedy != "run CODEX_HOME='"+strings.ReplaceAll(codexDir, "'", `'\''`)+"' codex login" {
		t.Fatalf("Codex login diagnostic: %v", err)
	}
}

func TestQuickRolloutUsesModificationTime(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 11, 25, 18, 30, 0, 0, time.UTC)
	fixture, err := os.ReadFile("testdata/codex-rollout.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	write := func(day, content string, modified time.Time) {
		t.Helper()
		dir := filepath.Join(root, "2026", "11", day)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "rollout-fixture.jsonl")
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	write("24", `{"type":"session_meta","payload":{"cwd":"/projects/client/subdirectory"}}`+"\n"+string(fixture), at)
	write("25", strings.Replace(string(fixture), "35.0", "66.0", 1), at.Add(-time.Minute))
	write("18", strings.Repeat("x", 4*1024*1024+1), at.Add(-2*time.Minute))
	source := CodexRollout{Root: root, Now: func() time.Time { return at }, AccountID: "work", Projects: []string{"/projects", "/projects/client"}}
	sample, err := source.Collect(context.Background())
	if err != nil || sample.AccountID != "work" || sample.Project != "/projects/client" {
		t.Fatalf("selected sample: %+v, %v", sample, err)
	}
	for _, window := range sample.Windows {
		if window.AccountID != "work" || (window.Kind == model.Weekly && window.UsedPercent != 35) {
			t.Fatalf("wrong window: %+v", window)
		}
	}
}
