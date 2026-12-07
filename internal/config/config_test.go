package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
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
	if e != nil || c.AllowCodexAPI || c.AllowClaudeAPI || c.Timeout != 30*time.Second || c.Freshness != 5*time.Minute || c.DB != filepath.Join(dir, "data", "aisched", "aisched.db") {
		t.Fatal(c, e)
	}
	_ = os.WriteFile(c.File, []byte("# Configuración\nallow_codex_api = true\nallow_claude_api = true\ntimeout = \"7s\"\nfreshness = \"2m\"\ndb = \"from-file.db\"\nclaude_snapshot = \"snapshot.json\"\ncodex_auth = \"credentials.json\"\ncodex_sessions = \"sessions\"\n"), 0600)
	t.Setenv("AISCHED_DB", filepath.Join(dir, "override.db"))
	t.Setenv("AISCHED_ALLOW_CODEX_API", "false")
	t.Setenv("AISCHED_TIMEOUT", "9s")
	c, e = Load()
	if e != nil || c.AllowCodexAPI || !c.AllowClaudeAPI || c.Timeout != 9*time.Second || c.Freshness != 2*time.Minute || c.DB != filepath.Join(dir, "override.db") {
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

func TestServeAllowedHosts(t *testing.T) {
	path := filepath.Join(isolated(t), "config.toml")
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"omitted", "", nil},
		{"empty list", "serve_allowed_hosts = []", nil},
		{"configured", `serve_allowed_hosts = ["mac.example.ts.net:8742", "Other.example.test:65535"]`,
			[]string{"mac.example.ts.net:8742", "Other.example.test:65535"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tt.body), 0600); err != nil {
				t.Fatal(err)
			}
			c, err := Load()
			if err != nil || !reflect.DeepEqual(c.ServeAllowedHosts, tt.want) {
				t.Fatalf("ServeAllowedHosts = %q, err = %v, want %q", c.ServeAllowedHosts, err, tt.want)
			}
		})
	}
}

func TestInvalidServeAllowedHosts(t *testing.T) {
	path := filepath.Join(isolated(t), "config.toml")
	for _, entry := range []string{
		"",
		"mac.example.ts.net",
		"mac.example.ts.net:",
		"mac.example.ts.net:0",
		"mac.example.ts.net:65536",
		"mac.example.ts.net:-1",
		"mac.example.ts.net:https",
		"*.ts.net:8742",
		"https://mac.example.ts.net:8742",
		"mac.example.ts.net:8742/plan",
		"mac.example.ts.net/plan:8742",
	} {
		t.Run(entry, func(t *testing.T) {
			body := `serve_allowed_hosts = ["mac.example.ts.net:8742", ` + strconv.Quote(entry) + "]"
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), strconv.Quote(entry)) {
				t.Fatalf("Load error = %v, want it to name %q", err, entry)
			}
		})
	}
}

func TestAccountConfiguration(t *testing.T) {
	dir := isolated(t)
	body := `allow_claude_api = true
[[account]]
id = "client"
provider = "claude"
owner = "client"
plan = "team"
policy = "mixed"
config_dir = "~/.claude-client"
snapshot = "./client.json"
projects = ["a,b", "c"]
reserved_points = 0
points_per_window = 100

[[account]]
id = "second"
provider = "claude"
policy = "mixed"
config_dir = "~/other"
`
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || !c.AllowClaudeAPI || len(c.Accounts) != 2 {
		t.Fatal(c, err)
	}
	client, second := c.Accounts[0], c.Accounts[1]
	if client.ReservedPoints == nil || *client.ReservedPoints != 0 || second.ReservedPoints != nil ||
		client.PointsPerWindow == nil || *client.PointsPerWindow != 100 || second.PointsPerWindow != nil ||
		!filepath.IsAbs(client.ConfigDir) || !filepath.IsAbs(client.Snapshot) ||
		len(client.Projects) != 2 || client.Projects[0] != "a,b" || second.Snapshot != "" {
		t.Fatal(c.Accounts)
	}
	for _, suffix := range []string{"reserved_points = -1", "reserved_points = NaN", "reserved_points = 101", "projects = [42]", "projects = [\"\"]", "policy = \"mixed\"", `[[account]]
id = "client"
provider = "claude"
policy = "maximize"`} {
		if err := os.WriteFile(path, []byte(body+suffix+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Fatalf("accepted invalid account configuration %q", suffix)
		}
	}
}

func TestInvalidPointsPerWindow(t *testing.T) {
	dir := isolated(t)
	path := filepath.Join(dir, "config.toml")
	write := func(setting string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("[[account]]\nid = \"cliente-1\"\nprovider = \"claude\"\npolicy = \"mixed\"\n"+setting+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("reserved_points = -1")
	_, reservationErr := Load()
	for _, invalid := range []string{"0", "-1", "NaN", "101", "+Inf", "-Inf", "\"private-value\""} {
		t.Run(invalid, func(t *testing.T) {
			write("points_per_window = " + invalid)
			_, err := Load()
			if err == nil || reflect.TypeOf(err) != reflect.TypeOf(reservationErr) ||
				!strings.Contains(err.Error(), "points_per_window") || strings.Contains(err.Error(), "private-value") {
				t.Fatalf("unexpected configuration error: %v", err)
			}
		})
	}
}
