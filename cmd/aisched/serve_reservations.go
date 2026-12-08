package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/store"
)

const maxReservationTTL = 6 * time.Hour

func (s *planServer) handleHoldReservation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request v1.ReservationRequest
	if !decodeV1Request(w, r, &request) {
		writeV1Error(w, http.StatusBadRequest)
		return
	}
	plans, observation, status := s.v1Plans(r.Context())
	if status != http.StatusOK {
		writeV1Error(w, status)
		return
	}
	for _, ap := range plans {
		if ap.Account.ID == request.AccountID {
			result, err := s.holdReservation(r.Context(), ap, observation, request)
			if err != nil {
				writeV1Error(w, http.StatusInternalServerError)
				return
			}
			status := http.StatusConflict
			if result.ID != nil {
				status = http.StatusCreated
			}
			writeV1JSONStatus(w, status, result)
			return
		}
	}
	writeV1Error(w, http.StatusNotFound)
}

func (s *planServer) holdReservation(ctx context.Context, ap accountPlan, observation planObservation, request v1.ReservationRequest) (v1.ReservationResponse, error) {
	var result v1.ReservationResponse
	request.ObservedAt = request.ObservedAt.UTC()
	payload, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	db, err := store.Open(s.dbPath)
	if err != nil {
		return result, err
	}
	defer db.Close()

	ttl := time.Duration(min(request.TTLSeconds, int64(maxReservationTTL/time.Second))) * time.Second
	input := v1.FitRequest{AccountID: request.AccountID, EstimatedPoints: &request.Points, Provenance: request.Provenance}
	held, err := db.HoldReservation(ctx, store.Reservation{
		AccountID: request.AccountID, Points: request.Points, Payload: string(payload),
	}, s.now, func(now time.Time, heldPoints float64) (time.Time, error) {
		fit, err := fitV1(ap, observation, input, now, heldPoints)
		result.FitResponse = fit
		expiresAt := now.Add(ttl).UTC()
		if weekly, _ := fitWindows(ap.Windows); weekly != nil {
			if reset, started := weekly.ResetsAt(); started && reset.Before(expiresAt) {
				expiresAt = reset.UTC()
			}
		}
		result.ExpiresAt = &expiresAt
		if err != nil || fit.Fits == nil || !*fit.Fits {
			return time.Time{}, err
		}
		return expiresAt, nil
	})
	if held.ID != "" {
		result.ID, result.State = &held.ID, &held.State
		result.ExpiresAt = &held.ExpiresAt
	}
	return result, err
}

func (s *planServer) handleReservations(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	db, err := store.Open(s.dbPath)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	defer db.Close()
	active, err := db.ActiveReservations(r.Context(), r.URL.Query().Get("account"), s.now())
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	result := make([]v1.Reservation, 0, len(active))
	for _, held := range active {
		item, err := reservationV1(held)
		if err != nil {
			writeV1Error(w, http.StatusInternalServerError)
			return
		}
		result = append(result, item)
	}
	writeV1JSON(w, result)
}

func (s *planServer) handleReleaseReservation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	db, err := store.Open(s.dbPath)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	defer db.Close()
	held, err := db.ReleaseReservation(r.Context(), r.PathValue("id"), s.now)
	if errors.Is(err, sql.ErrNoRows) {
		writeV1Error(w, http.StatusNotFound)
		return
	}
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	item, err := reservationV1(held)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	writeV1JSON(w, item)
}

func reservationV1(held store.Reservation) (v1.Reservation, error) {
	var request v1.ReservationRequest
	err := json.Unmarshal([]byte(held.Payload), &request)
	return v1.Reservation{
		ID: held.ID, AccountID: held.AccountID, Points: held.Points, ExpiresAt: held.ExpiresAt, State: held.State,
		Project: request.Project, Task: request.Task, Provenance: request.Provenance,
	}, err
}

func (s *planServer) heldCapacity(ctx context.Context, accountID string, now time.Time) (map[string]store.HeldCapacity, error) {
	db, err := store.Open(s.dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return db.HeldCapacity(ctx, accountID, now)
}

func (s *planServer) addHeldCapacity(r *http.Request, accountID string, capacities []v1.Capacity) error {
	held, err := s.heldCapacity(r.Context(), accountID, s.now())
	if err != nil {
		return err
	}
	for i := range capacities {
		summary := held[capacities[i].AccountID]
		capacities[i].HeldPoints, capacities[i].HeldReservations = summary.Points, summary.Count
	}
	return nil
}
