// Package store conserva muestras, observaciones de reinicios, reservas y consumo declarado sin sobrescribirlos.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/eldodas/aisched/internal/model"
	_ "modernc.org/sqlite"
)

const Version = 6

const appendOnlyTriggers = `
CREATE TRIGGER samples_no_update BEFORE UPDATE ON samples BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER samples_no_delete BEFORE DELETE ON samples BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER windows_no_update BEFORE UPDATE ON windows BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER windows_no_delete BEFORE DELETE ON windows BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER resets_no_update BEFORE UPDATE ON reset_credits BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER resets_no_delete BEFORE DELETE ON reset_credits BEGIN SELECT RAISE(ABORT,'append-only'); END;`

const historyReplacementTables = `CREATE TABLE samples_v3 (
		id INTEGER PRIMARY KEY, account_id TEXT NOT NULL CHECK(account_id <> ''),
		provider TEXT NOT NULL, source TEXT NOT NULL, captured_at INTEGER NOT NULL, payload TEXT NOT NULL,
		UNIQUE(account_id,source,captured_at), UNIQUE(id,account_id)
	);
	CREATE TABLE windows_v3 (
		sample_id INTEGER NOT NULL, account_id TEXT NOT NULL, kind TEXT NOT NULL, scope TEXT NOT NULL,
		payload TEXT NOT NULL, PRIMARY KEY(sample_id,kind,scope),
		FOREIGN KEY(sample_id,account_id) REFERENCES samples_v3(id,account_id)
	);
	CREATE TABLE reset_credits_v3 (
		sample_id INTEGER NOT NULL, account_id TEXT NOT NULL, provider TEXT NOT NULL, id TEXT NOT NULL,
		status TEXT NOT NULL, payload TEXT NOT NULL, PRIMARY KEY(sample_id,id),
		FOREIGN KEY(sample_id,account_id) REFERENCES samples_v3(id,account_id)
	);
	`

const historyIndexes = `CREATE INDEX samples_latest ON samples(account_id,captured_at DESC);
	CREATE INDEX resets_by_id ON reset_credits(account_id,id,sample_id);`

var migrations = []string{
	`CREATE TABLE samples (id INTEGER PRIMARY KEY, provider TEXT NOT NULL, source TEXT NOT NULL, captured_at INTEGER NOT NULL, payload TEXT NOT NULL, UNIQUE(provider,source,captured_at));
 CREATE TABLE windows (sample_id INTEGER NOT NULL REFERENCES samples(id), kind TEXT NOT NULL, scope TEXT NOT NULL, payload TEXT NOT NULL, PRIMARY KEY(sample_id,kind,scope));
 CREATE TABLE reset_credits (sample_id INTEGER NOT NULL REFERENCES samples(id), provider TEXT NOT NULL, id TEXT NOT NULL, status TEXT NOT NULL, payload TEXT NOT NULL, PRIMARY KEY(sample_id,id));`,
	`CREATE INDEX samples_latest ON samples(provider,captured_at DESC);
CREATE INDEX resets_by_id ON reset_credits(provider,id,sample_id);` + appendOnlyTriggers,
	// Conserva las claves y los payloads originales; el ID de cuenta se lee de la columna.
	historyReplacementTables + `
INSERT INTO samples_v3(id,account_id,provider,source,captured_at,payload)
		SELECT id, CASE provider WHEN 'claude' THEN '` + model.PersonalClaude + `'
			WHEN 'codex' THEN '` + model.PersonalCodex + `' END, provider,source,captured_at,payload FROM samples;
	INSERT INTO windows_v3(sample_id,account_id,kind,scope,payload)
		SELECT w.sample_id,s.account_id,w.kind,w.scope,w.payload FROM windows w LEFT JOIN samples_v3 s ON s.id=w.sample_id;
	INSERT INTO reset_credits_v3(sample_id,account_id,provider,id,status,payload)
		SELECT r.sample_id,s.account_id,r.provider,r.id,r.status,r.payload FROM reset_credits r LEFT JOIN samples_v3 s ON s.id=r.sample_id;
	DROP TABLE windows;
	DROP TABLE reset_credits;
	DROP TABLE samples;
	ALTER TABLE samples_v3 RENAME TO samples;
	ALTER TABLE windows_v3 RENAME TO windows;
	ALTER TABLE reset_credits_v3 RENAME TO reset_credits;
	` + historyIndexes + appendOnlyTriggers,
	`CREATE TABLE reservation_events (
  id INTEGER PRIMARY KEY,
  reservation_id TEXT NOT NULL,
  account_id TEXT NOT NULL CHECK(account_id <> ''),
  event TEXT NOT NULL CHECK(event IN ('held','released','consumed')),
  points REAL,
  expires_at INTEGER,
  created_at INTEGER NOT NULL,
  payload TEXT NOT NULL
);
CREATE INDEX reservation_events_by_id ON reservation_events(reservation_id, id);
CREATE INDEX reservation_events_by_account ON reservation_events(account_id, id);
CREATE TRIGGER reservations_no_update BEFORE UPDATE ON reservation_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER reservations_no_delete BEFORE DELETE ON reservation_events BEGIN SELECT RAISE(ABORT,'append-only'); END;`,
	`CREATE TABLE consumption_events (
		id INTEGER PRIMARY KEY,
		client_event_id TEXT NOT NULL,
		account_id TEXT NOT NULL CHECK(account_id <> ''),
		reservation_id TEXT,
		points REAL NOT NULL CHECK(points >= 0),
		project TEXT NOT NULL DEFAULT '',
		task TEXT NOT NULL DEFAULT '',
		model TEXT NOT NULL DEFAULT '',
		role TEXT NOT NULL DEFAULT '',
		started_at INTEGER,
		ended_at INTEGER,
		created_at INTEGER NOT NULL,
		payload TEXT NOT NULL,
		UNIQUE(account_id, client_event_id)
	);
	CREATE INDEX consumption_by_account ON consumption_events(account_id, created_at);
	CREATE TRIGGER consumption_no_update BEFORE UPDATE ON consumption_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
	CREATE TRIGGER consumption_no_delete BEFORE DELETE ON consumption_events BEGIN SELECT RAISE(ABORT,'append-only'); END;`,
	`CREATE TABLE auth_events (
    id INTEGER PRIMARY KEY,
    account_id TEXT NOT NULL CHECK(account_id <> ''),
    status TEXT NOT NULL CHECK(status IN ('ok','required')),
    reason TEXT NOT NULL DEFAULT '' CHECK(
        (status='ok' AND reason='') OR
        (status='required' AND reason IN ('expired','invalid_token','missing_scope'))
    ),
    source TEXT NOT NULL CHECK(source <> ''),
    observed_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX auth_events_by_account ON auth_events(account_id, id);
CREATE TRIGGER auth_no_update BEFORE UPDATE ON auth_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER auth_no_delete BEFORE DELETE ON auth_events BEGIN SELECT RAISE(ABORT,'append-only'); END;`,
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, fmt.Errorf("create data directory: check AISCHED_DB permissions")
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return nil, fmt.Errorf("open database: check AISCHED_DB permissions")
		}
		_ = f.Close()
	}
	dsn := url.URL{Scheme: "file", Opaque: ":memory:"}
	if path != ":memory:" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolve database path failed")
		}
		dsn.Opaque = ""
		dsn.Path = filepath.ToSlash(absolute)
	}
	dsn.RawQuery = url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(ON)"}}.Encode()
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open SQLite database failed")
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err = s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// El bloqueo se toma antes de consultar la versión para serializar aperturas concurrentes.
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(ctx, "ROLLBACK")
	var v int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > Version {
		return fmt.Errorf("database schema newer than aisched; update aisched")
	}
	for v < Version {
		if _, err := conn.ExecContext(ctx, migrations[v]); err != nil {
			return fmt.Errorf("database migration %d failed: %w", v+1, err)
		}
		v++
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", v)); err != nil {
			return err
		}
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}

func (s *Store) Append(ctx context.Context, sample model.Sample) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	added, err := appendSample(ctx, tx, sample)
	if err != nil || !added {
		return added, err
	}
	return true, tx.Commit()
}

// AppendObserved serializa la lectura del historial y el registro de los descartes.
func (s *Store) AppendObserved(ctx context.Context, accountID string, classify func([]model.Sample) []model.Sample) (int, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return 0, err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	history, err := readHistory(ctx, conn, accountID, time.Time{})
	if err != nil {
		return 0, err
	}
	inserted := 0
	for _, sample := range classify(history) {
		added, err := appendSample(ctx, conn, sample)
		if err != nil {
			return 0, err
		}
		if added {
			inserted++
		}
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return inserted, err
}

type sampleWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func appendSample(ctx context.Context, writer sampleWriter, sample model.Sample) (bool, error) {
	if err := sample.Validate(); err != nil {
		return false, err
	}
	b, e := json.Marshal(sample)
	if e != nil {
		return false, e
	}
	r, e := writer.ExecContext(ctx, "INSERT INTO samples(account_id,provider,source,captured_at,payload) VALUES(?,?,?,?,?) ON CONFLICT(account_id,source,captured_at) DO NOTHING", sample.AccountID, sample.Provider, sample.Source, sample.CapturedAt.UnixNano(), string(b))
	if e != nil {
		return false, e
	}
	n, e := r.RowsAffected()
	if e != nil {
		return false, e
	}
	if n == 0 {
		return false, nil
	}
	id, e := r.LastInsertId()
	if e != nil {
		return false, e
	}
	for _, w := range sample.Windows {
		b, e = json.Marshal(w)
		if e != nil {
			return false, e
		}
		if _, e = writer.ExecContext(ctx, "INSERT INTO windows(sample_id,account_id,kind,scope,payload) VALUES(?,?,?,?,?)", id, w.AccountID, w.Kind, w.Scope, string(b)); e != nil {
			return false, e
		}
	}
	for _, r := range sample.ResetCredits {
		b, e = json.Marshal(r)
		if e != nil {
			return false, e
		}
		if _, e = writer.ExecContext(ctx, "INSERT INTO reset_credits(sample_id,account_id,provider,id,status,payload) VALUES(?,?,?,?,?,?)", id, r.AccountID, sample.Provider, r.ID, r.Status, string(b)); e != nil {
			return false, e
		}
	}
	return true, nil
}

func (s *Store) History(ctx context.Context, accountID string, since time.Time) ([]model.Sample, error) {
	return readHistory(ctx, s.db, accountID, since)
}

type historyReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readHistory(ctx context.Context, reader historyReader, accountID string, since time.Time) ([]model.Sample, error) {
	cutoff := since.UnixNano()
	if since.IsZero() {
		cutoff = -1 << 63
	}
	rows, e := reader.QueryContext(ctx, "SELECT payload FROM samples WHERE account_id=? AND captured_at>=? ORDER BY captured_at,id", accountID, cutoff)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []model.Sample{}
	for rows.Next() {
		var b string
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		var sample model.Sample
		if e = json.Unmarshal([]byte(b), &sample); e != nil {
			return nil, e
		}
		sample.SetAccount(accountID)
		out = append(out, sample)
	}
	return out, rows.Err()
}

func (s *Store) Latest(ctx context.Context, accountID string) (model.Sample, error) {
	var b string
	e := s.db.QueryRowContext(ctx, "SELECT payload FROM samples WHERE account_id=? AND json_extract(payload,'$.discard_reason') IS NULL AND EXISTS (SELECT 1 FROM windows WHERE sample_id=samples.id) ORDER BY captured_at DESC,id DESC LIMIT 1", accountID).Scan(&b)
	if e != nil {
		return model.Sample{}, e
	}
	var sample model.Sample
	e = json.Unmarshal([]byte(b), &sample)
	sample.SetAccount(accountID)
	return sample, e
}

// ResetHistory busca por identidad; la desaparición de un inventario no cambia el estado.

func (s *Store) ResetHistory(ctx context.Context, accountID string, id string) ([]model.ResetCredit, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT r.payload FROM reset_credits r JOIN samples s ON s.id=r.sample_id WHERE r.account_id=? AND r.id=? ORDER BY s.captured_at,s.id", accountID, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []model.ResetCredit{}
	for rows.Next() {
		var b string
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		var r model.ResetCredit
		if e = json.Unmarshal([]byte(b), &r); e != nil {
			return nil, e
		}
		r.AccountID = accountID
		out = append(out, r)
	}
	return out, rows.Err()
}

// LatestInventory conserva la procedencia de la última observación del inventario.

func (s *Store) LatestInventory(ctx context.Context, accountID string) (model.Sample, error) {
	var b string
	e := s.db.QueryRowContext(ctx, "SELECT payload FROM samples WHERE account_id=? AND json_extract(payload,'$.inventory_known')=1 ORDER BY captured_at DESC,id DESC LIMIT 1", accountID).Scan(&b)
	if e != nil {
		return model.Sample{}, e
	}
	var sample model.Sample
	e = json.Unmarshal([]byte(b), &sample)
	sample.SetAccount(accountID)
	return sample, e
}

// WithStableHistory serializa la actualización de datos derivados del histórico con
// otros procesos que usan esta base. El lector solo es válido durante la llamada.
func (s *Store) WithStableHistory(ctx context.Context, use func(history func(string) ([]model.Sample, error)) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	return use(func(accountID string) ([]model.Sample, error) {
		return readHistory(ctx, conn, accountID, time.Time{})
	})
}
