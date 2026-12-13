package server

import (
	"slices"
	"sort"
	"time"

	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

type AccountPlan struct {
	Account            model.Account         `json:"account"`
	WindowPoints       WindowPoints          `json:"window_points"`
	Redemption         *RedemptionProvenance `json:"redeem_restarts_week,omitempty"`
	Windows            []model.Window        `json:"windows"`
	Source             string                `json:"source,omitempty"`
	CapturedAt         *time.Time            `json:"captured_at,omitempty"`
	Fallback           bool                  `json:"fallback,omitempty"`
	AuthRequired       bool                  `json:"auth_required,omitempty"`
	WeeklyQuotaWarning string                `json:"weekly_quota_warning,omitempty"`
	Warnings           []string              `json:"warnings"`
	Events             []engine.QuotaEvent   `json:"events,omitempty"`
	Report             *plan.Report          `json:"report,omitempty"`
	Rate               plan.Rate             `json:"session_rate"`
	Skipped            string                `json:"skipped,omitempty"`

	sampleConfidence model.Confidence
	inventory        *model.Sample
	quotaReadOK      bool
	auth             *store.AuthEvent
}

// PlanInput reúne el estado observado y los parámetros de planificación de una cuenta.
type PlanInput struct {
	Account            model.Account
	Sample, Inventory  *model.Sample
	History            []model.Sample
	Calibration        plan.WindowCalibration
	Redemption         *RedemptionProvenance
	WeeklyQuotaWarning string
	Warnings           []string
	Events             []engine.QuotaEvent
	Auth               *store.AuthEvent
	Fallback, Failed   bool
	RedeemRestartsWeek bool
	Mode               string
	Availability       *plan.Availability
}

// BuildAccountPlan calcula el plan a partir del estado y el reloj proporcionados.
func BuildAccountPlan(now time.Time, location *time.Location, input PlanInput) AccountPlan {
	p, points := AccountParams(input.Account, input.Calibration, location)
	if input.Availability != nil {
		p.Availability = *input.Availability
	}
	ap := AccountPlan{
		Account: input.Account, WindowPoints: points, Redemption: input.Redemption,
		WeeklyQuotaWarning: input.WeeklyQuotaWarning, Warnings: input.Warnings, Fallback: input.Fallback, Events: input.Events,
		inventory: input.Inventory, auth: input.Auth,
		AuthRequired: input.Auth != nil && input.Auth.Status == store.AuthRequired,
	}
	if sample := input.Sample; sample != nil {
		ap.Windows, ap.Source, ap.CapturedAt = slices.Clone(sample.Windows), sample.Source, &sample.CapturedAt
		ap.sampleConfidence = sample.Confidence
		for i, w := range ap.Windows {
			ap.Windows[i].Confidence = windowConfidence(w.Source, sample.Source, sample.Confidence)
		}
		ap.quotaReadOK = !input.Failed && !sample.Stale
	}
	switch {
	case input.Account.Policy != model.Maximize:
		ap.Skipped = "política mixta: el reparto entre reserva y excedente aún no está en el motor"
	case input.Sample == nil:
		ap.Skipped = "sin datos de cuota; revisa `aisched status`"
	default:
		st := stateFor(now, input.Sample, input.Inventory, input.History)
		p.RedeemRestartsWeek = input.RedeemRestartsWeek
		if evidence := ap.Redemption; evidence != nil && evidence.Restarted != nil {
			p.RedeemRestartsWeek = *evidence.Restarted
			if evidence.Confidence == model.Confirmed {
				p.RedeemRestartsWeekVerified = evidence.ObservedAt
			}
		}
		if input.Mode != "" {
			p.Mode = input.Mode
		}
		r := plan.Analyze(st, p)
		weeklyKnown := false
		for _, w := range input.Sample.Windows {
			if w.Kind == model.Weekly && w.Scope == "all" {
				weeklyKnown = true
				break
			}
		}
		if !weeklyKnown {
			r.Month = nil
		}
		ap.Report = &r
		ap.Rate = plan.RateOf(input.History, model.Session, "all")
	}
	return ap
}

// SortByPriority deja primero la cuenta que antes pierde cuota: por gravedad del aviso y,
// a igualdad, por lo que antes vence. Es el orden que usan la web, el panel y los avisos.
func SortByPriority(plans []AccountPlan) {
	rank := map[string]int{"urgente": 0, "accion": 1, "espera": 2, "info": 3, "ok": 4}
	deadline := func(ap AccountPlan) time.Time {
		if ap.Report == nil {
			return time.Time{}.AddDate(9999, 0, 0)
		}
		best := time.Time{}.AddDate(9999, 0, 0)
		if w := ap.Report.Week; w.Started && !w.ResetsAt.IsZero() && w.ResetsAt.Before(best) {
			best = w.ResetsAt
		}
		for _, c := range ap.Report.Credits {
			if !c.LatestStart.IsZero() && c.LatestStart.Before(best) {
				best = c.LatestStart
			}
		}
		return best
	}
	sort.SliceStable(plans, func(i, j int) bool {
		// Una gravedad desconocida va al final, no al principio (el valor cero es «urgente»).
		sev := func(ap AccountPlan) int {
			if ap.Report == nil {
				return 9
			}
			if v, ok := rank[ap.Report.Advice.Severity]; ok {
				return v
			}
			return 9
		}
		si, sj := sev(plans[i]), sev(plans[j])
		if si != sj {
			return si < sj
		}
		return deadline(plans[i]).Before(deadline(plans[j]))
	})
}

// stateFor traduce la muestra resuelta al estado que necesita el motor.
func stateFor(now time.Time, sample, inventory *model.Sample, history []model.Sample) plan.State {
	st := plan.State{Now: now}
	var weeklyReset time.Time
	for _, w := range sample.Windows {
		if w.Scope != "all" {
			continue
		}
		reset, ok := w.ResetsAt()
		switch w.Kind {
		case model.Session:
			st.Session = plan.Session{Started: ok && w.Started, UsedPercent: w.UsedPercent, ResetsAt: reset}
		case model.Weekly:
			st.WeeklyStarted, st.WeeklyUsed, st.WeeklyReset = ok && w.Started, w.UsedPercent, reset
			weeklyReset = reset
		}
	}
	if inventory != nil {
		st.Credits = inventory.ResetCredits
	} else {
		st.Credits = sample.ResetCredits
	}
	st.DoneToday, st.DoneSince = doneToday(now, st.WeeklyUsed, weeklyReset, sample.Source, history)
	return st
}

// doneToday: puntos semanales consumidos desde la primera lectura de hoy en la misma
// semana. Solo cuenta lecturas de la misma fuente que la actual: mezclar fuentes mete
// datos viejos (ver invariante 4). Dos reinicios a menos de diez minutos son la misma
// semana: cada fuente redondea la hora a su manera. Desconocido sin dos lecturas de hoy.
func doneToday(now time.Time, current float64, reset time.Time, source string, history []model.Sample) (*float64, time.Time) {
	y, m, d := now.Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	sameWeek := func(r time.Time) bool {
		diff := r.Sub(reset)
		return diff > -10*time.Minute && diff < 10*time.Minute
	}
	var first *float64
	var firstAt time.Time
	count := 0
	for _, s := range history {
		if s.CapturedAt.Before(midnight) || s.Source != source {
			continue
		}
		for _, w := range s.Windows {
			if w.Kind != model.Weekly || w.Scope != "all" || w.Stale {
				continue
			}
			v := w.UsedPercent
			r, ok := w.ResetsAt()
			switch {
			case !ok || !w.Started:
				// Semana sin empezar esta mañana: todo lo gastado es de hoy.
				v = 0
			case !sameWeek(r):
				// Lectura de la semana anterior: la semana actual empezó hoy.
				v = 0
			}
			count++
			if first == nil || s.CapturedAt.Before(firstAt) {
				val := v
				first, firstAt = &val, s.CapturedAt
			}
		}
	}
	if first == nil || count < 2 {
		return nil, time.Time{}
	}
	done := current - *first
	if done < 0 {
		done = 0
	}
	return &done, firstAt
}
