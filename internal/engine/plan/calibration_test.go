package plan

import (
	"math"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

func TestCalibratePointsPerWindow(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	week, session := now.Add(72*time.Hour), now.Add(5*time.Hour)
	sample := func(at, sessionReset, weeklyReset time.Time, sessionUsed, weeklyUsed float64) model.Sample {
		return model.Sample{
			Provider: model.Claude, AccountID: model.PersonalClaude, CapturedAt: at,
			Source: "claude-api", Confidence: model.Confirmed, Windows: []model.Window{
				model.NewWindow(model.Session, "all", sessionUsed, 5*time.Hour, sessionReset, !sessionReset.IsZero()),
				model.NewWindow(model.Weekly, "all", weeklyUsed, 7*24*time.Hour, weeklyReset, true),
			},
		}
	}
	baseline := sample(now, time.Time{}, week, 0, 20)
	partial := sample(now.Add(time.Hour), session, week, 50, 24)
	later := now.Add(6 * time.Hour)
	for _, tt := range []struct {
		name               string
		history            []model.Sample
		state              CalibrationState
		points             float64
		confidence         model.Confidence
		count, full, zeros int
	}{
		{name: "sin muestras", state: NoSamples, confidence: model.Unknown},
		{name: "semana al cero", history: []model.Sample{
			sample(now, time.Time{}, week, 0, 0),
			sample(now.Add(time.Hour), session, week, 100, 0),
		}, state: BelowResolution, confidence: model.Unknown, count: 1, full: 1, zeros: 1},
		{name: "predominan los incrementos semanales cero", history: []model.Sample{
			baseline, sample(now.Add(time.Hour), session, week, 100, 29),
			sample(later, time.Time{}, week, 0, 29),
			sample(later.Add(time.Hour), later.Add(5*time.Hour), week, 100, 29),
			sample(later.Add(6*time.Hour), time.Time{}, week, 0, 29),
			sample(later.Add(7*time.Hour), later.Add(11*time.Hour), week, 100, 29),
		}, state: ObservedSignal, points: 3, confidence: model.Estimated, count: 3, full: 3, zeros: 2},
		{name: "cambio de ancla semanal con consumo creciente", history: []model.Sample{
			partial, sample(now.Add(2*time.Hour), session, week.Add(time.Minute), 75, 28),
		}, state: NoConsumption, confidence: model.Unknown},
		{name: "cambio de sesión sin un cero observado", history: []model.Sample{
			partial, sample(later, later.Add(time.Hour), week, 75, 35),
		}, state: NoConsumption, confidence: model.Unknown},
		{name: "parcial normalizada", history: []model.Sample{baseline, partial},
			state: ObservedSignal, points: 8, confidence: model.Estimated, count: 1},
		{name: "completa con varias lecturas", history: []model.Sample{
			sample(now.Add(2*time.Hour), session, week, 100, 28), baseline, partial,
		}, state: ObservedSignal, points: 8, confidence: model.Estimated, count: 1, full: 1},
		{name: "la parcial pesa según su fracción", history: []model.Sample{
			baseline, sample(now.Add(time.Hour), session, week, 100, 29),
			sample(later, time.Time{}, week, 0, 29),
			sample(later.Add(time.Hour), later.Add(5*time.Hour), week, 50, 35),
		}, state: ObservedSignal, points: 10, confidence: model.Estimated, count: 2, full: 1},
		{name: "dos completas con intervalo estrecho", history: []model.Sample{
			baseline, sample(now.Add(time.Hour), session, week, 100, 29),
			sample(later, time.Time{}, week, 0, 29),
			sample(later.Add(time.Hour), later.Add(5*time.Hour), week, 100, 38),
		}, state: ObservedSignal, points: 9, confidence: model.Confirmed, count: 2, full: 2},
		{name: "dos completas con cota a más de un punto", history: []model.Sample{
			sample(now, time.Time{}, week, 0, 0), sample(now.Add(time.Hour), session, week, 100, 99.5),
			sample(later, time.Time{}, week.Add(time.Hour), 0, 0),
			sample(later.Add(time.Hour), later.Add(5*time.Hour), week.Add(time.Hour), 100, 99.5),
		}, state: ObservedSignal, points: 99.5, confidence: model.Estimated, count: 2, full: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := CalibratePointsPerWindow(tt.history)
			if got.State != tt.state || got.Confidence != tt.confidence || got.Windows != tt.count ||
				got.FullWindows != tt.full || got.ZeroWeeklyWindows != tt.zeros {
				t.Fatalf("unexpected calibration: %+v", got)
			}
			if tt.state == BelowResolution {
				if got.Points != nil || got.Interval == nil || got.Interval.Min != 0 ||
					got.Interval.Max == nil || *got.Interval.Max != 0.5 || !got.Since.Equal(now) {
					t.Fatalf("unexpected bound for zero weekly increments: %+v", got)
				}
			} else if tt.state != ObservedSignal {
				if got.Points != nil || !got.Since.IsZero() || !got.CapturedAt.IsZero() {
					t.Fatalf("points without signal: %+v", got)
				}
			} else if got.Points == nil || math.Abs(*got.Points-tt.points) > 1e-9 ||
				!got.Since.Equal(now) || !got.CapturedAt.After(got.Since) {
				t.Fatalf("unexpected points or dates: %+v", got)
			}
		})
	}
}

func TestCalibrationIntervalFromResearch(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 30, 0, 0, time.UTC)
	week, session := now.Add(168*time.Hour), now.Add(5*time.Hour)
	reading := func(at time.Time, sessionUsed, weeklyUsed float64, started bool) model.Sample {
		return model.Sample{Provider: model.Codex, CapturedAt: at, Source: "codex-api",
			Confidence: model.Confirmed, Windows: []model.Window{
				model.NewWindow(model.Session, "all", sessionUsed, 5*time.Hour, session, started),
				model.NewWindow(model.Weekly, "all", weeklyUsed, 168*time.Hour, week, true),
			}}
	}
	got := CalibratePointsPerWindow([]model.Sample{
		reading(now, 0, 0, false), reading(now.Add(time.Hour), 21, 3, true),
	})
	if got.Confidence != model.Estimated || got.Interval == nil || got.Interval.Max == nil ||
		math.Round(got.Interval.Min*10) != 116 || math.Round(*got.Interval.Max*10) != 171 {
		t.Fatalf("unexpected calibration: %+v, interval %+v", got, got.Interval)
	}
}
