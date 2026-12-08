package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"time"
)

type Reservation struct {
	ID, AccountID string
	Points        float64
	ExpiresAt     time.Time
	State         string
	Payload       string
}

type HeldCapacity struct {
	Points float64
	Count  int
}

const activeReservationFilter = ` FROM reservation_events AS held
WHERE held.event = 'held' AND held.expires_at > ?
AND NOT EXISTS (
  SELECT 1 FROM reservation_events AS terminal
  WHERE terminal.reservation_id = held.reservation_id AND terminal.id > held.id
  AND terminal.event IN ('released', 'consumed')
)`

func activeReservationQuery(columns, accountID string, now time.Time) (string, []any) {
	query := "SELECT " + columns + activeReservationFilter
	args := []any{now.UnixNano()}
	if accountID != "" {
		query += " AND held.account_id = ?"
		args = append(args, accountID)
	}
	return query, args
}

func (s *Store) ActiveReservations(ctx context.Context, accountID string, now time.Time) ([]Reservation, error) {
	query, args := activeReservationQuery("reservation_id, account_id, points, expires_at, event, payload", accountID, now)
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY held.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Reservation{}
	for rows.Next() {
		reservation, err := scanReservation(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, reservation)
	}
	return result, rows.Err()
}

func (s *Store) HeldCapacity(ctx context.Context, accountID string, now time.Time) (map[string]HeldCapacity, error) {
	query, args := activeReservationQuery("account_id, SUM(points), COUNT(*)", accountID, now)
	rows, err := s.db.QueryContext(ctx, query+" GROUP BY account_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]HeldCapacity)
	for rows.Next() {
		var id string
		var held HeldCapacity
		if err := rows.Scan(&id, &held.Points, &held.Count); err != nil {
			return nil, err
		}
		result[id] = held
	}
	return result, rows.Err()
}

// HoldReservation ejecuta la decisión con el saldo vigente bajo el bloqueo de
// escritura. Una caducidad nula rechaza la reserva sin añadir un evento.
func (s *Store) HoldReservation(ctx context.Context, reservation Reservation, clock func() time.Time,
	decide func(now time.Time, heldPoints float64) (time.Time, error),
) (Reservation, error) {
	err := s.writeReservation(ctx, func(conn *sql.Conn) error {
		now := clock()
		query, args := activeReservationQuery("COALESCE(SUM(points), 0)", reservation.AccountID, now)
		var heldPoints float64
		if err := conn.QueryRowContext(ctx, query, args...).Scan(&heldPoints); err != nil {
			return err
		}
		expiresAt, err := decide(now, heldPoints)
		if err != nil || expiresAt.IsZero() {
			return err
		}
		reservation.ID, reservation.State, reservation.ExpiresAt = rand.Text(), "held", expiresAt.UTC()
		_, err = conn.ExecContext(ctx, `INSERT INTO reservation_events
			(reservation_id, account_id, event, points, expires_at, created_at, payload)
			VALUES (?, ?, 'held', ?, ?, ?, ?)`, reservation.ID, reservation.AccountID,
			reservation.Points, expiresAt.UnixNano(), now.UnixNano(), reservation.Payload)
		return err
	})
	return reservation, err
}

func (s *Store) ReleaseReservation(ctx context.Context, id string, clock func() time.Time) (Reservation, error) {
	var reservation Reservation
	err := s.writeReservation(ctx, func(conn *sql.Conn) error {
		now := clock()
		var err error
		reservation, err = scanReservation(conn.QueryRowContext(ctx, `
SELECT held.reservation_id, held.account_id, held.points, held.expires_at,
  COALESCE((
    SELECT terminal.event FROM reservation_events AS terminal
    WHERE terminal.reservation_id = held.reservation_id AND terminal.id > held.id
    AND terminal.event IN ('released', 'consumed') ORDER BY terminal.id LIMIT 1
  ), CASE WHEN held.expires_at <= ? THEN 'expired' ELSE 'held' END), held.payload
FROM reservation_events AS held WHERE held.reservation_id = ? AND held.event = 'held'`, now.UnixNano(), id))
		if err != nil || reservation.State != "held" {
			return err
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO reservation_events
			(reservation_id, account_id, event, created_at, payload)
			VALUES (?, ?, 'released', ?, '{}')`, id, reservation.AccountID, now.UnixNano())
		reservation.State = "released"
		return err
	})
	return reservation, err
}

func scanReservation(row interface{ Scan(...any) error }) (Reservation, error) {
	var reservation Reservation
	var expiresAt int64
	err := row.Scan(&reservation.ID, &reservation.AccountID, &reservation.Points,
		&expiresAt, &reservation.State, &reservation.Payload)
	reservation.ExpiresAt = time.Unix(0, expiresAt).UTC()
	return reservation, err
}

func (s *Store) writeReservation(ctx context.Context, write func(*sql.Conn) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	if err := write(conn); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}
