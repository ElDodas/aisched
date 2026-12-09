package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
)

func TestPlanMonthSharedByTerminalAndWeb(t *testing.T) {
	now := time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)
	st := plan.State{Now: now, WeeklyStarted: true, WeeklyUsed: 20, WeeklyReset: now.Add(72 * time.Hour)}
	account := model.Account{ID: model.PersonalCodex, Provider: model.Codex}
	report := plan.Analyze(st, plan.Defaults(account.Provider, time.UTC))
	plans := []server.AccountPlan{{Account: account, Report: &report}}
	var cli bytes.Buffer
	writePlan(&cli, plans)
	s := server.New(nil, func(context.Context) ([]server.AccountPlan, error) { return plans, nil },
		server.Options{Now: func() time.Time { return now }})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://localhost:8742/api/plan", nil))
	var api struct {
		Accounts []server.AccountPlan `json:"accounts"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &api) != nil ||
		len(api.Accounts) != 1 || api.Accounts[0].Report == nil || api.Accounts[0].Report.Month == nil {
		t.Fatalf("unexpected plan response: %d %s", w.Code, w.Body.String())
	}
	weeks := api.Accounts[0].Report.Month.Weeks
	if len(weeks) != 4 || strings.Count(cli.String(), "pts planificados") != 4 ||
		strings.Contains(w.Body.String(), `"available":`) {
		t.Fatalf("unexpected monthly summaries: %s / %+v", cli.String(), weeks)
	}
	start := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	for i, label := range []string{"07/12–13/12", "14/12–20/12", "21/12–27/12", "28/12–03/01"} {
		week := weeks[i]
		if !week.From.Equal(start.AddDate(0, 0, 7*i)) || !week.To.Equal(start.AddDate(0, 0, 7*(i+1))) ||
			!strings.Contains(cli.String(), label) {
			t.Fatalf("unexpected dates for week %d: %+v, terminal: %s", i+1, week, cli.String())
		}
	}
}

func TestLoopbackOnly(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:8742", "localhost:8742", "[::1]:8742"} {
		if err := loopbackOnly(ok); err != nil {
			t.Fatalf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:8742", ":8742", "192.168.1.10:8742", "example.com:8742", "8742"} {
		if err := loopbackOnly(bad); err == nil {
			t.Fatalf("%s accepted: account data would leave the machine", bad)
		}
	}
}

func TestServeRejectsUnsafeStartup(t *testing.T) {
	for _, tt := range []struct {
		name string
		addr string
		host string
		want string
	}{
		{"non-loopback address", "0.0.0.0:8742", "mac.example.ts.net:8742", `refusing to listen on "0.0.0.0"`},
		{"invalid allowed host", "127.0.0.1:8742", "mac.example.ts.net", `invalid serve_allowed_hosts entry "mac.example.ts.net"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(`serve_allowed_hosts = ["`+tt.host+`"]`), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("AISCHED_CONFIG", path)
			cmd := newCommand(time.Now)
			cmd.SetArgs([]string{"serve", "--addr", tt.addr})
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("serve error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestServeRetriesBusyPort(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("loopback bind unavailable: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	addr := busy.Addr().String()
	want := []time.Duration{1, 2, 4}
	var messages bytes.Buffer
	attempts := 0
	listener, err := listenWithBackoff(func() (net.Listener, error) {
		return net.Listen("tcp", addr)
	}, &messages, func(delay time.Duration) {
		if attempts >= len(want) || delay != want[attempts]*time.Second {
			t.Fatalf("unexpected retry %d after %s", attempts+1, delay)
		}
		attempts++
		if attempts == len(want) {
			if err := busy.Close(); err != nil {
				t.Fatal(err)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if attempts != len(want) || strings.Count(messages.String(), "\n") != len(want) {
		t.Fatalf("got %d waits and these logs: %s", attempts, messages.String())
	}

	server := &http.Server{Handler: server.New(nil, nil, server.Options{Web: web}).Handler()}
	defer server.Close()
	go server.Serve(listener)
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get("http://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("server after releasing port: status = %d", response.StatusCode)
	}
}

func TestServeBackoffCapsAtOneMinute(t *testing.T) {
	want := []time.Duration{1, 2, 4, 8, 16, 32, 60, 60}
	var messages bytes.Buffer
	attempts, waits := 0, 0
	fatal := errors.New("other listen failure")
	_, err := listenWithBackoff(func() (net.Listener, error) {
		attempts++
		if attempts > len(want) {
			return nil, fatal
		}
		return nil, fmt.Errorf("listen: %w", syscall.EADDRINUSE)
	}, &messages, func(delay time.Duration) {
		if waits >= len(want) || delay != want[waits]*time.Second {
			t.Fatalf("unexpected wait %d of %s", waits+1, delay)
		}
		waits++
	})
	if !errors.Is(err, fatal) || attempts != len(want)+1 || waits != len(want) ||
		strings.Count(messages.String(), "\n") != len(want) {
		t.Fatalf("err = %v, attempts = %d, waits = %d, log = %q", err, attempts, waits, messages.String())
	}
}

func TestServeDoesNotRetryOtherListenErrors(t *testing.T) {
	var messages bytes.Buffer
	_, err := listenWithBackoff(func() (net.Listener, error) {
		return net.Listen("tcp", "127.0.0.1:65536")
	}, &messages, func(delay time.Duration) {
		t.Fatalf("unexpected retry after %s", delay)
	})
	if err == nil || messages.Len() != 0 {
		t.Fatalf("listen error = %v, retry log = %q", err, messages.String())
	}
}
