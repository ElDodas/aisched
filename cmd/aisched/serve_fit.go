package main

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	v1 "github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/model"
)

func (s *planServer) handleFit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	var request v1.FitRequest
	if err := decoder.Decode(&request); err != nil || request.Validate() != nil {
		writeV1Error(w, http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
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
			result, err := fitV1(ap, observation, request, s.now())
			if err != nil {
				writeV1Error(w, http.StatusInternalServerError)
				return
			}
			writeV1JSON(w, result)
			return
		}
	}
	writeV1Error(w, http.StatusNotFound)
}

func fitV1(ap accountPlan, observation planObservation, request v1.FitRequest, now time.Time) (v1.FitResponse, error) {
	points, err := windowPointsV1(ap.WindowPoints, observation.at)
	result := v1.FitResponse{AccountID: ap.Account.ID, WindowPoints: points, Provenance: v1.Provenance{
		Source: "fit", ObservedAt: observation.at.UTC(), Confidence: v1.ConfidenceUnknown,
	}}
	if err != nil {
		return result, err
	}
	var weekly, session *model.Window
	for i := range ap.Windows {
		window := &ap.Windows[i]
		if window.Scope != "all" {
			continue
		}
		switch window.Kind {
		case model.Weekly:
			weekly = window
		case model.Session:
			session = window
		}
	}
	known := !observation.failed && ap.quotaReadOK && request.Confidence != v1.ConfidenceUnknown && points.Confidence != v1.ConfidenceUnknown
	for _, window := range []*model.Window{weekly, session} {
		if window == nil {
			known = false
			continue
		}
		p := windowProvenance(ap, *window)
		if err := p.Validate(); err != nil {
			return result, err
		}
		result.ObservedAt = earliestFitObservation(result.ObservedAt, p.ObservedAt)
		reset, started := window.ResetsAt()
		if p.Confidence == v1.ConfidenceUnknown || window.Stale || (started && !now.Before(reset)) {
			known = false
		}
	}
	result.ObservedAt = earliestFitObservation(result.ObservedAt, points.ObservedAt)
	if !known || (ap.Account.Policy == model.Mixed && ap.Account.ReservedPoints == nil) {
		return result, nil
	}

	weeklyAvailable := 100 - weekly.UsedPercent
	if ap.Account.Policy == model.Mixed {
		weeklyAvailable = max(0, weeklyAvailable-*ap.Account.ReservedPoints)
	}
	sessionFraction := (100 - session.UsedPercent) / 100
	available := min(weeklyAvailable, sessionFraction*points.Value)
	lower, upper := 0.0, weeklyAvailable
	if points.Source == "configuration" {
		lower, upper = available, available
	} else if sessionFraction == 0 {
		upper = 0
	} else {
		if points.IntervalMin != nil {
			lower = min(weeklyAvailable, sessionFraction*(*points.IntervalMin))
		}
		if points.IntervalMax != nil {
			upper = min(weeklyAvailable, sessionFraction*(*points.IntervalMax))
		}
	}

	estimate := *request.EstimatedPoints
	result.ObservedAt = earliestFitObservation(result.ObservedAt, request.ObservedAt)
	result.Margin = &v1.FitMargin{
		Value: available - estimate, IntervalMin: lower - estimate, IntervalMax: upper - estimate,
		Provenance: result.Provenance,
	}
	result.Margin.Confidence = v1.ConfidenceEstimated
	if result.Margin.IntervalMin >= 0 || result.Margin.IntervalMax < 0 {
		fits := result.Margin.IntervalMin >= 0
		result.Fits = &fits
		result.Confidence = v1.ConfidenceEstimated
	}
	return result, nil
}

func earliestFitObservation(a, b time.Time) time.Time {
	if b.Before(a) {
		return b.UTC()
	}
	return a
}
