package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrReservationNotActive = errors.New("reservation is not active for this account")

type ConsumptionEvent struct {
	ClientEventID, AccountID   string
	ReservationID              *string
	Points                     float64
	Project, Task, Model, Role string
	StartedAt, EndedAt         *time.Time
	Payload                    string
}

type ConsumptionRecord struct {
	ID        int64
	CreatedAt time.Time
	Payload   string
}

func (s *Store) RecordConsumption(ctx context.Context, event ConsumptionEvent, clock func() time.Time) (ConsumptionRecord, bool, error) {
	var record ConsumptionRecord
	var created bool
	err := s.writeReservation(ctx, func(conn *sql.Conn) error {
		var err error
		record, err = scanConsumption(conn.QueryRowContext(ctx, `
SELECT id, created_at, payload FROM consumption_events WHERE account_id = ? AND client_event_id = ?`,
			event.AccountID, event.ClientEventID))
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		now := clock().UTC()
		if event.ReservationID != nil {
			query, args := activeReservationQuery("1", event.AccountID, now)
			var active int
			err := conn.QueryRowContext(ctx, query+" AND held.reservation_id = ?", append(args, *event.ReservationID)...).Scan(&active)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrReservationNotActive
			}
			if err != nil {
				return err
			}
		}

		record, err = scanConsumption(conn.QueryRowContext(ctx, `INSERT INTO consumption_events
			(client_event_id, account_id, reservation_id, points, project, task, model, role, started_at, ended_at, created_at, payload)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id, created_at, payload`,
			event.ClientEventID, event.AccountID, event.ReservationID, event.Points, event.Project,
			event.Task, event.Model, event.Role, optionalUnixNano(event.StartedAt), optionalUnixNano(event.EndedAt),
			now.UnixNano(), event.Payload))
		if err != nil {
			return err
		}
		created = true
		if event.ReservationID == nil {
			return nil
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO reservation_events
			(reservation_id, account_id, event, created_at, payload)
			VALUES (?, ?, 'consumed', ?, '{}')`, *event.ReservationID, event.AccountID, now.UnixNano())
		return err
	})
	if err != nil {
		return ConsumptionRecord{}, false, err
	}
	return record, created, nil
}

func (s *Store) Consumption(ctx context.Context, account string, from, to *time.Time, limit int) ([]ConsumptionRecord, error) {
	query := "SELECT id, created_at, payload FROM consumption_events WHERE 1=1"
	var args []any
	if account != "" {
		query += " AND account_id = ?"
		args = append(args, account)
	}
	if from != nil {
		query += " AND created_at >= ?"
		args = append(args, from.UnixNano())
	}
	if to != nil {
		query += " AND created_at <= ?"
		args = append(args, to.UnixNano())
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY created_at DESC, id DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []ConsumptionRecord
	for rows.Next() {
		record, err := scanConsumption(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func scanConsumption(row interface{ Scan(...any) error }) (ConsumptionRecord, error) {
	var record ConsumptionRecord
	var createdAt int64
	err := row.Scan(&record.ID, &createdAt, &record.Payload)
	record.CreatedAt = time.Unix(0, createdAt).UTC()
	return record, err
}

func optionalUnixNano(at *time.Time) any {
	if at == nil {
		return nil
	}
	return at.UnixNano()
}
