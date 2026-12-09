package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuthMigrationFromPopulatedV5(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "auth.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if _, err := legacy.Exec(strings.Join(migrations[:5], "\n") + "PRAGMA user_version=5;"); err != nil {
		t.Fatal(err)
	}
	db := &Store{db: legacy}
	original := sample()
	now := original.CapturedAt
	clock := func() time.Time { return now }
	if added, err := db.Append(ctx, original); err != nil || !added {
		t.Fatal(added, err)
	}
	if _, err := db.HoldReservation(ctx, Reservation{AccountID: original.AccountID, Points: 4, Payload: "{}"},
		clock, func(now time.Time, _ float64) (time.Time, error) { return now.Add(time.Hour), nil }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.RecordConsumption(ctx, ConsumptionEvent{AccountID: original.AccountID, ClientEventID: "event", Payload: "{}"}, clock); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertScalar := func(query string, want int) {
		t.Helper()
		var got int
		if err := db.db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Fatalf("%s = %d (%v), want %d", query, got, err, want)
		}
	}
	assertScalar("PRAGMA user_version", 6)
	assertScalar("SELECT count(*) FROM auth_events", 0)
	account := original.AccountID
	event := AuthEvent{Status: AuthRequired, Reason: AuthExpired, Source: "codex-api", ObservedAt: now}
	if err := db.RecordAuth(ctx, account, event, now); err != nil {
		t.Fatal(err)
	}
	event.ObservedAt = now.Add(time.Minute)
	if err := db.RecordAuth(ctx, account, event, event.ObservedAt); err != nil {
		t.Fatal(err)
	}
	assertScalar("SELECT count(*) FROM auth_events", 1)
	if current, err := db.LatestAuth(ctx, account); err != nil || current == nil || !current.ObservedAt.Equal(now) {
		t.Fatalf("auth state = %+v (%v)", current, err)
	}
	for _, table := range []string{"samples", "windows", "reset_credits", "reservation_events", "consumption_events", "auth_events"} {
		assertScalar("SELECT count(*) FROM "+table, 1)
		for _, sql := range []string{"UPDATE " + table + " SET rowid=rowid", "DELETE FROM " + table} {
			if _, err := db.db.Exec(sql); err == nil || !strings.Contains(err.Error(), "append-only") {
				t.Fatalf("%s: %v", sql, err)
			}
		}
	}
	for _, values := range []string{"'unknown',''", "'required',''", "'required','raw error'", "'ok','expired'"} {
		if _, err := db.db.Exec("INSERT INTO auth_events(account_id,status,reason,source,observed_at,created_at) VALUES('account'," + values + ",'codex-api',1,1)"); err == nil {
			t.Fatalf("accepted invalid auth state %s", values)
		}
	}
}
