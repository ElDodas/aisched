package v1test_test

import (
	"testing"
	"time"

	"github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/api/v1/v1test"
)

func Example() {
	testFactory := func(t *testing.T) {
		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		quota := v1.Provenance{Source: "example-quota", ObservedAt: now, Confidence: v1.ConfidenceConfirmed}
		s := v1test.New(t, v1test.State{Now: now, Accounts: []v1test.Account{{
			Account: v1.Account{ID: "work", Provider: "codex", Policy: "maximize"},
			Windows: []v1.Window{
				{Kind: "session", Scope: "all", DurationSeconds: 18000, Provenance: quota},
				{Kind: "weekly", Scope: "all", DurationSeconds: 604800, Provenance: quota},
			},
			WindowPoints: v1.WindowPoints{Value: 20, Provenance: v1.Provenance{Source: "configuration"}},
		}}})
		client := s.Client()
		proof := v1.Provenance{Source: "factory", ObservedAt: s.Now(), Confidence: v1.ConfidenceEstimated}
		held, err := client.HoldReservation(t.Context(), v1.ReservationRequest{
			AccountID: "work", Points: 4, TTLSeconds: 3600, Provenance: proof,
		})
		if err != nil || held.ID == nil || held.Margin == nil || held.Margin.Value != 16 {
			t.Fatalf("reserve: %+v, %v", held, err)
		}

		points := 4.0
		_, created, err := client.RecordConsumption(t.Context(), v1.ConsumptionRequest{
			AccountID: "work", ClientEventID: "task-1", ReservationID: held.ID, Points: &points, Provenance: proof,
		})
		if err != nil || !created {
			t.Fatalf("record consumption: created %t, %v", created, err)
		}
		points = 0
		fit, err := client.Fit(t.Context(), v1.FitRequest{AccountID: "work", EstimatedPoints: &points, Provenance: proof})
		if err != nil || fit.Margin == nil || fit.Margin.Value != 20 {
			t.Fatalf("fit: %+v, %v", fit, err)
		}
	}
	// Usa testFactory como cuerpo de una prueba de integración.
	_ = testFactory
}
