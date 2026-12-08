package v1

import (
	"errors"
	"math"
	"strings"
	"time"
)

type ReservationRequest struct {
	AccountID  string  `json:"account_id"`
	Points     float64 `json:"points"`
	TTLSeconds int64   `json:"ttl_seconds"`
	Project    string  `json:"project,omitempty"`
	Task       string  `json:"task,omitempty"`
	Provenance
}

func (r ReservationRequest) Validate() error {
	if err := r.Provenance.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(r.AccountID) == "" || !(r.Points > 0 && r.Points < math.Inf(1)) || r.TTLSeconds <= 0 {
		return errors.New("account_id, positive finite points and positive ttl_seconds are required")
	}
	return nil
}

type ReservationResponse struct {
	ID        *string    `json:"id"`
	ExpiresAt *time.Time `json:"expires_at"`
	State     *string    `json:"state"`
	FitResponse
}

type Reservation struct {
	ID        string    `json:"id"`
	AccountID string    `json:"account_id"`
	Points    float64   `json:"points"`
	ExpiresAt time.Time `json:"expires_at"`
	State     string    `json:"state"`
	Project   string    `json:"project,omitempty"`
	Task      string    `json:"task,omitempty"`
	Provenance
}
