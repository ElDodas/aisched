package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConsumptionMigrationFromPopulatedV4(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if _, err := legacy.Exec(strings.Join(migrations[:4], "\n") + "PRAGMA user_version=4;"); err != nil {
		t.Fatal(err)
	}
	db := &Store{db: legacy}
	original := sample()
	if added, err := db.Append(ctx, original); err != nil || !added {
		t.Fatalf("seed v4: inserted = %v, error = %v", added, err)
	}
	clock := func() time.Time { return original.CapturedAt }
	held, err := db.HoldReservation(ctx, Reservation{AccountID: original.AccountID, Points: 4, Payload: "{}"},
		clock, func(now time.Time, _ float64) (time.Time, error) { return now.Add(time.Hour), nil })
	if err != nil || held.ID == "" {
		t.Fatalf("seed reservation: %+v (%v)", held, err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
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
		"SELECT COUNT(*) FROM reservation_events WHERE event='held' AND points=4",
	} {
		var count int
		if err := db.db.QueryRow(query).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s: count = %d (%v)", query, count, err)
		}
	}

	event := ConsumptionEvent{AccountID: original.AccountID, ClientEventID: "event", ReservationID: &held.ID, Payload: "{}"}
	for _, test := range []struct {
		table, when string
	}{
		{"consumption_events", ""},
		{"reservation_events", " WHEN NEW.event='consumed'"},
	} {
		if _, err := db.db.Exec("CREATE TRIGGER reject_event BEFORE INSERT ON " + test.table + test.when +
			" BEGIN SELECT RAISE(ABORT,'forced failure'); END"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.RecordConsumption(ctx, event, clock); err == nil || !strings.Contains(err.Error(), "forced failure") {
			t.Fatalf("%s: expected injected failure, got %v", test.table, err)
		}
		active, err := db.ActiveReservations(ctx, event.AccountID, clock())
		if err != nil || len(active) != 1 || active[0].ID != held.ID {
			t.Fatalf("%s: active reservations = %+v (%v)", test.table, active, err)
		}
		records, err := db.Consumption(ctx, event.AccountID, nil, nil, 100)
		if err != nil || len(records) != 0 {
			t.Fatalf("%s: consumption = %+v (%v)", test.table, records, err)
		}
		if _, err := db.db.Exec("DROP TRIGGER reject_event"); err != nil {
			t.Fatal(err)
		}
	}
	if _, added, err := db.RecordConsumption(ctx, event, clock); err != nil || !added {
		t.Fatalf("retry: inserted = %v, error = %v", added, err)
	}
	for _, query := range []string{
		"UPDATE samples SET source='x'", "DELETE FROM samples",
		"UPDATE windows SET kind='weekly'", "DELETE FROM windows",
		"UPDATE reset_credits SET status='redeemed'", "DELETE FROM reset_credits",
		"UPDATE reservation_events SET points=1", "DELETE FROM reservation_events",
		"UPDATE consumption_events SET points=1", "DELETE FROM consumption_events",
	} {
		if _, err := db.db.Exec(query); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Fatalf("%s: expected append-only trigger, got %v", query, err)
		}
	}
}
