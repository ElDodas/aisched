package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func sample() model.Sample {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	s := model.Sample{Provider: model.Codex, Source: "fixture", CapturedAt: now, Confidence: model.Confirmed, Windows: []model.Window{model.NewWindow(model.Session, "all", 20, 5*time.Hour, now.Add(time.Hour), true)}, ResetCredits: []model.ResetCredit{{ID: "credit", Provider: model.Codex, Status: "available", GrantedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}}}
	s.SetAccount(model.PersonalCodex)
	return s
}

func TestMigrations(t *testing.T) {
	for _, previous := range []bool{false, true} {
		t.Run(map[bool]string{false: "empty", true: "version1"}[previous], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db.sqlite")
			if previous {
				db, e := sql.Open("sqlite", path)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = db.Exec(migrations[0] + "PRAGMA user_version=1;"); e != nil {
					t.Fatal(e)
				}
				db.Close()
			}
			s, e := Open(path)
			if e != nil {
				t.Fatal(e)
			}
			var version int
			if e = s.db.QueryRow("PRAGMA user_version").Scan(&version); e != nil || version != Version {
				t.Fatal(version, e)
			}
			s.Close()
			s, e = Open(path)
			if e != nil {
				t.Fatal(e)
			}
			s.Close()
		})
	}
}

func TestAppendOnlyAndIdentity(t *testing.T) {
	ctx := context.Background()
	s, e := Open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	first := sample()
	for i := 0; i < 2; i++ {
		added, e := s.Append(ctx, first)
		if e != nil || added != (i == 0) {
			t.Fatal(added, e)
		}
	}
	first.Windows[0].UsedPercent = 80
	stored, e := s.Latest(ctx, model.PersonalCodex)
	if e != nil || stored.Windows[0].UsedPercent != 20 {
		t.Fatal("mutable history", e)
	}
	for _, statement := range []string{"UPDATE samples SET source='x'", "DELETE FROM samples", "UPDATE windows SET kind='weekly'", "DELETE FROM windows", "UPDATE reset_credits SET status='redeemed'", "DELETE FROM reset_credits"} {
		if _, e = s.db.Exec(statement); e == nil {
			t.Fatalf("history mutation allowed: %s", statement)
		}
	}
	second := sample()
	second.CapturedAt = second.CapturedAt.Add(time.Minute)
	second.ResetCredits[0].Status = "redeemed"
	if _, e = s.Append(ctx, second); e != nil {
		t.Fatal(e)
	}
	history, e := s.History(ctx, model.PersonalCodex, time.Time{})
	if e != nil || len(history) != 2 {
		t.Fatal(len(history), e)
	}
	resets, e := s.ResetHistory(ctx, model.PersonalCodex, "credit")
	if e != nil || len(resets) != 2 || resets[0].Status != "available" || resets[1].Status != "redeemed" {
		t.Fatal(resets, e)
	}
	third := sample()
	third.CapturedAt = third.CapturedAt.Add(2 * time.Minute)
	third.ResetCredits = nil
	if _, e = s.Append(ctx, third); e != nil {
		t.Fatal(e)
	}
	resets, e = s.ResetHistory(ctx, model.PersonalCodex, "credit")
	if e != nil || len(resets) != 2 {
		t.Fatal("disappearance changed credit", e)
	}
	invalid := sample()
	invalid.Source = ""
	if _, e = s.Append(ctx, invalid); e == nil {
		t.Fatal("invalid persisted")
	}
}

func TestMigratePopulatedVersion2AndIsolateAccounts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	s := sample()
	payload := `{"provider":"codex","source":"fixture","confidence":"confirmed","captured_at":"2026-12-02T18:00:00Z","windows":[{"kind":"session","scope":"all","used_percent":20,"duration":18000000000000,"started":true}],"reset_credits":[{"provider":"codex","id":"credit","status":"available","granted_at":"2026-12-02T17:00:00Z","expires_at":"2026-12-02T19:00:00Z"}],"inventory_known":true}`
	claudePayload := strings.ReplaceAll(payload, "codex", "claude")
	if _, err := legacy.Exec(migrations[0] + migrations[1] + "PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	for i, provider := range []model.Provider{model.Codex, model.Claude} {
		body := []string{payload, claudePayload}[i]
		id := 100 + i
		if _, err := legacy.Exec("INSERT INTO samples VALUES(?,?,?,?,?)", id, provider, s.Source, s.CapturedAt.UnixNano(), body); err != nil {
			t.Fatal(err)
		}
		if _, err := legacy.Exec("INSERT INTO windows VALUES(?,?,?,?)", id, "session", "all", `{"kind":"session"}`); err != nil {
			t.Fatal(err)
		}
		if _, err := legacy.Exec("INSERT INTO reset_credits VALUES(?,?,?,?,?)", id, provider, "credit", "available", `{"id":"credit"}`); err != nil {
			t.Fatal(err)
		}
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, account := range []string{model.PersonalCodex, model.PersonalClaude} {
		latest, err := db.Latest(ctx, account)
		if err != nil || latest.Validate() != nil || latest.AccountID != account || latest.Windows[0].AccountID != account || latest.ResetCredits[0].AccountID != account {
			t.Fatalf("%s: %+v, %v", account, latest, err)
		}
		resets, err := db.ResetHistory(ctx, account, "credit")
		if err != nil || len(resets) != 1 || resets[0].AccountID != account {
			t.Fatalf("%s reset history: %+v, %v", account, resets, err)
		}
	}
	var migrated string
	if err := db.db.QueryRow("SELECT payload FROM samples WHERE id=100").Scan(&migrated); err != nil || migrated != payload {
		t.Fatal("original payload or sample ID changed", err)
	}
	if added, err := db.Append(ctx, s); err != nil || added {
		t.Fatalf("migration broke idempotency: %t, %v", added, err)
	}
	s.SetAccount("another-codex")
	s.Windows[0].UsedPercent = 90
	s.InventoryKnown = true
	s.Project = "project"
	if added, err := db.Append(ctx, s); err != nil || !added {
		t.Fatalf("same timestamp from another account: %t, %v", added, err)
	}
	history, err := db.History(ctx, s.AccountID, time.Time{})
	if err != nil || len(history) != 1 || history[0].Project != s.Project || history[0].Windows[0].UsedPercent != 90 {
		t.Fatalf("mixed history: %+v, %v", history, err)
	}
	inventory, err := db.LatestInventory(ctx, s.AccountID)
	if err != nil || inventory.AccountID != s.AccountID || inventory.ResetCredits[0].AccountID != s.AccountID {
		t.Fatalf("mixed inventory: %+v, %v", inventory, err)
	}
	if _, err := db.db.Exec("INSERT INTO windows VALUES(100, 'another-codex', 'weekly', 'all', '{}')"); err == nil {
		t.Fatal("window accepted for a different account than its sample")
	}
}
