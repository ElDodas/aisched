package main

import (
	"os"
	"path/filepath"
	"strings"
)

// toolDirs: where the provider CLIs usually live. launchd and apps started from Finder get
// a minimal PATH (/usr/bin:/bin:/usr/sbin:/sbin), so `codex --version` and
// `claude --version` failed with "CLI version unavailable" even though both were
// installed. The collectors need those versions for the User-Agent.
func toolDirs(home string) []string {
	return []string{
		filepath.Join(home, ".local", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		filepath.Join(home, ".npm-global", "bin"),
		filepath.Join(home, ".bun", "bin"),
		filepath.Join(home, ".volta", "bin"),
		filepath.Join(home, ".claude", "local"),
	}
}

// withToolPath appends the usual CLI directories that are missing from path. The
// existing entries keep their order and precedence: nothing the user set is overridden.
func withToolPath(path, home string) string {
	seen := map[string]bool{}
	parts := []string{}
	for _, p := range filepath.SplitList(path) {
		if p != "" && !seen[p] {
			seen[p] = true
			parts = append(parts, p)
		}
	}
	for _, d := range toolDirs(home) {
		if seen[d] {
			continue
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			seen[d] = true
			parts = append(parts, d)
		}
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

func ensureToolPath() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	_ = os.Setenv("PATH", withToolPath(os.Getenv("PATH"), home))
}
