package plan

import (
	"math"
	"sort"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type CalibrationState string

const (
	NoSamples       CalibrationState = "no_samples"
	NoConsumption   CalibrationState = "no_consumption"
	BelowResolution CalibrationState = "below_resolution"
	ObservedSignal  CalibrationState = "observed"
)

type WindowCalibration struct {
	State             CalibrationState      `json:"state"`
	Points            *float64              `json:"points_per_window,omitempty"`
	Interval          *WindowPointsInterval `json:"interval,omitempty"`
	Confidence        model.Confidence      `json:"confidence"`
	Windows           int                   `json:"windows"`
	FullWindows       int                   `json:"full_windows"`
	ZeroWeeklyWindows int                   `json:"zero_weekly_windows"`
	Since             time.Time             `json:"since,omitzero"`
	CapturedAt        time.Time             `json:"captured_at,omitzero"`
}

// WindowPointsInterval refleja el redondeo de los porcentajes a enteros.
// Max es nil si la fracción de sesión puede quedar arbitrariamente cerca de cero.
type WindowPointsInterval struct {
	Min float64  `json:"min"`
	Max *float64 `json:"max"`
}

type quotaReading struct {
	sample       model.Sample
	session      model.Window
	weekly       model.Window
	sessionReset time.Time
	weeklyReset  time.Time
}

// CalibratePointsPerWindow deriva puntos semanales por sesión completa del histórico
// de una cuenta. Pondera cada ventana por la fracción de sesión observada.
func CalibratePointsPerWindow(history []model.Sample) WindowCalibration {
	result := WindowCalibration{State: NoSamples, Confidence: model.Unknown}
	if len(history) == 0 {
		return result
	}
	result.State = NoConsumption
	samples := append([]model.Sample(nil), history...)
	sort.SliceStable(samples, func(i, j int) bool {
		return samples[i].CapturedAt.Before(samples[j].CapturedAt)
	})
	type windowKey struct {
		sessionReset, weeklyReset time.Time
	}
	type signal struct {
		session, weekly float64
		since, until    time.Time
	}
	windows := map[windowKey]*signal{}
	var ordered []*signal
	var before quotaReading
	for _, sample := range samples {
		after, ok := readQuota(sample)
		if !ok {
			continue
		}
		previous := before
		before = after
		if !after.comparable(previous) {
			continue
		}
		session := after.session.UsedPercent - previous.session.UsedPercent
		weekly := after.weekly.UsedPercent - previous.weekly.UsedPercent
		if session <= 0 || weekly < 0 {
			continue
		}
		key := windowKey{after.sessionReset.UTC(), after.weeklyReset.UTC()}
		s := windows[key]
		if s == nil {
			s = &signal{since: previous.sample.CapturedAt}
			windows[key] = s
			ordered = append(ordered, s)
		}
		s.session += session
		s.weekly += weekly
		s.until = sample.CapturedAt
	}

	var session, weekly, weightedMin, weightedMax float64
	for _, s := range ordered {
		ratio := s.weekly / (s.session / 100)
		if !(ratio >= 0 && ratio < math.Inf(1)) {
			continue
		}
		result.Windows++
		if math.Abs(s.session-100) < 1e-9 {
			result.FullWindows++
		}
		if result.Since.IsZero() || s.since.Before(result.Since) {
			result.Since = s.since
		}
		if s.until.After(result.CapturedAt) {
			result.CapturedAt = s.until
		}
		session += s.session
		weekly += s.weekly
		// El intervalo de cada ratio se pondera por la misma fracción observada.
		weightedMin += s.session * max(0, s.weekly-0.5) / min(100, s.session+0.5)
		if s.weekly == 0 {
			// Una lectura semanal cero solo acota el consumo semanal real.
			result.ZeroWeeklyWindows++
			weightedMax += 0.5
		} else if s.session <= 0.5 {
			weightedMax = math.Inf(1)
		} else {
			weightedMax += s.session * min(100, s.weekly+0.5) / (s.session - 0.5)
		}
	}
	if result.Windows > 0 {
		result.Interval = &WindowPointsInterval{Min: weightedMin / (session / 100)}
		if !math.IsInf(weightedMax, 1) {
			upper := weightedMax / (session / 100)
			result.Interval.Max = &upper
		}
		if result.ZeroWeeklyWindows == result.Windows {
			result.State = BelowResolution
			return result
		}
		points := weekly / (session / 100)
		result.State, result.Points = ObservedSignal, &points
		result.Confidence = model.Estimated
		if result.Windows > 1 && result.FullWindows == result.Windows &&
			result.ZeroWeeklyWindows <= result.Windows/2 && result.Interval.Max != nil &&
			points-result.Interval.Min <= 1 && *result.Interval.Max-points <= 1 {
			result.Confidence = model.Confirmed
		}
	}
	return result
}

func readQuota(s model.Sample) (quotaReading, bool) {
	if s.Stale || s.PendingWeeklyReset || s.DiscardReason != "" || s.Confidence != model.Confirmed ||
		s.Source == "" || s.CapturedAt.IsZero() {
		return quotaReading{}, false
	}
	r := quotaReading{sample: s}
	for _, w := range s.Windows {
		if w.Scope != "all" || w.Stale || (w.Source != "" && w.Source != s.Source) ||
			(!w.CapturedAt.IsZero() && !w.CapturedAt.Equal(s.CapturedAt)) {
			continue
		}
		switch w.Kind {
		case model.Session:
			r.session = w
		case model.Weekly:
			r.weekly = w
		}
	}
	r.sessionReset, _ = r.session.ResetsAt()
	r.weeklyReset, _ = r.weekly.ResetsAt()
	return r, r.session.Kind == model.Session && r.weeklyReset.After(s.CapturedAt)
}

func (r quotaReading) comparable(prev quotaReading) bool {
	if r.sample.AccountID != prev.sample.AccountID || r.sample.Provider != prev.sample.Provider ||
		r.sample.Source != prev.sample.Source || !r.sample.CapturedAt.After(prev.sample.CapturedAt) ||
		!r.weeklyReset.Equal(prev.weeklyReset) || !r.sessionReset.After(r.sample.CapturedAt) ||
		(r.sample.Plan != "" && prev.sample.Plan != "" && r.sample.Plan != prev.sample.Plan) {
		return false
	}
	// Una sesión inactiva aporta un cero observado si la nueva se abrió después de la lectura.
	return r.sessionReset.Equal(prev.sessionReset) ||
		(!prev.session.Started && !r.sessionReset.Add(-r.session.Duration).Before(prev.sample.CapturedAt))
}
