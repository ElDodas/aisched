package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
)

func TestV1AuthTransitions(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	account := model.Account{ID: model.PersonalCodex, Provider: model.Codex}
	path := filepath.Join(t.TempDir(), "auth.db")
	usage := v1Fixture(t, "codex-usage.json")
	credits := v1Fixture(t, "codex-resets.json")
	secret := "secret-token Claude Code-credentials-example raw-provider-error"
	for _, step := range []struct {
		name   string
		err    error
		want   v1.AuthStatus
		reason string
		hour   time.Duration
	}{
		{name: "unknown", err: context.DeadlineExceeded, want: v1.AuthUnknown},
		{name: "expired", err: fmt.Errorf("%s: %w", secret, &collect.AuthError{Source: secret, Expired: true}), want: v1.AuthRequired, reason: "expired", hour: 1},
		{name: "429", err: &collect.SourceUnavailable{Source: "codex-api", Reason: "HTTP 429", RetryAt: start.Add(time.Hour)}, want: v1.AuthRequired, reason: "expired", hour: 1},
		{name: "timeout", err: context.DeadlineExceeded, want: v1.AuthRequired, reason: "expired", hour: 1},
		{name: "repeated denial", err: &collect.AuthError{MissingScope: true}, want: v1.AuthRequired, reason: "expired", hour: 1},
		{name: "recovered", want: v1.AuthOK, hour: 5},
		{name: "still ok", want: v1.AuthOK, hour: 5},
		{name: "missing scope", err: &collect.AuthError{MissingScope: true}, want: v1.AuthRequired, reason: "missing_scope", hour: 7},
		{name: "ok again", want: v1.AuthOK, hour: 8},
		{name: "invalid token", err: &collect.AuthError{}, want: v1.AuthRequired, reason: "invalid_token", hour: 9},
	} {
		t.Run(step.name, func(t *testing.T) {
			db, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			resolveQuota := collect.SourceFunc(func(context.Context) (model.Sample, error) {
				return collect.ParseCodexAPI(usage, credits, start)
			})
			resolver := collect.Resolver{CodexLocal: resolveQuota, CodexAPI: collect.SourceFunc(func(ctx context.Context) (model.Sample, error) {
				if step.err != nil {
					return model.Sample{}, step.err
				}
				return resolveQuota.Collect(ctx)
			})}
			result := resolver.Resolve(ctx, account)
			event, err := observeAuth(ctx, db, account.ID, result, start)
			if err != nil {
				t.Fatal(err)
			}
			s := server.New(db, func(context.Context) ([]server.AccountPlan, error) {
				ap := server.BuildAccountPlan(start, time.Local, server.PlanInput{
					Account: account, Auth: event, Warnings: result.Warnings,
				})
				return []server.AccountPlan{ap}, nil
			}, server.Options{Now: func() time.Time { return start }})
			resp := httptest.NewRecorder()
			s.Handler().ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:12345/v1/accounts", nil))
			for _, text := range []string{"secret-token", "Claude Code-credentials-example", "raw-provider-error"} {
				if strings.Contains(resp.Body.String(), text) || strings.Contains(strings.Join(result.Warnings, " "), text) {
					t.Fatalf("auth diagnostics expose %q", text)
				}
			}
			got := decodeV1Accounts(t, resp)[0]
			if got.AuthStatus != step.want {
				t.Fatalf("auth status = %s, want %s", got.AuthStatus, step.want)
			}
			if step.want == v1.AuthUnknown {
				if got.Auth != nil || !strings.Contains(resp.Body.String(), `"auth":null`) {
					t.Fatalf("unknown auth = %s", resp.Body)
				}
			} else if wantSince := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC).Add(step.hour * time.Hour); got.Auth == nil ||
				got.Auth.Status != step.want || got.Auth.Since == nil || !got.Auth.Since.Equal(wantSince) ||
				!got.Auth.ObservedAt.Equal(wantSince) || got.Auth.Reason != step.reason || got.Auth.Source != "codex-api" ||
				got.Auth.Confidence != v1.ConfidenceConfirmed {
				t.Fatalf("auth = %s, want %s since %s", resp.Body, step.reason, wantSince)
			}
		})
		start = start.Add(time.Hour)
	}
}

func TestClaudeKeychainAuthTransitions(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC)
	account := model.Account{ID: "test-claude", Provider: model.Claude, ConfigDir: "/test/Claude Profile"}
	db, err := store.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	usage := string(v1Fixture(t, "claude-api-real.json"))
	const valid = `{"claudeAiOauth":{"accessToken":"synthetic-access","scopes":["user:profile"]}}`
	for i, step := range []struct {
		name, credentials, reason string
		readErr                   error
		status                    v1.AuthStatus
		hour                      int
		apiCalls                  int
	}{
		{name: "signed in", credentials: valid, status: v1.AuthOK, apiCalls: 1},
		{name: "Keychain denied", readErr: errors.New("private Keychain diagnostic"), status: v1.AuthOK},
		{name: "empty access token", credentials: `{"claudeAiOauth":{"accessToken":""}}`, status: v1.AuthRequired, reason: "invalid_token", hour: 2},
		{name: "recovered", credentials: valid, status: v1.AuthOK, hour: 3, apiCalls: 1},
		{name: "corrupt JSON", credentials: `{"claudeAiOauth":`, status: v1.AuthRequired, reason: "invalid_token", hour: 4},
		{name: "signed in again", credentials: valid, status: v1.AuthOK, hour: 5, apiCalls: 1},
	} {
		t.Run(step.name, func(t *testing.T) {
			at := start.Add(time.Duration(i) * time.Hour)
			calls := 0
			resolver := collect.Resolver{ClaudeAPI: collect.ClaudeAPI{
				Now: func() time.Time { return at }, Enabled: true, AccountID: account.ID, ConfigDir: account.ConfigDir,
				Credentials: func(context.Context) ([]byte, error) { return []byte(step.credentials), step.readErr },
				Version:     func(context.Context) (string, error) { return "2.1.334", nil },
				Client: &http.Client{Transport: authRoundTripper(func(req *http.Request) (*http.Response, error) {
					calls++
					if req.Method != http.MethodGet {
						t.Errorf("unexpected method %s", req.Method)
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(usage))}, nil
				})},
			}}
			result := resolver.Resolve(ctx, account)
			if calls != step.apiCalls {
				t.Fatalf("provider calls = %d, want %d", calls, step.apiCalls)
			}
			isRequired := step.status == v1.AuthRequired
			if (result.AuthError != nil) != isRequired {
				t.Fatalf("unexpected authentication result: %v", result.AuthError)
			}
			const login = "CLAUDE_CONFIG_DIR='/test/Claude Profile' claude auth login"
			warnings := strings.Join(result.Warnings, "\n")
			if isRequired && !strings.Contains(warnings, login) {
				t.Fatalf("missing resolved login command: %s", warnings)
			}
			if step.readErr != nil && (!strings.Contains(warnings, "Keychain credentials unavailable") ||
				strings.Contains(warnings, step.readErr.Error())) {
				t.Fatalf("unexpected Keychain diagnostic: %s", warnings)
			}
			event, err := observeAuth(ctx, db, account.ID, result, at)
			if err != nil {
				t.Fatal(err)
			}
			s := server.New(db, func(context.Context) ([]server.AccountPlan, error) {
				return []server.AccountPlan{server.BuildAccountPlan(at, time.UTC, server.PlanInput{
					Account: account, Auth: event, Warnings: result.Warnings,
				})}, nil
			}, server.Options{Now: func() time.Time { return at }})
			resp := httptest.NewRecorder()
			s.Handler().ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8742/v1/accounts", nil))
			got := decodeV1Accounts(t, resp)[0]
			wantAt := start.Add(time.Duration(step.hour) * time.Hour)
			if got.AuthStatus != step.status || got.Auth == nil || got.Auth.Reason != step.reason ||
				!got.Auth.ObservedAt.Equal(wantAt) || got.Auth.Source != "claude-api" {
				t.Fatalf("auth = %s, want %s/%s at %s", resp.Body, step.status, step.reason, wantAt)
			}
			resp = httptest.NewRecorder()
			s.Handler().ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8742/api/plan", nil))
			var view struct {
				Accounts []struct {
					AuthRequired bool     `json:"auth_required"`
					Warnings     []string `json:"warnings"`
				} `json:"accounts"`
			}
			if err := json.Unmarshal(resp.Body.Bytes(), &view); err != nil || len(view.Accounts) != 1 {
				t.Fatalf("unexpected web plan: %s (%v)", resp.Body, err)
			}
			if ap := view.Accounts[0]; ap.AuthRequired != isRequired ||
				isRequired && !strings.Contains(strings.Join(ap.Warnings, "\n"), login) {
				t.Fatalf("unexpected web auth state: %+v", ap)
			}
		})
	}
}

type authRoundTripper func(*http.Request) (*http.Response, error)

func (f authRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
