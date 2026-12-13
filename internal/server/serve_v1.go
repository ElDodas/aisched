package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/buildinfo"
	"github.com/eldodas/aisched/internal/model"
)

func (s *Server) registerV1(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/version", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(buildinfo.Current())
	})
	mux.Handle("GET /v1/accounts", planRead(s, false, accountV1, nil))
	mux.Handle("GET /v1/capacity", planRead(s, true, capacityV1, s.addHeldCapacity))
	mux.Handle("GET /v1/resets", planRead(s, true, resetsV1, nil))
	mux.Handle("GET /v1/risk", planRead(s, false, riskV1, nil))
	mux.HandleFunc("POST /v1/fit", s.handleFit)
	mux.HandleFunc("GET /v1/reservations", s.handleReservations)
	mux.HandleFunc("GET /v1/consumption", s.handleGetConsumption)
	mux.HandleFunc("POST /v1/consumption", requireLoopbackWriteHost(s.handlePostConsumption))
	mux.HandleFunc("POST /v1/reservations", requireLoopbackWriteHost(s.handleHoldReservation))
	mux.HandleFunc("DELETE /v1/reservations/{id}", requireLoopbackWriteHost(s.handleReleaseReservation))
}

type planObservation struct {
	at     time.Time
	failed bool
}

func (s *Server) v1Plans(ctx context.Context) ([]AccountPlan, planObservation, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := s.refreshPlan(ctx)
	return s.cachedPlans, planObservation{at: s.cachedAt, failed: s.lastErr != nil}, status
}

func planRead[T any](s *Server, filterAccount bool, convert func(AccountPlan, planObservation) (T, error),
	enrich func(*http.Request, string, []T) error,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		plans, observation, status := s.v1Plans(r.Context())

		w.Header().Set("Cache-Control", "no-store")
		if status != http.StatusOK {
			writeV1Error(w, status)
			return
		}
		var accountID string
		if filterAccount {
			accountID = r.URL.Query().Get("account")
		}
		result := make([]T, 0, len(plans))
		for _, ap := range plans {
			if accountID != "" && ap.Account.ID != accountID {
				continue
			}
			item, err := convert(ap, observation)
			if err != nil {
				writeV1Error(w, http.StatusInternalServerError)
				return
			}
			result = append(result, item)
		}
		if accountID != "" && len(result) == 0 {
			writeV1Error(w, http.StatusNotFound)
			return
		}
		if enrich != nil {
			if err := enrich(r, accountID, result); err != nil {
				writeV1Error(w, http.StatusInternalServerError)
				return
			}
		}
		writeV1JSON(w, result)
	}
}

func writeV1JSON(w http.ResponseWriter, result any) {
	writeV1JSONStatus(w, http.StatusOK, result)
}

func decodeV1Request(w http.ResponseWriter, r *http.Request, request interface{ Validate() error }) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	return decoder.Decode(request) == nil && request.Validate() == nil && decoder.Decode(new(json.RawMessage)) == io.EOF
}

func writeV1JSONStatus(w http.ResponseWriter, status int, result any) {
	body, err := json.Marshal(result)
	if err != nil {
		writeV1Error(w, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeV1Error(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": http.StatusText(status)})
}

func accountV1(ap AccountPlan, _ planObservation) (v1.Account, error) {
	a := ap.Account
	out := v1.Account{ID: a.ID, Provider: string(a.Provider), Plan: a.Plan, Owner: a.Owner, Policy: string(a.Policy), AuthStatus: v1.AuthUnknown}
	if event := ap.auth; event != nil {
		out.AuthStatus = v1.AuthStatus(event.Status)
		out.Auth = &v1.AuthState{
			Status: out.AuthStatus, Since: timeOrNil(event.ObservedAt), Reason: string(event.Reason),
			Provenance: v1.Provenance{Source: event.Source, ObservedAt: event.ObservedAt.UTC(), Confidence: v1.ConfidenceConfirmed},
		}
	}
	return out, nil
}

func windowProvenance(ap AccountPlan, w model.Window) v1.Provenance {
	p := v1.Provenance{Source: w.Source, ObservedAt: w.CapturedAt.UTC(), Confidence: v1.Confidence(windowConfidence(w.Source, ap.Source, ap.sampleConfidence))}
	if w.Source == "" && w.CapturedAt.IsZero() && ap.CapturedAt != nil {
		p.Source, p.ObservedAt = ap.Source, ap.CapturedAt.UTC()
	}
	return p
}

func windowConfidence(source, sampleSource string, confidence model.Confidence) model.Confidence {
	if source == "" {
		source = sampleSource
	}
	if source == "claude-hud" {
		return model.Estimated
	}
	if source == "claude-api" && source != sampleSource {
		return model.Confirmed
	}
	return confidence
}

func capacityV1(ap AccountPlan, observation planObservation) (v1.Capacity, error) {
	out := v1.Capacity{AccountID: ap.Account.ID, Windows: make([]v1.Window, 0, len(ap.Windows))}
	for _, w := range ap.Windows {
		window := v1.Window{
			Kind: string(w.Kind), Scope: w.Scope, UsedPercent: w.UsedPercent,
			RemainingPercent: 100 - w.UsedPercent, DurationSeconds: w.Duration.Seconds(),
			Started: w.Started, Provenance: windowProvenance(ap, w),
		}
		if reset, ok := w.ResetsAt(); ok {
			reset = reset.UTC()
			window.ResetAt = &reset
		}
		if err := window.Validate(); err != nil {
			return out, err
		}
		out.Windows = append(out.Windows, window)
	}
	points, err := windowPointsV1(ap.WindowPoints, observation.at)
	out.WindowPoints = points
	return out, err
}

func windowPointsV1(points WindowPoints, at time.Time) (v1.WindowPoints, error) {
	out := v1.WindowPoints{Value: points.Value, Provenance: v1.Provenance{
		Source: points.Source, ObservedAt: at.UTC(), Confidence: v1.Confidence(points.Confidence),
	}}
	switch points.Source {
	case "observation":
		if points.Observation == nil {
			return out, errors.New("window points observation missing")
		}
	case "configuration":
	case "inherited_seed":
		out.ObservedAt = time.Time{}
	default:
		return out, errors.New("invalid window points source")
	}
	if o := points.Observation; o != nil {
		// La semilla con señal insuficiente también conserva la procedencia de su cota.
		if points.Source != "inherited_seed" {
			out.ObservedAt = o.CapturedAt.UTC()
		}
		out.Windows = o.Windows
		if o.Interval != nil {
			out.IntervalMin = &o.Interval.Min
			out.IntervalMax = o.Interval.Max
		}
	}
	return out, out.Validate()
}

func resetsV1(ap AccountPlan, observation planObservation) (v1.ResetInventory, error) {
	out := v1.ResetInventory{AccountID: ap.Account.ID, Provenance: v1.Provenance{
		Source: "resolver", ObservedAt: observation.at.UTC(), Confidence: v1.ConfidenceUnknown,
	}}
	if inv := ap.inventory; inv != nil && inv.InventoryKnown {
		out.Provenance = v1.Provenance{Source: inv.Source, ObservedAt: inv.CapturedAt.UTC(), Confidence: v1.Confidence(inv.Confidence)}
		if inv.Confidence != model.Unknown {
			out.Credits = make([]v1.ResetCredit, 0, len(inv.ResetCredits))
			for _, r := range inv.ResetCredits {
				credit := v1.ResetCredit{
					ID: r.ID, Title: r.Title, Status: r.Status, ExpiresAt: r.ExpiresAt.UTC(), GrantedAt: r.GrantedAt.UTC(),
					ApplicableNow: r.ApplicableNow, UsableNow: r.UsableNow, Provenance: out.Provenance,
				}
				// Los créditos individuales de Codex no informan de esos contadores.
				if r.Provider == model.Claude {
					credit.ResetsLeft, credit.ResetsTotal = &r.ResetsLeft, &r.ResetsTotal
				}
				out.Credits = append(out.Credits, credit)
			}
		}
	}
	return out, out.Provenance.Validate()
}

func riskV1(ap AccountPlan, observation planObservation) (v1.AccountRisk, error) {
	out := v1.AccountRisk{AccountID: ap.Account.ID, Provenance: v1.Provenance{
		Source: "plan", ObservedAt: observation.at.UTC(), Confidence: v1.ConfidenceUnknown,
	}}
	if ap.Report == nil || ap.Report.Month == nil {
		return out, out.Provenance.Validate()
	}
	p := v1.Provenance{Source: "plan", ObservedAt: observation.at.UTC(), Confidence: v1.Confidence(ap.Report.Month.Confidence)}
	for _, w := range ap.Windows {
		if w.Scope != "all" || (w.Kind != model.Weekly && w.Kind != model.Session) {
			continue
		}
		input := windowProvenance(ap, w)
		if err := input.Validate(); err != nil {
			return out, err
		}
		if input.ObservedAt.Before(p.ObservedAt) {
			p.ObservedAt = input.ObservedAt
		}
		if input.Confidence == v1.ConfidenceUnknown {
			p.Confidence = v1.ConfidenceUnknown
		}
	}
	if inv := ap.inventory; inv != nil && inv.InventoryKnown {
		inventory := v1.Provenance{Source: inv.Source, ObservedAt: inv.CapturedAt.UTC(), Confidence: v1.Confidence(inv.Confidence)}
		if err := inventory.Validate(); err != nil {
			return out, err
		}
		if len(ap.Report.Credits) > 0 && inventory.ObservedAt.Before(p.ObservedAt) {
			p.ObservedAt = inventory.ObservedAt
		}
		if inv.Confidence != model.Unknown && p.Confidence != v1.ConfidenceUnknown {
			out.Credits = make([]v1.Risk, 0, len(ap.Report.Credits))
			for _, c := range ap.Report.Credits {
				out.Credits = append(out.Credits, v1.Risk{
					CreditID: c.ID, Status: c.Status, Value: c.Value, AtRiskPercent: 100 - c.Value,
					ValueAtCeiling: c.ValueAtCeiling,
					LatestStart:    timeOrNil(c.LatestStart), UsefulExpiry: c.UsefulExpiry.UTC(), Provenance: p,
				})
			}
		}
	}
	out.Provenance = p
	out.WeeklyLoss = make([]v1.WeeklyLoss, 0, len(ap.Report.Month.Weeks))
	for _, week := range ap.Report.Month.Weeks {
		out.WeeklyLoss = append(out.WeeklyLoss, v1.WeeklyLoss{From: week.From.UTC(), To: week.To.UTC(), LostPoints: week.Lost, Provenance: p})
	}
	return out, p.Validate()
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.UTC()
	return &t
}
