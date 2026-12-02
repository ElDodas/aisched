// Package store conserva muestras y observaciones de reinicios sin sobrescribirlas.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eldodas/aisched/internal/model"
	_ "modernc.org/sqlite"
)
const Version = 2
var migrations = []string{
	`CREATE TABLE samples (id INTEGER PRIMARY KEY, provider TEXT NOT NULL, source TEXT NOT NULL, captured_at INTEGER NOT NULL, payload TEXT NOT NULL, UNIQUE(provider,source,captured_at));
 CREATE TABLE windows (sample_id INTEGER NOT NULL REFERENCES samples(id), kind TEXT NOT NULL, scope TEXT NOT NULL, payload TEXT NOT NULL, PRIMARY KEY(sample_id,kind,scope));
 CREATE TABLE reset_credits (sample_id INTEGER NOT NULL REFERENCES samples(id), provider TEXT NOT NULL, id TEXT NOT NULL, status TEXT NOT NULL, payload TEXT NOT NULL, PRIMARY KEY(sample_id,id));`,
	`CREATE INDEX samples_latest ON samples(provider,captured_at DESC);
 CREATE INDEX resets_by_id ON reset_credits(provider,id,sample_id);
 CREATE TRIGGER samples_no_update BEFORE UPDATE ON samples BEGIN SELECT RAISE(ABORT,'append-only'); END;
 CREATE TRIGGER samples_no_delete BEFORE DELETE ON samples BEGIN SELECT RAISE(ABORT,'append-only'); END;
 CREATE TRIGGER windows_no_update BEFORE UPDATE ON windows BEGIN SELECT RAISE(ABORT,'append-only'); END;
 CREATE TRIGGER windows_no_delete BEFORE DELETE ON windows BEGIN SELECT RAISE(ABORT,'append-only'); END;
 CREATE TRIGGER resets_no_update BEFORE UPDATE ON reset_credits BEGIN SELECT RAISE(ABORT,'append-only'); END;
 CREATE TRIGGER resets_no_delete BEFORE DELETE ON reset_credits BEGIN SELECT RAISE(ABORT,'append-only'); END;`,
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, fmt.Errorf("create data directory: check AISCHED_DB permissions")
		}
		f, e := os.OpenFile(path, os.O_CREATE | os.O_RDWR, 0600)
		if e != nil {
			return nil, fmt.Errorf("open database: check AISCHED_DB permissions")
		}
		_ = f.Close()
	}
	db, err := sql.Open("sqlite", path)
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
	if _, e := s.db.Exec("PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000;"); e != nil {
		return e
	}
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var v int
	if e = tx.QueryRow("PRAGMA user_version").Scan(&v); e != nil {
		return e
	}
	if v > Version {
		return fmt.Errorf("database schema newer than aisched; update aisched")
	}
	for v < Version {
		if _, e = tx.Exec(migrations[v]); e != nil {
			return fmt.Errorf("database migration %d failed: %w", v + 1, e)
		}
		v++
		if _, e = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", v)); e != nil {
			return e
		}
	}
	return tx.Commit()
}

func (s *Store) Append(ctx context.Context, sample model.Sample) (bool, error) {
	if err := sample.Validate(); err != nil {
		return false, err
	}
	b, e := json.Marshal(sample)
	if e != nil {
		return false, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	r, e := tx.ExecContext(ctx, "INSERT INTO samples(provider,source,captured_at,payload) VALUES(?,?,?,?) ON CONFLICT(provider,source,captured_at) DO NOTHING", sample.Provider, sample.Source, sample.CapturedAt.UnixNano(), string(b))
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
		if _, e = tx.ExecContext(ctx, "INSERT INTO windows(sample_id,kind,scope,payload) VALUES(?,?,?,?)", id, w.Kind, w.Scope, string(b)); e != nil {
			return false, e
		}
	}
	for _, r := range sample.ResetCredits {
		b, e = json.Marshal(r)
		if e != nil {
			return false, e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO reset_credits(sample_id,provider,id,status,payload) VALUES(?,?,?,?,?)", id, sample.Provider, r.ID, r.Status, string(b)); e != nil {
			return false, e
		}
	}
	return true, tx.Commit()
}

func (s *Store) History(ctx context.Context, p model.Provider, since time.Time) ([]model.Sample, error) {
	cutoff := since.UnixNano()
	if since.IsZero() {
		cutoff = -1 << 63
	}
	rows, e := s.db.QueryContext(ctx, "SELECT payload FROM samples WHERE provider=? AND captured_at>=? ORDER BY captured_at,id", p, cutoff)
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
		out = append(out, sample)
	}
	return out, rows.Err()
}

func (s *Store) Latest(ctx context.Context, p model.Provider) (model.Sample, error) {
	var b string
	e := s.db.QueryRowContext(ctx, "SELECT payload FROM samples WHERE provider=? AND EXISTS (SELECT 1 FROM windows WHERE sample_id=samples.id) ORDER BY captured_at DESC,id DESC LIMIT 1", p).Scan(&b)
	if e != nil {
		return model.Sample{}, e
	}
	var sample model.Sample
	e = json.Unmarshal([]byte(b), &sample)
	return sample, e
}
// ResetHistory busca por identidad; la desaparición de un inventario no cambia el estado.

func (s *Store) ResetHistory(ctx context.Context, p model.Provider, id string) ([]model.ResetCredit, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT r.payload FROM reset_credits r JOIN samples s ON s.id=r.sample_id WHERE r.provider=? AND r.id=? ORDER BY s.captured_at,s.id", p, id)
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
		out = append(out, r)
	}
	return out, rows.Err()
}

// LatestInventory conserva la procedencia de la última observación del inventario.

func (s *Store) LatestInventory(ctx context.Context, p model.Provider) (model.Sample, error) {
	var b string
	e := s.db.QueryRowContext(ctx, "SELECT payload FROM samples WHERE provider=? AND json_extract(payload,'$.inventory_known')=1 ORDER BY captured_at DESC,id DESC LIMIT 1", p).Scan(&b)
	if e != nil {
		return model.Sample{}, e
	}
	var sample model.Sample
	e = json.Unmarshal([]byte(b), &sample)
	return sample, e
}
