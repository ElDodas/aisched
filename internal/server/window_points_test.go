package server

import (
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

func TestAccountPointsPrecedence(t *testing.T) {
	account := model.Account{ID: model.PersonalClaude, Provider: model.Claude}
	configured, observed := 6.5, 9.0
	calibration := plan.WindowCalibration{State: plan.ObservedSignal, Points: &observed, Confidence: model.Estimated}
	for _, tt := range []struct {
		wantSource  string
		wantText    string
		override    *float64
		calibration plan.WindowCalibration
		wantPoints  float64
	}{
		{wantSource: "configuration", override: &configured, calibration: calibration, wantPoints: configured,
			wantText: "6,5 pts por ventana (configuración, estimado)"},
		{wantSource: "observation", calibration: calibration, wantPoints: observed},
		{wantSource: "inherited_seed", wantPoints: 13, wantText: "13,0 pts por ventana (semilla heredada, estimado)"},
	} {
		t.Run(tt.wantSource, func(t *testing.T) {
			account.PointsPerWindow = tt.override
			params, points := AccountParams(account, tt.calibration, time.Local)
			if params.PointsPerWindow != tt.wantPoints || points.Value != tt.wantPoints || points.Source != tt.wantSource {
				t.Fatalf("unexpected params or provenance: %+v, %+v", params, points)
			}
			if tt.wantText != "" && points.Description() != tt.wantText {
				t.Fatalf("description = %q, want %q", points.Description(), tt.wantText)
			}
		})
	}
}

func TestWindowPointsBelowResolution(t *testing.T) {
	account := model.Account{Provider: model.Codex}
	upper := 0.5
	below := plan.WindowCalibration{State: plan.BelowResolution, Windows: 1, ZeroWeeklyWindows: 1,
		Interval: &plan.WindowPointsInterval{Max: &upper}}
	params, points := AccountParams(account, below, time.Local)
	_, withoutSamples := AccountParams(account, plan.WindowCalibration{State: plan.NoSamples}, time.Local)
	if params.PointsPerWindow != 16 || points.Source != "inherited_seed" ||
		!strings.Contains(points.Description(), "señal insuficiente por redondeo del proveedor") ||
		!strings.Contains(points.Description(), "cota superior observada 0,5") ||
		strings.Contains(withoutSamples.Description(), "redondeo") {
		t.Fatalf("unexpected points with and without signal: %s / %s", points.Description(), withoutSamples.Description())
	}
}
