package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type AuthStatus string
type AuthReason string

const (
	AuthOK       AuthStatus = "ok"
	AuthRequired AuthStatus = "required"

	AuthExpired      AuthReason = "expired"
	AuthInvalidToken AuthReason = "invalid_token"
	AuthMissingScope AuthReason = "missing_scope"
)

type AuthEvent struct {
	Status     AuthStatus
	Reason     AuthReason
	Source     string
	ObservedAt time.Time
}

// RecordAuth compara e inserta en una sola sentencia para serializar las transiciones.
func (s *Store) RecordAuth(ctx context.Context, accountID string, event AuthEvent, createdAt time.Time) error {
	if accountID == "" || event.Source == "" || event.ObservedAt.IsZero() || createdAt.IsZero() {
		return errors.New("invalid auth observation")
	}
	switch event.Status {
	case AuthOK:
		if event.Reason != "" {
			return errors.New("invalid auth reason")
		}
	case AuthRequired:
		switch event.Reason {
		case AuthExpired, AuthInvalidToken, AuthMissingScope:
		default:
			return errors.New("invalid auth reason")
		}
	default:
		return errors.New("invalid auth status")
	}
	// Una captura antigua no puede revertir un estado observado más tarde.
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO auth_events(account_id,status,reason,source,observed_at,created_at)
		SELECT ?,?,?,?,?,? WHERE COALESCE((
			SELECT status <> ? AND observed_at <= ?
			FROM auth_events WHERE account_id=? ORDER BY id DESC LIMIT 1
		), 1)`, accountID, event.Status, event.Reason, event.Source, event.ObservedAt.UnixNano(),
		createdAt.UnixNano(), event.Status, event.ObservedAt.UnixNano(), accountID)
	return err
}

func (s *Store) LatestAuth(ctx context.Context, accountID string) (*AuthEvent, error) {
	var event AuthEvent
	var observedAt int64
	err := s.db.QueryRowContext(ctx, `SELECT status,reason,source,observed_at FROM auth_events
		WHERE account_id=? ORDER BY id DESC LIMIT 1`, accountID).
		Scan(&event.Status, &event.Reason, &event.Source, &observedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	event.ObservedAt = time.Unix(0, observedAt).UTC()
	return &event, nil
}
