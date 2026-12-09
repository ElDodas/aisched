package v1

import (
	"errors"
	"math"
	"strings"
	"time"
)

type ConsumptionRequest struct {
	ClientEventID string     `json:"client_event_id"`
	AccountID     string     `json:"account_id"`
	Points        *float64   `json:"points"`
	ReservationID *string    `json:"reservation_id,omitempty"`
	Project       string     `json:"project,omitempty"`
	Task          string     `json:"task,omitempty"`
	Model         string     `json:"model,omitempty"`
	Role          string     `json:"role,omitempty"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	Provenance
}

func (r ConsumptionRequest) Validate() error {
	if err := r.Provenance.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(r.ClientEventID) == "" || strings.TrimSpace(r.AccountID) == "" {
		return errors.New("client_event_id and account_id required")
	}
	if r.Points == nil || *r.Points < 0 || math.IsNaN(*r.Points) || math.IsInf(*r.Points, 0) {
		return errors.New("points must be a non-negative finite number")
	}
	if r.ReservationID != nil && strings.TrimSpace(*r.ReservationID) == "" {
		return errors.New("reservation_id must not be empty")
	}
	for _, at := range []*time.Time{r.StartedAt, r.EndedAt} {
		if at != nil && !time.Unix(0, at.UnixNano()).Equal(*at) {
			return errors.New("started_at and ended_at must fit in Unix nanoseconds")
		}
	}
	return nil
}

type Consumption struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	ConsumptionRequest
}

type ConsumptionQuery struct {
	Account  string
	From, To *time.Time
	Limit    int // Cero usa el valor por omisión del servidor.
}

func (q ConsumptionQuery) Validate() error {
	if q.Limit < 0 {
		return errors.New("limit must be non-negative")
	}
	for _, at := range []*time.Time{q.From, q.To} {
		if at != nil && !time.Unix(0, at.UnixNano()).Equal(*at) {
			return errors.New("from and to must fit in Unix nanoseconds")
		}
	}
	if q.From != nil && q.To != nil && q.From.After(*q.To) {
		return errors.New("from must not be after to")
	}
	return nil
}
