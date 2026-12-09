package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type ArchiveResult struct {
	Moved int        `json:"moved"`
	From  *time.Time `json:"from"`
	To    *time.Time `json:"to"`
}

// Archive reconstruye el histórico en una conexión exclusiva del comando.
func Archive(ctx context.Context, path string, now time.Time) (ArchiveResult, error) {
	var result ArchiveResult
	if path == ":memory:" {
		return result, errors.New("archive requires a database file")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return result, errors.New("archive requires an existing database file")
	}
	db, err := Open(path)
	if err != nil {
		return result, errors.New("open main database for archive failed")
	}
	defer db.Close()

	archivePath := filepath.Join(filepath.Dir(path), "history-archive.db")
	if err := prepareArchiveFile(archivePath, info); err != nil {
		return result, err
	}
	archive, err := Open(archivePath)
	if err != nil {
		return result, errors.New("open history archive failed")
	}
	if err := archive.Close(); err != nil {
		return result, errors.New("close history archive failed")
	}

	conn, err := db.db.Conn(ctx)
	if err != nil {
		return result, errors.New("acquire archive connection failed")
	}
	defer conn.Close()
	// SQLite solo permite configurar foreign_keys antes de BEGIN.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return result, errors.New("prepare archive connection failed")
	}
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return result, errors.New("lock history for archive failed")
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS archived", archivePath); err != nil {
		return result, errors.New("attach history archive failed")
	}
	if err := checkArchiveJournals(ctx, conn); err != nil {
		return result, err
	}

	result, err = selectArchiveRows(ctx, conn, now.Add(-30*24*time.Hour))
	if err != nil {
		return ArchiveResult{}, fmt.Errorf("select history to archive: %w", err)
	}
	if result.Moved > 0 {
		if _, err := conn.ExecContext(ctx, rebuildArchivedHistory); err != nil {
			return ArchiveResult{}, errors.New("copy and rebuild history failed")
		}
	}
	for _, schema := range []string{"main", "archived"} {
		if err := checkArchiveForeignKeys(ctx, conn, schema); err != nil {
			return ArchiveResult{}, err
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return ArchiveResult{}, errors.New("commit history archive failed")
	}
	return result, nil
}

func prepareArchiveFile(path string, main os.FileInfo) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err == nil {
		defer file.Close()
		if err := file.Chmod(main.Mode().Perm()); err != nil {
			return errors.New("set history archive permissions failed")
		}
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || os.SameFile(info, main) {
		return errors.New("history archive must be a separate regular file")
	}
	if err := os.Chmod(path, main.Mode().Perm()); err != nil {
		return errors.New("set history archive permissions failed")
	}
	return nil
}

func checkArchiveJournals(ctx context.Context, conn *sql.Conn) error {
	// El superjournal de SQLite protege el COMMIT entre los dos ficheros.
	for _, schema := range []string{"main", "archived"} {
		var mode string
		var synchronous int
		if err := conn.QueryRowContext(ctx, "PRAGMA "+schema+".journal_mode").Scan(&mode); err != nil {
			return errors.New("read archive journal mode failed")
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA "+schema+".synchronous").Scan(&synchronous); err != nil {
			return errors.New("read archive synchronization mode failed")
		}
		switch mode {
		case "delete", "truncate", "persist":
			if synchronous >= 2 {
				continue
			}
		}
		return errors.New("archive requires an on-disk rollback journal and full synchronization for both databases")
	}
	return nil
}

func checkArchiveForeignKeys(ctx context.Context, conn *sql.Conn, schema string) error {
	rows, err := conn.QueryContext(ctx, "PRAGMA "+schema+".foreign_key_check")
	if err != nil {
		return fmt.Errorf("check %s foreign keys failed", schema)
	}
	defer rows.Close()
	if rows.Next() {
		return fmt.Errorf("%s foreign key violations; archive rolled back", schema)
	}
	if rows.Err() != nil {
		return fmt.Errorf("check %s foreign keys failed", schema)
	}
	return nil
}

var rebuildArchivedHistory = `
INSERT INTO archived.samples SELECT s.* FROM main.samples s JOIN archive_move m ON m.id=s.id;
INSERT INTO archived.windows SELECT w.* FROM main.windows w JOIN archive_move m ON m.id=w.sample_id;
INSERT INTO archived.reset_credits SELECT r.* FROM main.reset_credits r JOIN archive_move m ON m.id=r.sample_id;
` + strings.ReplaceAll(historyReplacementTables, "_v3", "_kept") + `
INSERT INTO samples_kept SELECT * FROM samples s WHERE NOT EXISTS (SELECT 1 FROM archive_move m WHERE m.id=s.id);
INSERT INTO windows_kept SELECT * FROM windows w WHERE NOT EXISTS (SELECT 1 FROM archive_move m WHERE m.id=w.sample_id);
INSERT INTO reset_credits_kept SELECT * FROM reset_credits r WHERE NOT EXISTS (SELECT 1 FROM archive_move m WHERE m.id=r.sample_id);
DROP TABLE main.windows;
DROP TABLE main.reset_credits;
DROP TABLE main.samples;
ALTER TABLE main.samples_kept RENAME TO samples;
ALTER TABLE main.windows_kept RENAME TO windows;
ALTER TABLE main.reset_credits_kept RENAME TO reset_credits;
` + historyIndexes + appendOnlyTriggers

func selectArchiveRows(ctx context.Context, conn *sql.Conn, cutoff time.Time) (ArchiveResult, error) {
	var result ArchiveResult
	if _, err := conn.ExecContext(ctx, "CREATE TEMP TABLE archive_move (id INTEGER PRIMARY KEY)"); err != nil {
		return result, errors.New("create archive selection failed")
	}
	// El mayor id de cada cuenta y hora conserva también el mayor rowid global,
	// aunque su fecha sea antigua. Así SQLite no reutiliza un id ya archivado.
	rows, err := conn.QueryContext(ctx, `
SELECT id, account_id, captured_at, payload,
  MAX(id) OVER (PARTITION BY account_id, captured_at / ?) = id
FROM main.samples WHERE captured_at < ? ORDER BY account_id, captured_at, id`, int64(time.Hour), cutoff.UnixNano())
	if err != nil {
		return result, errors.New("read archive candidates failed")
	}
	defer rows.Close()

	insert, err := conn.PrepareContext(ctx, "INSERT INTO archive_move(id) VALUES (?)")
	if err != nil {
		return result, errors.New("prepare archive selection failed")
	}
	defer insert.Close()

	var previous struct {
		id, capturedAt int64
		account        string
		state          archiveState
		keep           bool
	}
	for rows.Next() {
		var id, capturedAt int64
		var account, payload string
		var hourly bool
		if err := rows.Scan(&id, &account, &capturedAt, &payload, &hourly); err != nil {
			return result, errors.New("read archive candidate failed")
		}
		var sample model.Sample
		if err := json.Unmarshal([]byte(payload), &sample); err != nil {
			return result, errors.New("decode historical sample failed")
		}
		state := stateForArchive(sample, time.Unix(0, capturedAt))
		same := previous.account == account && reflect.DeepEqual(previous.state, state)
		// Conserva ambos lados de cada cambio y los extremos de cada tramo.
		if same && !previous.keep {
			if _, err := insert.ExecContext(ctx, previous.id); err != nil {
				return result, errors.New("mark archive candidate failed")
			}
			at := time.Unix(0, previous.capturedAt).UTC()
			if result.From == nil || at.Before(*result.From) {
				result.From = &at
			}
			if result.To == nil || at.After(*result.To) {
				result.To = &at
			}
			result.Moved++
		}
		previous.id, previous.capturedAt = id, capturedAt
		previous.account, previous.state, previous.keep = account, state, hourly || !same
	}
	if rows.Err() != nil {
		return result, errors.New("read archive candidates failed")
	}
	return result, nil
}

type archiveWindowKey struct {
	kind  model.WindowKind
	scope string
}

type archiveWindow struct {
	used                                       float64
	started, stale, matchesSample, beforeReset bool
	duration                                   time.Duration
	reset                                      time.Time
}

type archiveState struct {
	windows                        map[archiveWindowKey]archiveWindow
	credits                        map[string]model.ResetCredit
	available, applicable          *int
	inventoryKnown, stale, pending bool
	discardReason, source, plan    string
	confidence                     model.Confidence
}

func stateForArchive(sample model.Sample, capturedAt time.Time) archiveState {
	state := archiveState{
		windows:   make(map[archiveWindowKey]archiveWindow, len(sample.Windows)),
		credits:   make(map[string]model.ResetCredit, len(sample.ResetCredits)),
		available: sample.AvailableCount, applicable: sample.ApplicableAvailableCount,
		inventoryKnown: sample.InventoryKnown, stale: sample.Stale, pending: sample.PendingWeeklyReset,
		discardReason: sample.DiscardReason, source: sample.Source, plan: sample.Plan, confidence: sample.Confidence,
	}
	for _, w := range sample.Windows {
		reset, _ := w.ResetsAt()
		matchesSample := (w.Source == "" || w.Source == sample.Source) &&
			(w.CapturedAt.IsZero() || w.CapturedAt.Equal(sample.CapturedAt))
		state.windows[archiveWindowKey{w.Kind, w.Scope}] = archiveWindow{
			used: w.UsedPercent, started: w.Started, stale: w.Stale, duration: w.Duration,
			matchesSample: matchesSample, beforeReset: capturedAt.Before(reset), reset: reset.UTC(),
		}
	}
	for _, credit := range sample.ResetCredits {
		credit.Scope = slices.Clone(credit.Scope)
		slices.Sort(credit.Scope)
		state.credits[credit.ID] = credit
	}
	return state
}
