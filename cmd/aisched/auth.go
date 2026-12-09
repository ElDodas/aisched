package main

import (
	"context"
	"errors"
	"time"

	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/store"
)

func observeAuth(ctx context.Context, db *store.Store, accountID string, result collect.Result, now time.Time) (*store.AuthEvent, error) {
	var event store.AuthEvent
	switch {
	case result.AuthError != nil:
		auth := result.AuthError
		reason := store.AuthInvalidToken
		switch {
		case auth.MissingScope:
			reason = store.AuthMissingScope
		case auth.Expired:
			reason = store.AuthExpired
		}
		event = store.AuthEvent{Status: store.AuthRequired, Reason: reason, Source: string(result.Provider) + "-api", ObservedAt: now}
	case result.AuthSample != nil:
		sample := result.AuthSample
		event = store.AuthEvent{Status: store.AuthOK, Source: sample.Source, ObservedAt: sample.CapturedAt}
	}
	if event.Status != "" {
		if err := db.RecordAuth(ctx, accountID, event, now); err != nil {
			return nil, errors.New("record auth state: check database access")
		}
	}
	return db.LatestAuth(ctx, accountID)
}
