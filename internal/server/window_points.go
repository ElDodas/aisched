package server

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

type WindowPoints struct {
	Value       float64                 `json:"value"`
	Source      string                  `json:"source"`
	Confidence  model.Confidence        `json:"confidence"`
	Observation *plan.WindowCalibration `json:"observation,omitempty"`
}

func AccountParams(account model.Account, observed plan.WindowCalibration, location *time.Location) (plan.Params, WindowPoints) {
	p := plan.Defaults(account.Provider, location)
	points := WindowPoints{Value: p.PointsPerWindow, Source: "inherited_seed", Confidence: model.Estimated}
	switch {
	case account.PointsPerWindow != nil:
		points.Value, points.Source = *account.PointsPerWindow, "configuration"
	case observed.State == plan.ObservedSignal && observed.Points != nil && *observed.Points > 0 && *observed.Points < math.Inf(1):
		if observed.Interval == nil {
			observed.Confidence = model.Estimated
		}
		points.Value, points.Source = *observed.Points, "observation"
		points.Confidence, points.Observation = observed.Confidence, &observed
	case observed.State == plan.BelowResolution:
		points.Observation = &observed
	}
	p.PointsPerWindow = points.Value
	return p, points
}

func (p WindowPoints) Description() string {
	value := windowPointsDecimal(p.Value)
	var origin string
	switch p.Source {
	case "configuration":
		origin = "configuración"
	case "observation":
		o := p.Observation
		unit := "ventanas"
		if o.Windows == 1 {
			unit = "ventana"
		}
		origin = fmt.Sprintf("observación de %d %s desde %s",
			o.Windows, unit, o.Since.Local().Format("2006-01-02"))
		if o.Interval != nil {
			if o.Interval.Max != nil {
				origin += fmt.Sprintf(", entre %s y %s", windowPointsDecimal(o.Interval.Min), windowPointsDecimal(*o.Interval.Max))
			} else {
				origin += fmt.Sprintf(", desde %s, sin cota superior", windowPointsDecimal(o.Interval.Min))
			}
		}
		if o.ZeroWeeklyWindows > 0 {
			origin += fmt.Sprintf(", %d con incremento semanal cero", o.ZeroWeeklyWindows)
			if o.ZeroWeeklyWindows > o.Windows/2 {
				origin += ", confianza baja"
			}
		}
	case "inherited_seed":
		origin = "semilla heredada"
		if o := p.Observation; o != nil && o.State == plan.BelowResolution {
			origin += fmt.Sprintf(", señal insuficiente por redondeo del proveedor en %d ventanas", o.ZeroWeeklyWindows)
			if o.Interval != nil && o.Interval.Max != nil {
				origin += fmt.Sprintf(", cota superior observada %s", windowPointsDecimal(*o.Interval.Max))
			}
		}
	}
	if p.Confidence == model.Estimated {
		origin += ", estimado"
	}
	return fmt.Sprintf("%s pts por ventana (%s)", value, origin)
}

func windowPointsDecimal(value float64) string {
	return strings.Replace(fmt.Sprintf("%.1f", value), ".", ",", 1)
}
