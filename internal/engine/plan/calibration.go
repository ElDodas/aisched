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

// resetTolerance es la holgura con la que dos instantes de reinicio se tratan como el mismo.
// La fuente claude-api devuelve resets_at con ruido de microsegundos en cada lectura (el
// proveedor informa un tiempo restante y el colector lo convierte con el reloj local), así
// que la igualdad exacta descartaba casi todo su histórico (C-21). El ruido observado es de
// menos de un segundo; dos ventanas de sesión distan 5 h y un reinicio anticipado mueve el
// instante horas, así que dos minutos no funden ventanas distintas ni ocultan anticipados.
const resetTolerance = 2 * time.Minute

// sameReset indica si dos instantes de reinicio son el mismo dentro de resetTolerance.
func sameReset(a, b time.Time) bool {
	d := a.Sub(b)
	return d >= -resetTolerance && d <= resetTolerance
}

// fullWindowMinObserved es la parte mínima de una sesión, en puntos de sesión, que hay que
// haber observado para contar como completa una ventana que llegó al 100 % (C-27). Una ventana
// rara vez se ve desde el 0 exacto: la primera lectura tras abrirse ya suele marcar algo
// (el 2026-12-10, un 5,5 %). Exigir el 0 dejaba sin ventanas completas a la cuenta que más se
// usa. Con 90, lo no observado es como mucho una décima parte de la ventana; el ratio no se
// sesga por ello, porque se calcula con lo semanal del mismo tramo observado.
const fullWindowMinObserved = 90.0

// sourceSignal acumula los pares de una sola fuente dentro de una ventana.
type sourceSignal struct {
	session, weekly float64
	// top es el mayor porcentaje de sesión leído en la ventana: dice si llegó al 100 %.
	top          float64
	since, until time.Time
}

// full indica si la ventana se gastó entera y se observó lo bastante para contarla así.
func (s sourceSignal) full() bool {
	return s.top >= 100-1e-9 && s.session >= fullWindowMinObserved-1e-9
}

type quotaReading struct {
	sample       model.Sample
	session      model.Window
	weekly       model.Window
	sessionReset time.Time
	weeklyReset  time.Time
}

// CalibratePointsPerWindow deriva puntos semanales por sesión completa del histórico
// de una cuenta. Pondera cada ventana por la fracción de sesión observada. Cada fuente se
// encadena por separado y cada ventana se calibra con una sola, la preferida según rank que la
// cubre.
func CalibratePointsPerWindow(history []model.Sample, rank SourceRank) WindowCalibration {
	result := WindowCalibration{State: NoSamples, Confidence: model.Unknown}
	if len(history) == 0 {
		return result
	}
	result.State = NoConsumption
	samples := append([]model.Sample(nil), history...)
	sort.SliceStable(samples, func(i, j int) bool {
		return samples[i].CapturedAt.Before(samples[j].CapturedAt)
	})
	type signal struct {
		// Instantes de reinicio de la primera lectura que abrió la ventana.
		sessionReset, weeklyReset time.Time
		bySource                  map[string]*sourceSignal
	}
	var ordered []*signal
	// Cada fuente encadena sus propias lecturas y se salta las de las demás (C-24): una
	// lectura de otra fuente intercalada ya no corta la cadena.
	before := map[string]quotaReading{}
	for _, sample := range samples {
		after, ok := readQuota(sample)
		if !ok {
			continue
		}
		previous := before[sample.Source]
		before[sample.Source] = after
		if !after.comparable(previous) {
			continue
		}
		session := after.session.UsedPercent - previous.session.UsedPercent
		weekly := after.weekly.UsedPercent - previous.weekly.UsedPercent
		if session <= 0 || weekly < 0 {
			continue
		}
		// Una lectura entra en la ventana conocida cuyos reinicios caen dentro de la
		// tolerancia y solo abre una nueva si no encaja en ninguna. Redondear a minutos
		// partiría en dos una ventana cuyo ruido cruza el límite de un minuto.
		var s *signal
		for _, known := range ordered {
			if sameReset(known.sessionReset, after.sessionReset) && sameReset(known.weeklyReset, after.weeklyReset) {
				s = known
				break
			}
		}
		if s == nil {
			s = &signal{sessionReset: after.sessionReset, weeklyReset: after.weeklyReset, bySource: map[string]*sourceSignal{}}
			ordered = append(ordered, s)
		}
		src := s.bySource[sample.Source]
		if src == nil {
			src = &sourceSignal{since: previous.sample.CapturedAt}
			s.bySource[sample.Source] = src
		}
		src.session += session
		src.weekly += weekly
		src.top = max(src.top, after.session.UsedPercent)
		src.until = sample.CapturedAt
	}

	var session, weekly, weightedMin, weightedMax float64
	for _, window := range ordered {
		// Dentro de una ventana no se mezclan fuentes: cuenta solo la preferida.
		s := window.bySource[preferredSource(window.bySource, rank)]
		ratio := s.weekly / (s.session / 100)
		if !(ratio >= 0 && ratio < math.Inf(1)) {
			continue
		}
		result.Windows++
		if s.full() {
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

// SourceRank ordena las fuentes de una misma cuenta para la calibración (C-24): en cada ventana
// cuenta solo la fuente de mayor valor que haya observado consumo en ella. El motor no sabe de
// dónde vienen los datos, así que el orden lo da quien llama; collect.CalibrationRank es el de
// los colectores. Un SourceRank nil vale lo mismo para todas las fuentes.
type SourceRank func(source string) int

// preferredSource elige la fuente de una ventana según rank; entre fuentes del mismo valor
// decide el nombre, para que el resultado no dependa del orden de un mapa. Solo llegan fuentes
// con al menos un par con consumo: una fuente con lecturas pero sin consumo observado en la
// ventana no la cubre y no desplaza a otra que sí lo observó.
func preferredSource(bySource map[string]*sourceSignal, rank SourceRank) string {
	value := func(source string) int {
		if rank == nil {
			return 0
		}
		return rank(source)
	}
	best := ""
	for source := range bySource {
		if best == "" || value(source) > value(best) || (value(source) == value(best) && source < best) {
			best = source
		}
	}
	return best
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
		!sameReset(r.weeklyReset, prev.weeklyReset) || !r.sessionReset.After(r.sample.CapturedAt) ||
		(r.sample.Plan != "" && prev.sample.Plan != "" && r.sample.Plan != prev.sample.Plan) {
		return false
	}
	// Una sesión inactiva aporta un cero observado si la nueva se abrió después de la lectura.
	return sameReset(r.sessionReset, prev.sessionReset) ||
		(!prev.session.Started && !r.sessionReset.Add(-r.session.Duration).Before(prev.sample.CapturedAt))
}
