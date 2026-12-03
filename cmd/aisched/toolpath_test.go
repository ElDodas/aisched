package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Regression: started by launchd or by the app, PATH was /usr/bin:/bin and the CLI
// version lookup failed, so both API collectors fell back to stale local data.
func TestWithToolPathAddsExistingDirsAfterUserPath(t *testing.T) {
	home := t.TempDir()
	local := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	got := withToolPath("/usr/bin:/bin", home)
	parts := filepath.SplitList(got)
	if parts[0] != "/usr/bin" || parts[1] != "/bin" {
		t.Fatalf("user PATH must keep precedence: %q", got)
	}
	if !strings.Contains(got, local) {
		t.Fatalf("existing ~/.local/bin must be added: %q", got)
	}
	if strings.Contains(got, filepath.Join(home, ".bun")) {
		t.Fatalf("missing directories must not be added: %q", got)
	}
	if again := withToolPath(got, home); again != got {
		t.Fatalf("must be idempotent: %q then %q", got, again)
	}
}
