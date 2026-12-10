// Package v1 define el contrato de aisched y su cliente HTTP.
package v1

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
)

type Confidence string

const (
	ConfidenceConfirmed Confidence = "confirmed"
	ConfidenceEstimated Confidence = "estimated"
	ConfidenceUnknown   Confidence = "unknown"
)

func (c Confidence) valid() bool {
	return c == ConfidenceConfirmed || c == ConfidenceEstimated || c == ConfidenceUnknown
}

func (c *Confidence) UnmarshalJSON(data []byte) error {
	type wire Confidence
	var value wire
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if !Confidence(value).valid() {
		return errors.New("invalid confidence")
	}
	*c = Confidence(value)
	return nil
}

type Provenance struct {
	Source     string     `json:"source"`
	ObservedAt time.Time  `json:"observed_at"`
	Confidence Confidence `json:"confidence"`
}

func (p Provenance) Validate() error {
	return p.validate(true)
}

func (p Provenance) validate(requireObservation bool) error {
	if strings.TrimSpace(p.Source) == "" || (requireObservation && p.ObservedAt.IsZero()) || !p.Confidence.valid() {
		return errors.New("source, observed_at and valid confidence are required")
	}
	return nil
}

type AuthStatus string

const (
	AuthOK       AuthStatus = "ok"
	AuthRequired AuthStatus = "required"
	AuthUnknown  AuthStatus = "unknown"
)

func (s *AuthStatus) UnmarshalJSON(data []byte) error {
	type wire AuthStatus
	var value wire
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	switch AuthStatus(value) {
	case AuthOK, AuthRequired, AuthUnknown:
		*s = AuthStatus(value)
		return nil
	default:
		return errors.New("invalid auth_status")
	}
}

type AuthState struct {
	Status AuthStatus `json:"status"`
	Since  *time.Time `json:"since"`
	Reason string     `json:"reason,omitempty"`
	Provenance
}

type Account struct {
	ID         string     `json:"id"`
	Provider   string     `json:"provider"`
	Plan       string     `json:"plan"`
	Owner      string     `json:"owner"`
	Policy     string     `json:"policy"`
	AuthStatus AuthStatus `json:"auth_status"`
	Auth       *AuthState `json:"auth"`
}

type Window struct {
	Kind             string     `json:"kind"`
	Scope            string     `json:"scope"`
	UsedPercent      float64    `json:"used_percent"`
	RemainingPercent float64    `json:"remaining_percent"`
	DurationSeconds  float64    `json:"duration_seconds"`
	Started          bool       `json:"started"`
	ResetAt          *time.Time `json:"reset_at"`
	Provenance
}

func (w Window) Validate() error {
	if !w.Started && w.ResetAt != nil {
		return errors.New("unstarted window cannot have reset_at")
	}
	return w.Provenance.Validate()
}

func (w *Window) UnmarshalJSON(data []byte) error {
	type wire Window
	var value wire
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if err := Window(value).Validate(); err != nil {
		return err
	}
	*w = Window(value)
	return nil
}

// WindowPoints usa Provenance.Source para el origen del ratio: configuration,
// observation o inherited_seed.
//
// ObservedAt es la fecha de la última calibración del ratio, no la de la cuota: puede
// tener días y seguir siendo válido, porque el ratio cambia despacio. La frescura de la
// cuota se mide con el ObservedAt de cada Window, nunca con este.
type WindowPoints struct {
	Value       float64  `json:"value"`
	IntervalMin *float64 `json:"interval_min"`
	IntervalMax *float64 `json:"interval_max"`
	Windows     int      `json:"windows"`
	Provenance
}

func (w WindowPoints) Validate() error {
	return w.Provenance.validate(w.Source != "inherited_seed")
}

func (w WindowPoints) MarshalJSON() ([]byte, error) {
	type wire WindowPoints
	var observedAt *time.Time
	if w.Source != "inherited_seed" {
		observedAt = &w.ObservedAt
	}
	return json.Marshal(struct {
		wire
		ObservedAt *time.Time `json:"observed_at"`
	}{wire(w), observedAt})
}

type Capacity struct {
	AccountID        string       `json:"account_id"`
	Windows          []Window     `json:"windows"`
	WindowPoints     WindowPoints `json:"window_points"`
	HeldPoints       float64      `json:"held_points"`
	HeldReservations int          `json:"held_reservations"`
}

// FitRequest expresa el consumo previsto en puntos porcentuales de cuota semanal.
type FitRequest struct {
	AccountID       string   `json:"account_id"`
	EstimatedPoints *float64 `json:"estimated_points"`
	Provenance
}

func (r FitRequest) Validate() error {
	if err := r.Provenance.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(r.AccountID) == "" {
		return errors.New("account_id is required")
	}
	if r.EstimatedPoints == nil {
		if r.Confidence == ConfidenceUnknown {
			return nil
		}
		return errors.New("estimated_points is required for known consumption")
	}
	if !(*r.EstimatedPoints >= 0 && *r.EstimatedPoints < math.Inf(1)) {
		return errors.New("estimated_points must be finite and nonnegative")
	}
	return nil
}

// FitResponse deja Fits nulo cuando la capacidad o la decisión son desconocidas.
type FitResponse struct {
	AccountID    string       `json:"account_id"`
	Fits         *bool        `json:"fits"`
	Margin       *FitMargin   `json:"margin"`
	WindowPoints WindowPoints `json:"window_points"`
	Provenance
}

// FitMargin expresa la capacidad restante tras el consumo estimado, en puntos
// semanales. Un margen negativo indica déficit.
type FitMargin struct {
	Value       float64 `json:"value"`
	IntervalMin float64 `json:"interval_min"`
	IntervalMax float64 `json:"interval_max"`
	Provenance
}

type ResetCredit struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Status        string    `json:"status"`
	ExpiresAt     time.Time `json:"expires_at"`
	GrantedAt     time.Time `json:"granted_at"`
	ResetsLeft    *int      `json:"resets_left"`
	ResetsTotal   *int      `json:"resets_total"`
	ApplicableNow *bool     `json:"applicable_now"`
	UsableNow     *bool     `json:"usable_now"`
	Provenance
}

// ResetInventory emite credits nulo cuando el inventario es desconocido.
type ResetInventory struct {
	AccountID string        `json:"account_id"`
	Credits   []ResetCredit `json:"credits"`
	Provenance
}

// Risk conserva la estimación conservadora del crédito (Value) y su complemento
// semanal (AtRiskPercent). ValueAtCeiling refleja la estimación del plan recomendado.
type Risk struct {
	AtRiskPercent  float64    `json:"at_risk_percent"`
	LatestStart    *time.Time `json:"latest_start"`
	UsefulExpiry   time.Time  `json:"useful_expiry"`
	CreditID       string     `json:"credit_id"`
	Status         string     `json:"status"`
	Value          float64    `json:"value"`
	ValueAtCeiling float64    `json:"value_at_ceiling"`
	Provenance
}

// WeeklyLoss acumula los puntos perdidos en una semana del calendario de Month.
type WeeklyLoss struct {
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	LostPoints float64   `json:"lost_points"`
	Provenance
}

// AccountRisk emite una proyección nula cuando falta el dato de cuota semanal.
type AccountRisk struct {
	AccountID  string       `json:"account_id"`
	Credits    []Risk       `json:"credits"`
	WeeklyLoss []WeeklyLoss `json:"weekly_loss"`
	Provenance
}
