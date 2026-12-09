package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/store"
)

func (s *planServer) handlePostConsumption(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request v1.ConsumptionRequest
	if !decodeV1Request(w, r, &request) {
		writeV1Error(w, http.StatusBadRequest)
		return
	}
	if !s.hasConsumptionAccount(request.AccountID) {
		writeV1Error(w, http.StatusNotFound)
		return
	}
	payload, err := json.Marshal(request)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	db, err := store.Open(s.dbPath)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	defer db.Close()
	record, created, err := db.RecordConsumption(r.Context(), store.ConsumptionEvent{
		ClientEventID: request.ClientEventID, AccountID: request.AccountID, ReservationID: request.ReservationID,
		Points: *request.Points, Project: request.Project, Task: request.Task, Model: request.Model, Role: request.Role,
		StartedAt: request.StartedAt, EndedAt: request.EndedAt, Payload: string(payload),
	}, s.now)
	if errors.Is(err, store.ErrReservationNotActive) {
		writeV1Error(w, http.StatusConflict)
		return
	}
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	result, err := consumptionV1(record)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeV1JSONStatus(w, status, result)
}

func (s *planServer) handleGetConsumption(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeV1Error(w, http.StatusBadRequest)
		return
	}
	from, errFrom := consumptionBound(query.Get("from"))
	to, errTo := consumptionBound(query.Get("to"))
	if errFrom != nil || errTo != nil || (from != nil && to != nil && from.After(*to)) {
		writeV1Error(w, http.StatusBadRequest)
		return
	}
	limit := 100
	if value := query.Get("limit"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			writeV1Error(w, http.StatusBadRequest)
			return
		}
		limit = min(n, 1000)
	}
	account := query.Get("account")
	if account != "" && !s.hasConsumptionAccount(account) {
		writeV1Error(w, http.StatusNotFound)
		return
	}
	db, err := store.Open(s.dbPath)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	defer db.Close()
	records, err := db.Consumption(r.Context(), account, from, to, limit)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	result := make([]v1.Consumption, 0, len(records))
	for _, record := range records {
		item, err := consumptionV1(record)
		if err != nil {
			writeV1Error(w, http.StatusInternalServerError)
			return
		}
		result = append(result, item)
	}
	writeV1JSON(w, result)
}

func consumptionBound(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339, value)
	if err != nil || !time.Unix(0, at.UnixNano()).Equal(at) {
		return nil, errors.New("invalid consumption time bound")
	}
	return &at, nil
}

func (s *planServer) hasConsumptionAccount(id string) bool {
	for _, account := range s.accounts {
		if account.ID == id {
			return true
		}
	}
	return false
}

func consumptionV1(record store.ConsumptionRecord) (v1.Consumption, error) {
	item := v1.Consumption{ID: record.ID, CreatedAt: record.CreatedAt}
	err := json.Unmarshal([]byte(record.Payload), &item.ConsumptionRequest)
	return item, err
}
