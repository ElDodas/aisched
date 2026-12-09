package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReservationMigrationFromPopulatedV3(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if _, err := legacy.Exec(strings.Join(migrations[:3], "\n") + "PRAGMA user_version=3;"); err != nil {
		t.Fatal(err)
	}
	original := sample()
	if added, err := (&Store{db: legacy}).Append(ctx, original); err != nil || !added {
		t.Fatalf("seed v3: inserted = %v, error = %v", added, err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != Version {
		t.Fatalf("schema version = %d (%v)", version, err)
	}
	for _, query := range []string{
		"SELECT COUNT(*) FROM samples WHERE source='fixture'",
		"SELECT COUNT(*) FROM windows WHERE kind='session'",
		"SELECT COUNT(*) FROM reset_credits WHERE id='credit'",
	} {
		var count int
		if err := db.db.QueryRow(query).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s: count = %d (%v)", query, count, err)
		}
	}

	held, err := db.HoldReservation(ctx, Reservation{AccountID: original.AccountID, Points: 4, Payload: "{}"},
		func() time.Time { return original.CapturedAt },
		func(now time.Time, points float64) (time.Time, error) { return now.Add(time.Hour), nil })
	if err != nil || held.ID == "" {
		t.Fatalf("hold: %+v (%v)", held, err)
	}
	for _, query := range []string{
		"UPDATE samples SET source='x'", "DELETE FROM samples",
		"UPDATE windows SET kind='weekly'", "DELETE FROM windows",
		"UPDATE reset_credits SET status='redeemed'", "DELETE FROM reset_credits",
		"UPDATE reservation_events SET points=1", "DELETE FROM reservation_events",
	} {
		if _, err := db.db.Exec(query); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Fatalf("%s: expected append-only trigger, got %v", query, err)
		}
	}
}

func TestReservationPoolConnections(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "history?pool#test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.db.SetMaxOpenConns(3)

	func() {
		// Mantener conexiones ocupadas obliga al pool a aplicar el DSN a conexiones nuevas.
		for range 2 {
			conn, err := db.db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			for pragma, want := range map[string]int{"busy_timeout": 5000, "foreign_keys": 1} {
				var got int
				if err := conn.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
					t.Fatalf("%s = %d (%v), want %d", pragma, got, err, want)
				}
			}
		}
	}()

	now := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	results := make(chan Reservation, 2)
	errs := make(chan error, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			held, err := db.HoldReservation(ctx, Reservation{AccountID: "account", Points: 4, Payload: "{}"},
				func() time.Time { return now }, func(now time.Time, points float64) (time.Time, error) {
					if points > 0 {
						return time.Time{}, nil
					}
					return now.Add(time.Hour), nil
				})
			results <- held
			errs <- err
		}()
	}
	close(start)
	count := 0
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
		if held := <-results; held.ID != "" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("active reservations = %d, want 1", count)
	}
}
