package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func sample() model.Sample {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	return model.Sample{Provider: model.Codex, Source: "fixture", CapturedAt: now, Confidence: model.Confirmed, Windows: []model.Window{model.NewWindow(model.Session, "all", 20, 5 * time.Hour, now.Add(time.Hour), true)}, ResetCredits: []model.ResetCredit{{ID: "credit", Provider: model.Codex, Status: "available", GrantedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}}}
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
	for i := 0;i < 2;i++ {
		added, e := s.Append(ctx, first)
		if e != nil || added != (i == 0) {
			t.Fatal(added, e)
		}
	}
	first.Windows[0].UsedPercent = 80
	stored, e := s.Latest(ctx, model.Codex)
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
	history, e := s.History(ctx, model.Codex, time.Time{})
	if e != nil || len(history) != 2 {
		t.Fatal(len(history), e)
	}
	resets, e := s.ResetHistory(ctx, model.Codex, "credit")
	if e != nil || len(resets) != 2 || resets[0].Status != "available" || resets[1].Status != "redeemed" {
		t.Fatal(resets, e)
	}
	third := sample()
	third.CapturedAt = third.CapturedAt.Add(2 * time.Minute)
	third.ResetCredits = nil
	if _, e = s.Append(ctx, third); e != nil {
		t.Fatal(e)
	}
	resets, e = s.ResetHistory(ctx, model.Codex, "credit")
	if e != nil || len(resets) != 2 {
		t.Fatal("disappearance changed credit", e)
	}
	invalid := sample()
	invalid.Source = ""
	if _, e = s.Append(ctx, invalid); e == nil {
		t.Fatal("invalid persisted")
	}
}
