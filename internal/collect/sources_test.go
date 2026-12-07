package collect

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func version(context.Context) (string, error) {
	return "2.1.334", nil
}

func TestCodexAPIRequests(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	jwt := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_plan_type":"plus"}}`)) + ".x"
	if e := os.WriteFile(path, encode(map[string]any{"tokens": map[string]any{"access_token": "synthetic-access", "account_id": "synthetic-account", "id_token": jwt}}), 0600); e != nil {
		t.Fatal(e)
	}
	usage := string(fixture(t, "codex-usage.json"))
	credits := string(fixture(t, "codex-resets.json"))
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.URL.Host != "chatgpt.com" || r.Header.Get("Authorization") != "Bearer synthetic-access" || r.Header.Get("chatgpt-account-id") != "synthetic-account" || r.Header.Get("User-Agent") != "codex_cli_rs/2.1.334" {
			t.Fatal("invalid read-only request")
		}
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > 31*time.Second {
			t.Fatal("missing default timeout")
		}
		switch r.URL.Path {
		case "/backend-api/wham/usage":

			return response(200, usage), nil

		case "/backend-api/wham/rate-limit-reset-credits":

			return response(200, credits), nil

		default:

			t.Fatal("unexpected endpoint")
			return nil, nil
		}
	})}
	c := CodexAPI{Now: func() time.Time {
		return frozen
	}, Enabled: true, AuthPath: path, Client: client, Version: version}
	s, e := c.Collect(context.Background())
	if e != nil || calls != 2 || s.Source != "codex-api" {
		t.Fatal(calls, e)
	}
	// La cuenta explícita lee su auth.json aunque haya una ruta global distinta.
	if err := os.Rename(path, filepath.Join(filepath.Dir(path), "auth.json")); err != nil {
		t.Fatal(err)
	}
	c.ConfigDir, c.AccountID = filepath.Dir(path), "work-codex"
	accountSample, err := c.Collect(context.Background())
	if err != nil || accountSample.AccountID != c.AccountID || accountSample.Validate() != nil {
		t.Fatalf("account-local OAuth source: %v", err)
	}
	if err := os.Rename(filepath.Join(c.ConfigDir, "auth.json"), path); err != nil {
		t.Fatal(err)
	}
	c.ConfigDir, c.AccountID = "", ""
	usage = strings.ReplaceAll(usage, `"plan_type": "plus"`, `"plan_type": ""`)
	s, e = c.Collect(context.Background())
	if e != nil || s.Plan != "plus" {
		t.Fatal(s, e)
	}
	for _, code := range []int{401, 500} {
		calls = 0
		c.Client = &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			calls++
			return response(code, "synthetic-access"), nil
		})}
		_, e = c.Collect(context.Background())
		if e == nil || strings.Contains(e.Error(), "synthetic-access") || calls != 1 {
			t.Fatal("unsafe API error")
		}
		if code == 401 {
			var a *AuthError
			if !errors.As(e, &a) || a.Expired {
				t.Fatal(e)
			}
		}
	}
	c.Enabled = false
	if _, e = c.Collect(context.Background()); e == nil {
		t.Fatal("API enabled by default")
	}
	c.Enabled = true
	c.AuthPath = path + "missing"
	if _, e = c.Collect(context.Background()); e == nil {
		t.Fatal("missing auth accepted")
	}
	c.AuthPath = path
	_ = os.WriteFile(path, []byte(`{}`), 0600)
	if _, e = c.Collect(context.Background()); e == nil {
		t.Fatal("invalid auth accepted")
	}
}

func TestClaudeAPIRequests(t *testing.T) {
	credentials := []byte(`{"claudeAiOauth":{"accessToken":"synthetic-access","expiresAt":1,"scopes":["user:profile"],"subscriptionType":"pro"}}`)
	b := fixture(t, "claude-api-real.json")
	calls := 0
	c := ClaudeAPI{Now: func() time.Time {
		return frozen
	}, Enabled: true, Version: version, Credentials: func(context.Context) ([]byte, error) {
		return credentials, nil
	}, Client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != "https://api.anthropic.com/api/oauth/usage?cedar_ember=1" || r.Header.Get("anthropic-beta") != "oauth-2025-04-20" || r.Header.Get("User-Agent") != "claude-cli/2.1.334 (external, cli)" || r.Header.Get("Authorization") != "Bearer synthetic-access" {
			t.Fatal("invalid Claude GET")
		}
		return response(200, string(b)), nil
	})}}
	s, e := c.Collect(context.Background())
	if e != nil || s.Plan != "pro" || calls != 1 {
		t.Fatal(s, e)
	}
	c.Client = &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		return response(401, "synthetic-access"), nil
	})}
	_, e = c.Collect(context.Background())
	var auth *AuthError
	if !errors.As(e, &auth) || !auth.Expired || strings.Contains(e.Error(), "synthetic-access") {
		t.Fatal("unsafe auth error")
	}
	credentials = []byte(`{"claudeAiOauth":{"accessToken":"synthetic-access","scopes":["user:inference"]}}`)
	_, e = c.Collect(context.Background())
	if !errors.As(e, &auth) || !auth.MissingScope || !strings.Contains(e.Error(), "user:profile") {
		t.Fatal(e)
	}
	credentials = []byte(`{}`)
	if _, e = c.Collect(context.Background()); e == nil {
		t.Fatal("invalid credentials accepted")
	}
	c.Credentials = func(context.Context) ([]byte, error) {
		return nil, fmt.Errorf("synthetic-access")
	}
	_, e = c.Collect(context.Background())
	if e == nil || strings.Contains(e.Error(), "synthetic-access") {
		t.Fatal("credential error leaked")
	}
	c.Enabled = false
	if _, e = c.Collect(context.Background()); e == nil {
		t.Fatal("disabled API made a call")
	}
}

func TestHTTPFailuresAndJWT(t *testing.T) {
	for _, code := range []int{302, 403, 429, 500} {
		c := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			return response(code, "private body"), nil
		})}
		_, e := get(context.Background(), c, time.Second, "https://api.anthropic.com/api/oauth/usage", nil, "claude-api", false)
		if e == nil || strings.Contains(e.Error(), "private body") {
			t.Fatal("unsafe HTTP failure")
		}
	}
	c := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("synthetic-access")
	})}
	_, e := get(context.Background(), c, time.Second, "https://example.invalid", nil, "fixture", false)
	if e == nil || strings.Contains(e.Error(), "synthetic-access") {
		t.Fatal("transport leak")
	}
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	if _, e = get(context.Background(), c, time.Millisecond, "https://example.invalid", nil, "fixture", false); e == nil {
		t.Fatal("timeout ignored")
	}
	c.Transport = transport(func(*http.Request) (*http.Response, error) {
		return response(200, strings.Repeat("x", 4*1024*1024+1)), nil
	})
	if _, e = get(context.Background(), c, 0, "https://example.invalid", nil, "fixture", false); e == nil {
		t.Fatal("oversized response accepted")
	}
	if _, e = get(context.Background(), nil, 0, "://bad", nil, "fixture", false); e == nil {
		t.Fatal("bad URL accepted")
	}
	expired := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"exp":1}`)) + ".x"
	if !jwtExpired(expired, frozen) || jwtExpired("not-jwt", frozen) {
		t.Fatal("expiry classification")
	}
	if jwtClaims("x.%.x") != nil {
		t.Fatal("invalid JWT accepted")
	}
	for _, payload := range []string{`{"https://api.openai.com/auth":{"chatgpt_plan_type":"plus"}}`, `{"https://api.openai.com/auth/chatgpt_plan_type":"plus"}`} {
		if codexPlan("x."+base64.RawURLEncoding.EncodeToString([]byte(payload))+".x") != "plus" {
			t.Fatal("missing plan claim")
		}
	}
}

func executable(t *testing.T, dir, name, body string) {
	t.Helper()
	if e := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); e != nil {
		t.Fatal(e)
	}
}

func TestVersionAndKeychainCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	executable(t, dir, "claude", "echo '2.1.334 (Claude Code)'")
	if v, e := DetectVersion(context.Background(), "claude"); e != nil || v != "2.1.334" {
		t.Fatal(v, e)
	}
	executable(t, dir, "claude", "echo unsupported")
	if _, e := DetectVersion(context.Background(), "claude"); e == nil {
		t.Fatal("invalid version accepted")
	}
	if _, e := DetectVersion(context.Background(), "missing"); e == nil {
		t.Fatal("missing CLI accepted")
	}
	executable(t, dir, "security", "echo '{\"claudeAiOauth\":{}}'")
	if b, e := KeychainCredentials(context.Background()); e != nil || !strings.Contains(string(b), "claudeAiOauth") {
		t.Fatal("credential read failed")
	}
	executable(t, dir, "security", "echo private >&2; exit 1")
	if _, e := KeychainCredentials(context.Background()); e == nil || strings.Contains(e.Error(), "private") {
		t.Fatal("Keychain stderr leak")
	}
	if safeVersion("2.1.334\r\nAuthorization: bearer") {
		t.Fatal("header injection")
	}
}

func TestCollectorsDetectRuntimeVersion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	executable(t, dir, "claude", "echo 2.1.334")
	executable(t, dir, "codex", "echo 'codex-cli 0.172.0'")
	executable(t, dir, "security", `echo '{"claudeAiOauth":{"accessToken":"synthetic-access","scopes":["user:profile"]}}'`)
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.anthropic.com" {
			return response(200, string(fixture(t, "claude-api-real.json"))), nil
		}
		if strings.HasSuffix(r.URL.Path, "usage") {
			return response(200, string(fixture(t, "codex-usage.json"))), nil
		}
		return response(200, string(fixture(t, "codex-resets.json"))), nil
	})}
	if _, e := (ClaudeAPI{Now: func() time.Time {
		return frozen
	}, Enabled: true, Client: client}).Collect(context.Background()); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "credentials.json")
	_ = os.WriteFile(path, []byte(`{"tokens":{"access_token":"synthetic-access","account_id":"test"}}`), 0600)
	if _, e := (CodexAPI{Now: func() time.Time {
		return frozen
	}, Enabled: true, Client: client, AuthPath: path}).Collect(context.Background()); e != nil {
		t.Fatal(e)
	}
	bad := func(context.Context) (string, error) {
		return "bad", nil
	}
	if _, e := (CodexAPI{Now: func() time.Time {
		return frozen
	}, Enabled: true, Version: bad, AuthPath: path}).Collect(context.Background()); e == nil {
		t.Fatal("invalid version accepted")
	}
	if _, e := (ClaudeAPI{Now: func() time.Time {
		return frozen
	}, Enabled: true, Version: bad}).Collect(context.Background()); e == nil {
		t.Fatal("invalid version accepted")
	}
	_ = os.Remove(filepath.Join(dir, "claude"))
	if _, e := (ClaudeAPI{Now: func() time.Time {
		return frozen
	}, Enabled: true}).Collect(context.Background()); e == nil {
		t.Fatal("version detection failure ignored")
	}
}

func TestLocalFiles(t *testing.T) {
	root := t.TempDir()
	newDir := filepath.Join(root, "2026", "12", "02")
	oldDir := filepath.Join(root, "2026", "11", "25")
	_ = os.MkdirAll(newDir, 0700)
	_ = os.MkdirAll(oldDir, 0700)
	b := fixture(t, "codex-rollout.jsonl")
	_ = os.WriteFile(filepath.Join(oldDir, "rollout-old.jsonl"), b, 0600)
	newer := strings.ReplaceAll(string(b), "2026-11-25T18:00:00Z", "2026-12-02T18:00:00Z")
	_ = os.WriteFile(filepath.Join(newDir, "rollout-new.jsonl"), []byte("bad\n{}\n"+newer), 0600)
	_ = os.WriteFile(filepath.Join(newDir, "other.jsonl"), []byte("ignored"), 0600)
	c := CodexRollout{Now: func() time.Time {
		return frozen
	}, Root: root}
	s, e := c.Collect(context.Background())
	if e != nil || !s.CapturedAt.Equal(frozen) || s.Stale {
		t.Fatal(s, e)
	}
	history, e := c.Since(context.Background(), frozen.Add(-8*24*time.Hour))
	if e != nil || len(history) != 2 || !history[0].Stale {
		t.Fatal(history, e)
	}
	history, e = c.Since(context.Background(), frozen.Add(-time.Hour))
	if e != nil || len(history) != 1 {
		t.Fatal(history, e)
	}
	_ = os.Remove(filepath.Join(newDir, "rollout-new.jsonl"))
	s, e = c.Collect(context.Background())
	if e != nil || !s.Stale {
		t.Fatal(s, e)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = c.Collect(cancelled); e == nil {
		t.Fatal("cancelled scan")
	}
	if _, e = (CodexRollout{Now: c.Now, Root: root + "missing"}).Collect(context.Background()); e == nil {
		t.Fatal("missing root")
	}
	if _, e = (CodexRollout{Now: c.Now, Root: t.TempDir()}).Collect(context.Background()); e == nil {
		t.Fatal("empty root")
	}
	path := filepath.Join(t.TempDir(), "snapshot.json")
	_ = os.WriteFile(path, fixture(t, "claude-snapshot.json"), 0600)
	snap := ClaudeSnapshot{Now: c.Now, Path: path}
	if _, e = snap.Collect(context.Background()); e != nil {
		t.Fatal(e)
	}
	if _, e = snap.Collect(cancelled); e == nil {
		t.Fatal("cancelled snapshot")
	}
	_ = os.Remove(path)
	if _, e = snap.Collect(context.Background()); e == nil {
		t.Fatal("missing snapshot")
	}
}

type cacheFunc func(context.Context, string) (model.Sample, error)

type inventoryCacheFixture struct {
	cacheFunc
	inventory model.Sample
}

func (c inventoryCacheFixture) LatestInventory(context.Context, string) (model.Sample, error) {
	return c.inventory, nil
}

func TestResolverInventoryCaptureDuringCooldown(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 30, 0, 0, time.UTC)
	until := now.Add(5 * time.Minute)
	count := 2
	account := model.Account{ID: model.PersonalClaude, Provider: model.Claude}
	usage := model.Sample{
		AccountID: account.ID, Provider: account.Provider, Source: "claude-api",
		CapturedAt: now.Add(-3 * time.Hour), Confidence: model.Confirmed, InventoryKnown: true,
	}
	inventory := usage
	inventory.CapturedAt = now.Add(-2 * time.Hour)
	inventory.AvailableCount = &count
	r := Resolver{
		Now: func() time.Time { return now },
		Cache: inventoryCacheFixture{inventory: inventory, cacheFunc: func(context.Context, string) (model.Sample, error) {
			return usage, nil
		}},
		ClaudeAPI: SourceFunc(func(context.Context) (model.Sample, error) {
			return model.Sample{}, rateLimited("claude-api", until)
		}),
	}
	got := r.Resolve(context.Background(), account)
	if got.InventoryRetryAt == nil || !got.InventoryRetryAt.Equal(until) ||
		got.Inventory == nil || !got.Inventory.CapturedAt.Equal(inventory.CapturedAt) ||
		!got.Inventory.Stale || got.Inventory.AvailableCount != nil ||
		!got.Sample.CapturedAt.Equal(usage.CapturedAt) {
		t.Fatalf("unexpected cooldown result: %+v", got)
	}
	r.ClaudeAPI = SourceFunc(func(context.Context) (model.Sample, error) {
		return model.Sample{}, unavailable("claude-api", "disabled", "enable the API")
	})
	got = r.Resolve(context.Background(), account)
	if got.InventoryRetryAt != nil || got.Inventory == nil || !got.Inventory.CapturedAt.Equal(usage.CapturedAt) {
		t.Fatalf("unexpected result without cooldown: %+v", got)
	}
}

func (f cacheFunc) Latest(c context.Context, id string) (model.Sample, error) {
	return f(c, id)
}

func TestResolverWarnsOnUnknownClaudeLimitKind(t *testing.T) {
	v := doc(t, fixture(t, "claude-api-real.json"))
	weekly := v["limits"].([]any)[1].(map[string]any)
	weekly["kind"] = "new_weekly_kind"
	v["seven_day"] = nil
	r := Resolver{ClaudeAPI: SourceFunc(func(context.Context) (model.Sample, error) {
		return ParseClaudeAPI(encode(v), frozen)
	})}
	result := r.Resolve(context.Background(), model.Account{ID: model.PersonalClaude, Provider: model.Claude})
	if result.Failed || result.Fallback || result.Sample == nil || len(result.Sample.Windows) != 2 {
		t.Fatal(result)
	}
	w := result.Sample.Windows[1]
	if w.Kind != model.Weekly || w.UsedPercent != 35.8 || w.Source != "claude-api" {
		t.Fatal(w)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], `unknown limit kind "new_weekly_kind"`) {
		t.Fatal(result.Warnings)
	}
}

func TestResolverPrioritiesAndFallback(t *testing.T) {
	good := func(p model.Provider, source string, stale, inventory bool) Source {
		return SourceFunc(func(context.Context) (model.Sample, error) {
			s := model.Sample{Provider: p, Source: source, CapturedAt: frozen, Confidence: model.Confirmed, Stale: stale, InventoryKnown: inventory, Windows: []model.Window{model.NewWindow(model.Session, "all", 5, 5*time.Hour, frozen.Add(time.Hour), true)}}
			s.SetAccount(model.DefaultAccountID(p))
			s.StampWindows()
			return s, nil
		})
	}
	fail := SourceFunc(func(context.Context) (model.Sample, error) {
		return model.Sample{}, unavailable("fixture", "down", "retry")
	})
	r := Resolver{Now: func() time.Time {
		return frozen
	}, CodexAPI: good(model.Codex, "codex-api", false, true), CodexLocal: fail, ClaudeLocal: good(model.Claude, "claude-hud", false, false), ClaudeAPI: good(model.Claude, "claude-api", false, true)}
	s := r.Resolve(context.Background(), model.Account{ID: model.PersonalCodex, Provider: model.Codex})
	if s.Failed || s.Sample.Source != "codex-api" || len(s.Observations) != 1 {
		t.Fatal(s)
	}
	r.CodexAPI = fail
	r.CodexLocal = good(model.Codex, "codex-rollout", true, false)
	s = r.Resolve(context.Background(), model.Account{ID: model.PersonalCodex, Provider: model.Codex})
	if s.Failed || s.Sample.Source != "codex-rollout" || len(s.Warnings) < 1 {
		t.Fatal(s)
	}
	s = r.Resolve(context.Background(), model.Account{ID: model.PersonalClaude, Provider: model.Claude})
	if s.Sample.Source != "claude-api" || s.Inventory.Source != "claude-api" || len(s.Observations) != 1 || s.Fallback {
		t.Fatal(s)
	}
	r.ClaudeLocal = good(model.Claude, "claude-hud", true, false)
	s = r.Resolve(context.Background(), model.Account{ID: model.PersonalClaude, Provider: model.Claude})
	if s.Sample.Source != "claude-api" {
		t.Fatal(s)
	}
	r.ClaudeAPI = fail
	s = r.Resolve(context.Background(), model.Account{ID: model.PersonalClaude, Provider: model.Claude})
	if !s.Fallback || s.Failed || s.Sample.Source != "claude-hud" || !strings.Contains(strings.Join(s.Warnings, "\n"), "claude-hud fallback: fixture: down") {
		t.Fatal(s)
	}
	r.ClaudeLocal = fail
	r.ClaudeAPI = fail
	r.Cache = cacheFunc(func(context.Context, string) (model.Sample, error) {
		s, _ := good(model.Claude, "claude-api", false, true).Collect(context.Background())
		return s, nil
	})
	s = r.Resolve(context.Background(), model.Account{ID: model.PersonalClaude, Provider: model.Claude})
	if !s.Failed || !s.FromCache || !s.Sample.Stale || !s.Sample.CapturedAt.Equal(frozen) || s.Inventory.AvailableCount != nil {
		t.Fatal(s)
	}
	r.Cache = cacheFunc(func(context.Context, string) (model.Sample, error) {
		return model.Sample{}, errors.New("empty")
	})
	s = r.Resolve(context.Background(), model.Account{ID: model.PersonalClaude, Provider: model.Claude})
	if !s.Failed || s.Sample != nil {
		t.Fatal(s)
	}
	r = Resolver{}
	if s = r.Resolve(context.Background(), model.Account{ID: model.PersonalCodex, Provider: model.Codex}); !s.Failed {
		t.Fatal(s)
	}
	r.CodexAPI = SourceFunc(func(context.Context) (model.Sample, error) {
		return model.Sample{}, nil
	})
	if s = r.Resolve(context.Background(), model.Account{ID: model.PersonalCodex, Provider: model.Codex}); !s.Failed {
		t.Fatal(s)
	}
	r.CodexAPI = good(model.Claude, "wrong-provider", false, false)
	if s = r.Resolve(context.Background(), model.Account{ID: model.PersonalCodex, Provider: model.Codex}); !s.Failed {
		t.Fatal(s)
	}
	r.CodexAPI = SourceFunc(func(context.Context) (model.Sample, error) {
		s, _ := good(model.Codex, "fixture", false, false).Collect(context.Background())
		s.Windows = nil
		return s, nil
	})
	if s = r.Resolve(context.Background(), model.Account{ID: model.PersonalCodex, Provider: model.Codex}); !s.Failed {
		t.Fatal(s)
	}
	if Age(frozen, frozen.Add(time.Hour)) != 0 || Age(frozen, frozen.Add(-time.Hour)) != time.Hour {
		t.Fatal("incorrect age")
	}
}

func TestResolverPrefersClaudeAPIWithSleepingSessions(t *testing.T) {
	api := SourceFunc(func(context.Context) (model.Sample, error) {
		return ParseClaudeAPI([]byte(`{
			"five_hour":{"utilization":62,"utilization_precise":62.4,"resets_at":"2026-12-02T21:50:00Z"},
			"seven_day":{"utilization":35,"utilization_precise":35.5,"resets_at":"2026-12-03T03:00:00Z"}
		}`), frozen)
	})
	snapshotReads := 0
	local := SourceFunc(func(context.Context) (model.Sample, error) {
		snapshotReads++
		return ParseClaudeSnapshot([]byte(`{
			"updated_at":"2026-12-02T18:00:00Z","five_hour":null,
			"seven_day":{"used_percentage":27,"resets_at":"2026-12-03T03:00:00Z"}
		}`), frozen, time.Minute)
	})
	r := Resolver{ClaudeAPI: api, ClaudeLocal: local}
	result := r.Resolve(context.Background(), model.Account{ID: model.PersonalClaude, Provider: model.Claude})
	if result.Sample == nil || result.Sample.Source != "claude-api" || len(result.Sample.Windows) != 2 ||
		result.Sample.Windows[0].UsedPercent != 62.4 || result.Sample.Windows[1].UsedPercent != 35.5 ||
		snapshotReads != 0 {
		t.Fatalf("unexpected resolution: %+v; snapshot reads=%d", result.Sample, snapshotReads)
	}
}

func TestAuthClassificationAndRedirectIsolation(t *testing.T) {
	for _, body := range []string{`{"code":"token_expired"}`, `{"error":{"code":"expired_token"}}`, `{"error":"token_expired"}`} {
		c := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			return response(401, body), nil
		})}
		_, err := get(context.Background(), c, time.Second, "https://chatgpt.com/backend-api/wham/usage", nil, "codex-api", false)
		var auth *AuthError
		var unavailable *SourceUnavailable
		if !errors.As(err, &auth) || !auth.Expired || !errors.As(err, &unavailable) {
			t.Fatal("wrong authentication classification")
		}
	}
	calls := 0
	c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "chatgpt.com" {
			t.Fatal("credential redirect followed")
		}
		resp := response(302, "")
		resp.Header.Set("Location", "https://example.invalid")
		return resp, nil
	})}
	if _, err := get(context.Background(), c, time.Second, "https://chatgpt.com/backend-api/wham/usage", map[string]string{"Authorization": "Bearer synthetic-access"}, "codex-api", false); err == nil || calls != 1 {
		t.Fatal("redirect isolation failed")
	}
}
