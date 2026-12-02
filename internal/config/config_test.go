package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func isolated(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"AISCHED_DB", "AISCHED_CLAUDE_SNAPSHOT", "AISCHED_CODEX_AUTH", "AISCHED_CODEX_SESSIONS", "AISCHED_ALLOW_CODEX_API", "AISCHED_ALLOW_CLAUDE_API", "AISCHED_TIMEOUT", "AISCHED_FRESHNESS"} {
		if old, ok := os.LookupEnv(key); ok {
			t.Cleanup(func() {
				_ = os.Setenv(key, old)
			})
		} else {
			t.Cleanup(func() {
				_ = os.Unsetenv(key)
			})
		}
		_ = os.Unsetenv(key)
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("AISCHED_CONFIG", filepath.Join(dir, "config.toml"))
	return dir
}

func TestDefaultsAndOverrides(t *testing.T) {
	dir := isolated(t)
	c, e := Load()
	if e != nil || c.AllowCodexAPI || c.AllowClaudeAPI || c.Timeout != 30 * time.Second || c.Freshness != 5 * time.Minute || c.DB != filepath.Join(dir, "data", "aisched", "aisched.db") {
		t.Fatal(c, e)
	}
	_ = os.WriteFile(c.File, []byte("# Configuración\nallow_codex_api = true\nallow_claude_api = true\ntimeout = \"7s\"\nfreshness = \"2m\"\ndb = \"from-file.db\"\nclaude_snapshot = \"snapshot.json\"\ncodex_auth = \"credentials.json\"\ncodex_sessions = \"sessions\"\n"), 0600)
	t.Setenv("AISCHED_DB", filepath.Join(dir, "override.db"))
	t.Setenv("AISCHED_ALLOW_CODEX_API", "false")
	t.Setenv("AISCHED_TIMEOUT", "9s")
	c, e = Load()
	if e != nil || c.AllowCodexAPI || !c.AllowClaudeAPI || c.Timeout != 9 * time.Second || c.Freshness != 2 * time.Minute || c.DB != filepath.Join(dir, "override.db") {
		t.Fatal(c, e)
	}
}

func TestInvalidConfig(t *testing.T) {
	dir := isolated(t)
	for _, body := range []string{"unsupported = true", "allow_codex_api = maybe", "timeout = \"-1s\"", "timeout = \"bad\"", "db = 42", "db = \"\"", "[section]"} {
		if e := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := Load(); e == nil {
			t.Fatal("invalid config accepted", body)
		}
	}
}
