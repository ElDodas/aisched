// Package model define el contrato normalizado independiente del proveedor.
package model

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

type Provider string

const (
	Codex  Provider = "codex"
	Claude Provider = "claude"
)

type AccountPolicy string

const (
	Maximize       AccountPolicy = "maximize"
	Mixed          AccountPolicy = "mixed"
	PersonalCodex                = "personal-codex"
	PersonalClaude               = "personal-claude"
)

type Account struct {
	ID              string        `json:"id"`
	Provider        Provider      `json:"provider"`
	Plan            string        `json:"plan"`
	Owner           string        `json:"owner"`
	Policy          AccountPolicy `json:"policy"`
	ConfigDir       string        `json:"-"`
	Snapshot        string        `json:"-"`
	Projects        []string      `json:"-"`
	ReservedPoints  *float64      `json:"-"`
	PointsPerWindow *float64      `json:"-"`
}

func DefaultAccountID(provider Provider) string {
	switch provider {
	case Codex:
		return PersonalCodex
	case Claude:
		return PersonalClaude
	default:
		return ""
	}
}

type WindowKind string

const (
	Session      WindowKind = "session"
	Weekly       WindowKind = "weekly"
	WeeklyScoped WindowKind = "weeklyScoped"
)

type Confidence string

const (
	Confirmed Confidence = "confirmed"
	Estimated Confidence = "estimated"
	Unknown   Confidence = "unknown"
)

type Window struct {
	AccountID   string        `json:"account_id"`
	Kind        WindowKind    `json:"kind"`
	Scope       string        `json:"scope"`
	UsedPercent float64       `json:"used_percent"`
	Duration    time.Duration `json:"duration"`
	Started     bool          `json:"started"`
	Source      string        `json:"source,omitempty"`
	Confidence  Confidence    `json:"confidence,omitempty"`
	Stale       bool          `json:"stale,omitempty"`
	CapturedAt  time.Time     `json:"captured_at"`
	resetAt     *time.Time
}

// NewWindow descarta la fecha provisional de una ventana no iniciada.

func NewWindow(kind WindowKind, scope string, used float64, duration time.Duration, reset time.Time, started bool) Window {
	w := Window{Kind: kind, Scope: scope, UsedPercent: used, Duration: duration, Started: started}
	if started && !reset.IsZero() {
		t := reset.UTC()
		w.resetAt = &t
	}
	return w
}

// ResetsAt obliga al consumidor a comprobar si existe una fecha real.

func (w Window) ResetsAt() (time.Time, bool) {
	if !w.Started || w.resetAt == nil {
		return time.Time{}, false
	}
	return *w.resetAt, true
}

func (w Window) MarshalJSON() ([]byte, error) {
	type alias Window
	var reset *time.Time
	if t, ok := w.ResetsAt(); ok {
		reset = &t
	}
	return json.Marshal(struct {
		alias
		ResetsAt *time.Time `json:"resets_at"`
	}{alias(w), reset})
}

func (w *Window) UnmarshalJSON(b []byte) error {
	type alias Window
	var v struct {
		alias
		ResetsAt *time.Time `json:"resets_at"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*w = Window(v.alias)
	if w.Started {
		w.resetAt = v.ResetsAt
	}
	return nil
}

type ResetCredit struct {
	AccountID        string       `json:"account_id"`
	ID               string       `json:"id"`
	Provider         Provider     `json:"provider"`
	Title            string       `json:"title"`
	Scope            []WindowKind `json:"scope"`
	Status           string       `json:"status"`
	GrantedAt        time.Time    `json:"granted_at"`
	ExpiresAt        time.Time    `json:"expires_at"`
	RedeemStartedAt  *time.Time   `json:"redeem_started_at,omitempty"`
	RedeemedAt       *time.Time   `json:"redeemed_at,omitempty"`
	ApplicableNow    *bool        `json:"applicable_now"`
	SupportedByPlan  bool         `json:"supported_by_plan"`
	UsableNow        *bool        `json:"usable_now"`
	UseRequiresLimit *bool        `json:"use_requires_limit"`
	ResetsTotal      int          `json:"resets_total"`
	ResetsLeft       int          `json:"resets_left"`
	Paused           bool         `json:"paused"`
}

// Available no confunde usabilidad instantánea con inventario disponible.

func (r ResetCredit) Available(now time.Time) int {
	if r.Status != "available" || r.Paused || now.Before(r.GrantedAt) || !now.Before(r.ExpiresAt) {
		return 0
	}
	if r.Provider == Claude {
		return r.ResetsLeft
	}
	return 1
}

type TokenCounts struct {
	InputTokens           *int64 `json:"input_tokens"`
	CachedInputTokens     *int64 `json:"cached_input_tokens"`
	OutputTokens          *int64 `json:"output_tokens"`
	ReasoningOutputTokens *int64 `json:"reasoning_output_tokens"`
	TotalTokens           *int64 `json:"total_tokens"`
}

type TokenUsage struct {
	Total              TokenCounts `json:"total_token_usage"`
	Last               TokenCounts `json:"last_token_usage"`
	ModelContextWindow *int64      `json:"model_context_window"`
}

type Sample struct {
	AccountID                string          `json:"account_id"`
	Provider                 Provider        `json:"provider"`
	CapturedAt               time.Time       `json:"captured_at"`
	Project                  string          `json:"project,omitempty"`
	Source                   string          `json:"source"`
	Confidence               Confidence      `json:"confidence"`
	Plan                     string          `json:"plan"`
	Windows                  []Window        `json:"windows"`
	ResetCredits             []ResetCredit   `json:"reset_credits"`
	InventoryKnown           bool            `json:"inventory_known"`
	AvailableCount           *int            `json:"available_count"`
	ApplicableAvailableCount *int            `json:"applicable_available_count"`
	Tokens                   *TokenUsage     `json:"tokens,omitempty"`
	SevenDayBreakdown        json.RawMessage `json:"seven_day_breakdown,omitempty"`
	Credits                  json.RawMessage `json:"credits,omitempty"`
	Stale                    bool            `json:"stale"`
	WeeklyHUDRetained        bool            `json:"-"`
	PendingWeeklyReset       bool            `json:"pending_weekly_reset"`
	DiscardReason            string          `json:"discard_reason,omitempty"`
	Warnings                 []string        `json:"-"` // Avisos de la captura actual.
}

func (s Sample) Validate() error {
	if s.AccountID == "" || (s.Provider != Codex && s.Provider != Claude) || s.Source == "" || s.CapturedAt.IsZero() {
		return fmt.Errorf("sample requires account_id, valid provider, source and captured_at")
	}
	if s.CapturedAt.Before(time.Unix(0, 0)) || s.CapturedAt.After(time.Unix(0, int64(1<<63-1))) {
		return fmt.Errorf("captured_at outside supported storage range")
	}
	if s.Confidence != Confirmed && s.Confidence != Estimated && s.Confidence != Unknown {
		return fmt.Errorf("invalid confidence")
	}
	seen := map[string]bool{}
	for _, w := range s.Windows {
		k := string(w.Kind) + ":" + w.Scope
		if w.AccountID != s.AccountID || seen[k] || (w.Kind != Session && w.Kind != Weekly && w.Kind != WeeklyScoped) || w.Scope == "" || w.Duration <= 0 || math.IsNaN(w.UsedPercent) || math.IsInf(w.UsedPercent, 0) || w.UsedPercent < 0 || w.UsedPercent > 100 {
			return fmt.Errorf("invalid window")
		}
		seen[k] = true
		if !w.Started && w.UsedPercent != 0 {
			return fmt.Errorf("inactive window has consumption")
		}
	}
	ids := map[string]bool{}
	for _, r := range s.ResetCredits {
		if r.AccountID != s.AccountID || r.ID == "" || ids[r.ID] || r.Provider != s.Provider || r.ExpiresAt.IsZero() || r.GrantedAt.IsZero() || !r.ExpiresAt.After(r.GrantedAt) || r.ResetsLeft < 0 || r.ResetsTotal < 0 {
			return fmt.Errorf("invalid reset credit")
		}
		ids[r.ID] = true
		switch r.Status {
		case "available", "redeeming", "redeemed", "expired":

		default:

			return fmt.Errorf("invalid reset status")
		}
	}
	if s.AvailableCount != nil && *s.AvailableCount < 0 || s.ApplicableAvailableCount != nil && *s.ApplicableAvailableCount < 0 {
		return fmt.Errorf("invalid inventory count")
	}
	if s.Tokens != nil {
		for _, c := range []TokenCounts{s.Tokens.Total, s.Tokens.Last} {
			for _, n := range []*int64{c.InputTokens, c.CachedInputTokens, c.OutputTokens, c.ReasoningOutputTokens, c.TotalTokens} {
				if n != nil && *n < 0 {
					return fmt.Errorf("invalid token count")
				}
			}
		}
		if s.Tokens.ModelContextWindow != nil && *s.Tokens.ModelContextWindow < 0 {
			return fmt.Errorf("invalid context window")
		}
	}
	return nil
}

func (s Sample) Clone() Sample {
	b, _ := json.Marshal(s)
	var out Sample
	_ = json.Unmarshal(b, &out)
	out.WeeklyHUDRetained = s.WeeklyHUDRetained
	return out
}

func (s *Sample) StampWindows() {
	for i := range s.Windows {
		s.Windows[i].Source = s.Source
		s.Windows[i].CapturedAt = s.CapturedAt
	}
}

// SetAccount vincula la observación y sus elementos a la cuenta que leyó la fuente.
func (s *Sample) SetAccount(id string) {
	s.AccountID = id
	for i := range s.Windows {
		s.Windows[i].AccountID = id
	}
	for i := range s.ResetCredits {
		s.ResetCredits[i].AccountID = id
	}
}
