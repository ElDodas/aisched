package plan

import (
	"math"
	"reflect"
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
			partial, sample(now.Add(2*time.Hour), session, week.Add(resetTolerance+time.Second), 75, 28),
		}, state: NoConsumption, confidence: model.Unknown},
		{name: "cambio de sesión sin un cero observado", history: []model.Sample{
			partial, sample(later, later.Add(time.Hour), week, 75, 35),
		}, state: NoConsumption, confidence: model.Unknown},
		{name: "parcial normalizada", history: []model.Sample{baseline, partial},
			state: ObservedSignal, points: 8, confidence: model.Estimated, count: 1},
		{name: "completa con varias lecturas", history: []model.Sample{
			sample(now.Add(2*time.Hour), session, week, 100, 28), baseline, partial,
		}, state: ObservedSignal, points: 8, confidence: model.Estimated, count: 1, full: 1},
		// C-27: la primera lectura de una ventana rara vez marca el 0 exacto. Una ventana que
		// llega al 100 % y se ha visto al menos en un 90 % cuenta como completa.
		{name: "completa sin ver el cero", history: []model.Sample{
			sample(now, session, week, 5, 20),
			sample(now.Add(time.Hour), session, week, 100, 39),
		}, state: ObservedSignal, points: 20, confidence: model.Estimated, count: 1, full: 1},
		{name: "llega al 100 pero vista en menos del 90", history: []model.Sample{
			sample(now, session, week, 20, 20),
			sample(now.Add(time.Hour), session, week, 100, 36),
		}, state: ObservedSignal, points: 20, confidence: model.Estimated, count: 1},
		{name: "vista desde el cero sin llegar al 100", history: []model.Sample{
			baseline, sample(now.Add(time.Hour), session, week, 95, 39),
		}, state: ObservedSignal, points: 20, confidence: model.Estimated, count: 1},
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
			got := CalibratePointsPerWindow(tt.history, nil)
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
	}, nil)
	if got.Confidence != model.Estimated || got.Interval == nil || got.Interval.Max == nil ||
		math.Round(got.Interval.Min*10) != 116 || math.Round(*got.Interval.Max*10) != 171 {
		t.Fatalf("unexpected calibration: %+v, interval %+v", got, got.Interval)
	}
}

// TestCalibrationResetTolerance fija C-21: el ruido de microsegundos de claude-api en
// resets_at no descarta lecturas ni parte ventanas, y un reinicio anticipado sigue
// abriendo una ventana nueva.
func TestCalibrationResetTolerance(t *testing.T) {
	start := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	session := start.Add(5 * time.Hour)
	week := start.Add(7*24*time.Hour - time.Second)
	type reading struct {
		at                        time.Duration
		sessionReset, weeklyReset time.Time
		sessionUsed, weeklyUsed   float64
		started                   bool
	}
	build := func(provider model.Provider, source string, readings []reading) []model.Sample {
		out := make([]model.Sample, 0, len(readings))
		for _, r := range readings {
			out = append(out, model.Sample{
				Provider: provider, CapturedAt: start.Add(r.at), Source: source, Confidence: model.Confirmed,
				Windows: []model.Window{
					model.NewWindow(model.Session, "all", r.sessionUsed, 5*time.Hour, r.sessionReset, r.started),
					model.NewWindow(model.Weekly, "all", r.weeklyUsed, 7*24*time.Hour, r.weeklyReset, true),
				},
			})
		}
		return out
	}
	us := func(t time.Time, micros int) time.Time { return t.Add(time.Duration(micros) * time.Microsecond) }
	// Una ventana entera de 0 a 100 con 13 puntos semanales, como la del 2026-12-10.
	used := [][2]float64{{0, 0}, {20, 3}, {45, 6}, {70, 9}, {100, 13}}
	jitter := []int{-392663, -281943, 66979, 422588, -102511}
	var noisy, boundary []reading
	for i, u := range used {
		at := time.Duration(i) * 25 * time.Minute
		noisy = append(noisy, reading{at, us(session, jitter[i]), us(week, -jitter[i]), u[0], u[1], true})
		// 07:59:59.9 y 08:00:00.1 alternos: redondear a minutos los separaría.
		offset := []int{-100000, 100000}[i%2]
		boundary = append(boundary, reading{at, us(session, offset), us(week, offset), u[0], u[1], true})
	}
	// El proveedor adelanta horas el reinicio de sesión a mitad de ventana.
	earlySession := []reading{
		{0, session, week, 0, 0, true},
		{time.Hour, session, week, 40, 5, true},
		{90 * time.Minute, session.Add(-3 * time.Hour), week, 60, 8, true},
		{105 * time.Minute, session.Add(-3 * time.Hour), week, 80, 10, true},
	}
	// Y lo mismo con el semanal: el par que cruza el cambio no se compara.
	earlyWeekly := []reading{
		{0, session, week, 0, 0, true},
		{time.Hour, session, week, 40, 5, true},
		{90 * time.Minute, session, week.Add(-6 * time.Hour), 60, 8, true},
		{105 * time.Minute, session, week.Add(-6 * time.Hour), 80, 10, true},
	}
	// Serie limpia tipo Codex: dos ventanas enteras, una inactiva entre medias y una parcial.
	second, third := start.Add(6*time.Hour), start.Add(12*time.Hour)
	codex := []reading{
		{0, session, week, 0, 10, true},
		{time.Hour, session, week, 30, 15, true},
		{2 * time.Hour, session, week, 70, 20, true},
		{4 * time.Hour, session, week, 100, 26, true},
		{6 * time.Hour, time.Time{}, week, 0, 26, false},
		{7 * time.Hour, second.Add(5 * time.Hour), week, 50, 33, true},
		{9 * time.Hour, second.Add(5 * time.Hour), week, 100, 41, true},
		{12 * time.Hour, time.Time{}, week, 0, 41, false},
		{13 * time.Hour, third.Add(5 * time.Hour), week, 40, 47, true},
	}
	// Intervalo de la serie de Codex con la comparación exacta anterior a C-21.
	const codexIntervalMin, codexIntervalMax = 14.76337448559671, 16.142951042130484
	ptr := func(v float64) *float64 { return &v }
	for _, tt := range []struct {
		name     string
		history  []model.Sample
		want     WindowCalibration
		interval bool
	}{
		{name: "ruido de microsegundos en el mismo instante", history: build(model.Claude, "claude-api", noisy),
			want: WindowCalibration{State: ObservedSignal, Points: ptr(13), Confidence: model.Estimated,
				Windows: 1, FullWindows: 1, Since: start, CapturedAt: start.Add(100 * time.Minute)}},
		{name: "ruido que cruza el límite de un minuto", history: build(model.Claude, "claude-api", boundary),
			want: WindowCalibration{State: ObservedSignal, Points: ptr(13), Confidence: model.Estimated,
				Windows: 1, FullWindows: 1, Since: start, CapturedAt: start.Add(100 * time.Minute)}},
		{name: "reinicio de sesión anticipado horas", history: build(model.Claude, "claude-api", earlySession),
			want: WindowCalibration{State: ObservedSignal, Points: ptr(7.0 / 0.6), Confidence: model.Estimated,
				Windows: 2, Since: start, CapturedAt: start.Add(105 * time.Minute)}},
		{name: "reinicio semanal anticipado horas", history: build(model.Claude, "claude-api", earlyWeekly),
			want: WindowCalibration{State: ObservedSignal, Points: ptr(7.0 / 0.6), Confidence: model.Estimated,
				Windows: 2, Since: start, CapturedAt: start.Add(105 * time.Minute)}},
		// Valores obtenidos con la comparación exacta anterior a C-21: no deben moverse.
		{name: "serie limpia de Codex sin cambios", history: build(model.Codex, "codex-api", codex),
			want: WindowCalibration{State: ObservedSignal, Points: ptr(37.0 / 2.4), Confidence: model.Estimated,
				Windows: 3, FullWindows: 2, Since: start, CapturedAt: start.Add(13 * time.Hour)}, interval: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := CalibratePointsPerWindow(tt.history, nil)
			if got.State != tt.want.State || got.Confidence != tt.want.Confidence || got.Windows != tt.want.Windows ||
				got.FullWindows != tt.want.FullWindows || got.ZeroWeeklyWindows != tt.want.ZeroWeeklyWindows ||
				!got.Since.Equal(tt.want.Since) || !got.CapturedAt.Equal(tt.want.CapturedAt) ||
				got.Points == nil || math.Abs(*got.Points-*tt.want.Points) > 1e-9 {
				t.Fatalf("unexpected calibration: %+v", got)
			}
			if tt.interval && (got.Interval == nil || got.Interval.Max == nil ||
				math.Abs(got.Interval.Min-codexIntervalMin) > 1e-9 || math.Abs(*got.Interval.Max-codexIntervalMax) > 1e-9) {
				t.Fatalf("unexpected interval: %+v", got.Interval)
			}
		})
	}
}

// TestCalibrationOneSourcePerWindow fija C-24: cada fuente se encadena saltándose las lecturas
// de la otra, y cada ventana se calibra con una sola fuente, claude-api si la cubre.
func TestCalibrationOneSourcePerWindow(t *testing.T) {
	start := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	week := start.Add(7*24*time.Hour - time.Second)
	first, second := start.Add(5*time.Hour), start.Add(11*time.Hour)
	type reading struct {
		at                      time.Duration
		source                  string
		sessionReset            time.Time
		sessionUsed, weeklyUsed float64
	}
	build := func(readings []reading) []model.Sample {
		out := make([]model.Sample, 0, len(readings))
		for _, r := range readings {
			sessionReset, weeklyReset := r.sessionReset, week
			if r.source == "claude-api" && !sessionReset.IsZero() {
				// Ruido de claude-api por debajo del segundo; claude-hud informa el instante limpio.
				jitter := time.Duration(int(r.at/time.Minute)%3) * 300 * time.Millisecond
				sessionReset, weeklyReset = sessionReset.Add(jitter), week.Add(-jitter)
			}
			out = append(out, model.Sample{
				Provider: model.Claude, AccountID: model.PersonalClaude, CapturedAt: start.Add(r.at),
				Source: r.source, Confidence: model.Confirmed, Windows: []model.Window{
					model.NewWindow(model.Session, "all", r.sessionUsed, 5*time.Hour, sessionReset, !sessionReset.IsZero()),
					model.NewWindow(model.Weekly, "all", r.weeklyUsed, 7*24*time.Hour, weeklyReset, true),
				},
			})
		}
		return out
	}
	// El orden lo da quien llama; aquí, la fuente con décimas antes que la de enteros.
	rank := func(source string) int {
		if source == "claude-api" {
			return 1
		}
		return 0
	}
	// Una ventana entera con décimas: 100 de sesión y 13 semanales. Empieza inactiva.
	api := []reading{
		{0, "claude-api", time.Time{}, 0, 10},
		{30 * time.Minute, "claude-api", first, 24.6, 13.1},
		{60 * time.Minute, "claude-api", first, 49.6, 16.4},
		{90 * time.Minute, "claude-api", first, 74.4, 19.6},
		{120 * time.Minute, "claude-api", first, 100, 23},
	}
	// claude-hud intercalada con enteros: su cadena sola daría 51 de sesión y 7 semanales,
	// y la mezcla con claude-api, saltos ficticios de décimas en cada cambio de fuente.
	hud := []reading{
		{time.Minute, "claude-hud", time.Time{}, 0, 10},
		{45 * time.Minute, "claude-hud", first, 37, 15},
		{75 * time.Minute, "claude-hud", first, 62, 18},
		{105 * time.Minute, "claude-hud", first, 87, 21},
		{110 * time.Minute, "claude-hud", first, 88, 22},
	}
	var alternating []reading
	for i := range api {
		alternating = append(alternating, api[i], hud[i])
	}
	// Una segunda ventana que solo vio claude-hud: 80 de sesión y 10 semanales.
	hudOnly := []reading{
		{6 * time.Hour, "claude-hud", time.Time{}, 0, 23},
		{7 * time.Hour, "claude-hud", second, 40, 28},
		{8 * time.Hour, "claude-hud", second, 80, 33},
	}

	t.Run("fuentes alternas dan lo mismo que claude-api sola", func(t *testing.T) {
		want := CalibratePointsPerWindow(build(api), rank)
		got := CalibratePointsPerWindow(build(alternating), rank)
		if want.Points == nil || math.Abs(*want.Points-13) > 1e-9 || want.Windows != 1 || want.FullWindows != 1 {
			t.Fatalf("unexpected claude-api baseline: %+v", want)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("alternating sources: got %+v, interval %+v; want %+v, interval %+v", got, got.Interval, want, want.Interval)
		}
	})
	t.Run("una ventana con solo claude-hud calibra con ella", func(t *testing.T) {
		got := CalibratePointsPerWindow(build(append(append([]reading(nil), alternating...), hudOnly...)), rank)
		if got.State != ObservedSignal || got.Points == nil || math.Abs(*got.Points-23.0/1.8) > 1e-9 ||
			got.Windows != 2 || got.FullWindows != 1 || !got.Since.Equal(start) ||
			!got.CapturedAt.Equal(start.Add(8*time.Hour)) {
			t.Fatalf("unexpected calibration: %+v", got)
		}
		hudAlone := CalibratePointsPerWindow(build(hudOnly), rank)
		if hudAlone.Points == nil || math.Abs(*hudAlone.Points-12.5) > 1e-9 || hudAlone.Windows != 1 {
			t.Fatalf("unexpected claude-hud alone: %+v", hudAlone)
		}
	})
}
