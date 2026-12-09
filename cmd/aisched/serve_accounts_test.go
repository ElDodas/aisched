package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/model"
)

func TestV1UsesEffectiveAccountsWithoutFactory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snapshot.json")
	data := v1Fixture(t, "claude-snapshot.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	sample, err := collect.ParseClaudeSnapshot(data, time.Time{}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DB: filepath.Join(dir, "sched.db"), Snapshot: path, Sessions: filepath.Join(dir, "sessions"), Freshness: time.Hour}
	now := func() time.Time { return sample.CapturedAt.Add(time.Minute) }
	handler, db, err := newServeHandler(cfg, now, time.Minute, options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8742/v1/accounts", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	accounts := decodeV1Accounts(t, w)
	auth := map[string]v1.AuthStatus{}
	for _, a := range accounts {
		auth[a.ID] = a.AuthStatus
	}
	if len(accounts) != 2 || auth[model.PersonalClaude] != v1.AuthOK || auth[model.PersonalCodex] != v1.AuthUnknown {
		t.Fatalf("unexpected effective accounts: %+v", accounts)
	}
}

func decodeV1Accounts(t *testing.T, w *httptest.ResponseRecorder) []v1.Account {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	var accounts []v1.Account
	if err := json.Unmarshal(w.Body.Bytes(), &accounts); err != nil {
		t.Fatal(err)
	}
	return accounts
}
