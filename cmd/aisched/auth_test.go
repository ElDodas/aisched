package main

import (
	"context"
	"fmt"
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
