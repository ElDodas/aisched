package store

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestArchivePreservesChangesAndRows(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-30 * 24 * time.Hour)
	old := cutoff.Add(-time.Hour)
	path := filepath.Join(t.TempDir(), "history.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	for i := range 25 {
		s := sample()
		s.CapturedAt = old.Add(time.Duration(i) * time.Minute)
		if i >= 23 {
			s.CapturedAt = cutoff.Add(time.Duration(i-23) * time.Minute)
		}
		reset, used, started := old.Add(4*time.Hour), 20.0, true
		if i >= 4 {
			used = 0
		}
		if i >= 8 && i < 16 {
			started = false
		}
		if i >= 19 {
			reset = old.Add(5 * time.Hour)
		}
		s.Windows[0] = model.NewWindow(model.Session, "all", used, 5*time.Hour, reset, started)
		if i >= 12 {
			s.ResetCredits[0].Status = "redeemed"
		}
		s.SetAccount(s.AccountID)
		s.StampWindows()
		if added, err := db.Append(ctx, s); err != nil || !added {
			t.Fatalf("seed %d: %v (%v)", i, added, err)
		}
	}
	clock := func() time.Time { return now }
	hold, err := db.HoldReservation(ctx, Reservation{AccountID: model.PersonalCodex, Points: 4, Payload: "{}"},
		clock, func(now time.Time, _ float64) (time.Time, error) { return now.Add(time.Hour), nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.RecordConsumption(ctx, ConsumptionEvent{AccountID: model.PersonalCodex, ClientEventID: "event", Payload: "{}"}, clock); err != nil {
		t.Fatal(err)
	}

	result, err := Archive(ctx, path, now)
	moved := []int{2, 3, 6, 7, 10, 11, 14, 15, 18, 21, 22}
	if err != nil || result.Moved != len(moved) || !result.From.Equal(old.Add(time.Minute)) || !result.To.Equal(old.Add(21*time.Minute)) {
		t.Fatalf("archive result = %+v (%v)", result, err)
	}
	archivePath := filepath.Join(filepath.Dir(path), "history-archive.db")
	info, err := os.Stat(archivePath)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("archive permissions: %v (%v)", info, err)
	}
	archived, err := Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer archived.Close()

	for _, table := range []struct {
		name, key string
	}{
		{"samples", "id"}, {"windows", "sample_id"}, {"reset_credits", "sample_id"},
	} {
		readIDs := func(store *Store) []int {
			t.Helper()
			rows, err := store.db.Query("SELECT " + table.key + " FROM " + table.name + " ORDER BY " + table.key)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var ids []int
			for rows.Next() {
				var id int
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				ids = append(ids, id)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			return ids
		}
		got, kept := readIDs(archived), readIDs(db)
		var wantKept []int
		for id := 1; id <= 25; id++ {
			if !slices.Contains(moved, id) {
				wantKept = append(wantKept, id)
			}
		}
		if !reflect.DeepEqual(got, moved) || !reflect.DeepEqual(kept, wantKept) {
			t.Fatalf("%s: moved %v, kept %v", table.name, got, kept)
		}
	}
	active, err := db.ActiveReservations(ctx, model.PersonalCodex, now)
	if err != nil || len(active) != 1 || active[0].ID != hold.ID {
		t.Fatalf("reservations after archive: %+v (%v)", active, err)
	}
	records, err := db.Consumption(ctx, model.PersonalCodex, nil, nil, 100)
	if err != nil || len(records) != 1 {
		t.Fatalf("consumption after archive: %+v (%v)", records, err)
	}
	for _, database := range []*Store{db, archived} {
		conn, err := database.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		err = checkArchiveForeignKeys(ctx, conn, "main")
		conn.Close()
		if err != nil {
			t.Fatal(err)
		}
		var triggers, version int
		if err := database.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='trigger'").Scan(&triggers); err != nil || triggers != 12 {
			t.Fatalf("triggers = %d (%v)", triggers, err)
		}
		if err := database.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != Version {
			t.Fatalf("schema version = %d (%v)", version, err)
		}
		for _, table := range []string{"samples", "windows", "reset_credits"} {
			for _, statement := range []string{"DELETE FROM " + table, "UPDATE " + table + " SET payload='{}'"} {
				if _, err := database.db.Exec(statement); err == nil || !strings.Contains(err.Error(), "append-only") {
					t.Fatalf("%s: expected append-only, got %v", statement, err)
				}
			}
		}
	}
	again, err := Archive(ctx, path, now)
	if err != nil || again != (ArchiveResult{}) {
		t.Fatalf("repeated archive = %+v (%v)", again, err)
	}
}

func TestArchiveRollsBackOnForeignKeyViolation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for i := range 4 {
		s := sample()
		s.CapturedAt = now.Add(-31*24*time.Hour + time.Duration(i)*time.Minute)
		if _, err := db.Append(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.db.Exec("PRAGMA foreign_keys=OFF; INSERT INTO windows VALUES (999, ?, 'session', 'all', '{}')", model.PersonalCodex); err != nil {
		t.Fatal(err)
	}
	result, err := Archive(ctx, path, now)
	if result.Moved != 0 || err == nil || !strings.Contains(err.Error(), "foreign key violations") {
		t.Fatalf("expected integrity error, got %+v (%v)", result, err)
	}
	for file, want := range map[string]int{path: 4, filepath.Join(filepath.Dir(path), "history-archive.db"): 0} {
		other, err := Open(file)
		if err != nil {
			t.Fatal(err)
		}
		var count int
		err = other.db.QueryRow("SELECT count(*) FROM samples").Scan(&count)
		other.Close()
		if err != nil || count != want {
			t.Fatalf("count = %d, want %d (%v)", count, want, err)
		}
	}
}

func TestArchiveRebuildRejectsConcurrentDelete(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Append(ctx, sample()); err != nil {
		t.Fatal(err)
	}
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.db.Exec("PRAGMA busy_timeout=0"); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(filepath.Dir(path), "history-archive.db")
	archive, err := Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	archive.Close()
	conn, err := db.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF; BEGIN IMMEDIATE;"); err != nil {
		t.Fatal(err)
	}
	defer conn.ExecContext(ctx, "ROLLBACK")
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS archived", archivePath); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "CREATE TEMP TABLE archive_move (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	// Cada sentencia deja un punto de observación para otro escritor.
	beforeTriggers, _, _ := strings.Cut(rebuildArchivedHistory, appendOnlyTriggers)
	statements := append(strings.Split(beforeTriggers, ";"), appendOnlyTriggers)
	for index, statement := range statements {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			t.Fatalf("rebuild step %d: %v", index, err)
		}
		for _, table := range []string{"samples", "windows", "reset_credits"} {
			if _, err := writer.db.Exec("DELETE FROM " + table); err == nil ||
				!strings.Contains(err.Error(), "SQLITE_BUSY") && !strings.Contains(err.Error(), "append-only") {
				t.Fatalf("rebuild step %d: concurrent DELETE %s returned %v", index, table, err)
			}
		}
	}
}
