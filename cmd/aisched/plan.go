package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

func planCommand(now func() time.Time, format *string) *cobra.Command {
	var accountID, mode string
	var restarts bool
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Qué hacer ahora: objetivo del día, capacidad en riesgo y reinicios",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if *format != "text" && *format != "json" {
				return fmt.Errorf("format must be text or json")
			}
			c, e := config.Load()
			if e != nil {
				return e
			}
			if err := validMode(mode); err != nil {
				return err
			}
			return runPlan(cmd.Context(), cmd.OutOrStdout(), c, now, *format, accountID, options{restarts: restarts, restartsExplicit: cmd.Flags().Changed("redeem-restarts-week"), mode: mode})
		},
	}
	cmd.Flags().StringVar(&accountID, "account", "", "Planificar solo esta cuenta")
	cmd.Flags().BoolVar(&restarts, "redeem-restarts-week", false, "Fijar si canjear un reinicio arranca una semana nueva")
	cmd.Flags().StringVar(&mode, "mode", plan.Adaptive, "Ritmo: adaptativo, intensivo o equilibrado")
	return cmd
}

// options son los ajustes del motor elegidos por el usuario.
type options struct {
	restarts         bool
	restartsExplicit bool
	mode             string
}

func validMode(m string) error {
	switch m {
	case plan.Adaptive, plan.Intensive, plan.Balanced:
		return nil
	}
	return fmt.Errorf("mode must be adaptativo, intensivo or equilibrado")
}

type accountPlan struct {
	Account      model.Account         `json:"account"`
	WindowPoints windowPoints          `json:"window_points"`
	Redemption   *redemptionProvenance `json:"redeem_restarts_week,omitempty"`
	Windows      []model.Window        `json:"windows"`
	Source       string                `json:"source,omitempty"`
	CapturedAt   *time.Time            `json:"captured_at,omitempty"`
	Fallback     bool                  `json:"fallback,omitempty"`
	Warnings     []string              `json:"warnings"`
	Events       []engine.QuotaEvent   `json:"events,omitempty"`
	Report       *plan.Report          `json:"report,omitempty"`
	Rate         plan.Rate             `json:"session_rate"`
	Skipped      string                `json:"skipped,omitempty"`

	sampleConfidence model.Confidence
	inventory        *model.Sample
	quotaReadOK      bool
	auth             *store.AuthEvent
}

func runPlan(ctx context.Context, out io.Writer, c config.Config, now func() time.Time, format, accountID string, o options) error {
	plans, e := buildPlans(ctx, c, now, accountID, o)
	if e != nil {
		return e
	}
	if format == "json" {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(plans)
	}
	writePlan(out, plans)
	return nil
}

// buildPlans recoge el estado de cada cuenta, lo persiste y ejecuta el motor.
func buildPlans(ctx context.Context, c config.Config, now func() time.Time, accountID string, o options) ([]accountPlan, error) {
	accounts, e := selectAccounts(c, accountID)
	if e != nil {
		return nil, e
	}
	db, e := store.Open(c.DB)
	if e != nil {
		return nil, e
	}
	defer db.Close()
	return buildPlansWithStore(ctx, db, c, now, accounts, o)
}

func buildPlansWithStore(ctx context.Context, db *store.Store, c config.Config, now func() time.Time, accounts []model.Account, o options) ([]accountPlan, error) {
	status, _, e := gather(ctx, db, c, now, nil, accounts)
	if e != nil {
		return nil, e
	}
	learned, e := learnFromHistory(ctx, db, c, c.EffectiveAccounts())
	if e != nil {
		return nil, e
	}
	plans := []accountPlan{}
	for _, pr := range status.Providers {
		p, points := accountParams(pr.Account, learned.pointsPerWindow[pr.Account.ID])
		ap := accountPlan{Account: pr.Account, WindowPoints: points, Warnings: pr.Warnings, Fallback: pr.Fallback, Events: pr.Events, auth: pr.auth}
		ap.inventory = pr.Inventory
		if !o.restartsExplicit {
			redemption := learned.redemptionFor(pr.Account)
			ap.Redemption = &redemption
		}
		if pr.Sample != nil {
			ap.Windows, ap.Source, ap.CapturedAt = pr.Sample.Windows, pr.Sample.Source, &pr.Sample.CapturedAt
			ap.sampleConfidence = pr.Sample.Confidence
			ap.quotaReadOK = !pr.Failed && !pr.Sample.Stale
		}
		switch {
		case pr.Account.Policy != model.Maximize:
			ap.Skipped = "política mixta: el reparto entre reserva y excedente aún no está en el motor"
		case pr.Sample == nil:
			ap.Skipped = "sin datos de cuota; revisa `aisched status`"
		default:
			history, err := db.History(ctx, pr.Account.ID, now().Add(-24*time.Hour))
			if err != nil {
				return nil, err
			}
			st := stateFor(now(), pr.Sample, pr.Inventory, history)
			p.RedeemRestartsWeek = o.restarts
			if evidence := ap.Redemption; evidence != nil && evidence.Restarted != nil {
				p.RedeemRestartsWeek = *evidence.Restarted
				if evidence.Confidence == model.Confirmed {
					p.RedeemRestartsWeekVerified = evidence.ObservedAt
				}
			}
			if o.mode != "" {
				p.Mode = o.mode
			}
			r := plan.Analyze(st, p)
			weeklyKnown := false
			for _, w := range pr.Sample.Windows {
				if w.Kind == model.Weekly && w.Scope == "all" {
					weeklyKnown = true
					break
				}
			}
			if !weeklyKnown {
				r.Month = nil
			}
			ap.Report = &r
			ap.Rate = plan.RateOf(history, model.Session, "all")
		}
		plans = append(plans, ap)
	}
	sortByPriority(plans)
	return plans, nil
}

// sortByPriority deja primero la cuenta que antes pierde cuota: por gravedad del aviso y,
// a igualdad, por lo que antes vence. Es el orden que usan la web, el panel y los avisos.
func sortByPriority(plans []accountPlan) {
	rank := map[string]int{"urgente": 0, "accion": 1, "espera": 2, "info": 3, "ok": 4}
	deadline := func(ap accountPlan) time.Time {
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
		sev := func(ap accountPlan) int {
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

func writePlan(out io.Writer, plans []accountPlan) {
	clock := func(t time.Time) string { return t.Local().Format("15:04") }
	day := func(t time.Time) string {
		if t.IsZero() {
			return "ya pasó"
		}
		l := t.Local()
		return [...]string{"dom", "lun", "mar", "mié", "jue", "vie", "sáb"}[l.Weekday()] + " " + l.Format("2 15:04")
	}
	num := func(v float64) string { return strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1) }
	for i, ap := range plans {
		if i > 0 {
			fmt.Fprintln(out)
		}
		fmt.Fprintf(out, "%s (%s · %s)\n", ap.Account.ID, ap.Account.Provider, unknown(ap.Account.Plan))
		fmt.Fprintf(out, "  %s\n", ap.WindowPoints.description())
		if ap.Redemption != nil {
			fmt.Fprintln(out, " ", ap.Redemption.description())
		}
		if ap.Report == nil {
			fmt.Fprintf(out, "  %s\n", ap.Skipped)
			continue
		}
		r := ap.Report
		fmt.Fprintf(out, "  ▶ %s   [%s]\n    %s\n", r.Advice.Text, r.Advice.Severity, r.Advice.Why)
		fmt.Fprintf(out, "  Modo %s: %s\n", r.Mode, r.ModeReason)

		var slots []string
		for _, s := range r.Today.Slots {
			slots = append(slots, clock(s.Start)+"–"+clock(s.End))
		}
		done := "desconocido"
		if r.Today.Done != nil {
			done = num(*r.Today.Done) + " desde las " + clock(r.Today.DoneSince)
		}
		fmt.Fprintf(out, "  Hoy: objetivo %s pts · llevas %s · ventanas %s\n", num(r.Today.Target), done, strings.Join(slots, ", "))

		if r.Week.Started {
			fmt.Fprintf(out, "  Semana: usado %s · rescatable %s · perdido %s · reinicia %s\n",
				num(r.Week.Used), num(r.Week.Reachable), num(r.Week.Lost), day(r.Week.ResetsAt))
		} else {
			fmt.Fprintf(out, "  Semana: sin empezar · el reloj arranca con el primer uso\n")
		}
		if ap.Rate.PerHour != nil {
			fmt.Fprintf(out, "  Ritmo de la ventana de 5 h: %s %%/h (%d lecturas)\n", num(*ap.Rate.PerHour), ap.Rate.Samples)
		} else {
			fmt.Fprintf(out, "  Ritmo de la ventana de 5 h: sin dato (%s)\n", ap.Rate.Reason)
		}
		if len(r.Credits) > 0 {
			fmt.Fprintln(out, "  Reinicios:")
			for _, c := range r.Credits {
				fmt.Fprintf(out, "    %s · %s · valor %s\n", c.Title, c.Status, num(c.Value))
				if c.Status == plan.Unsalvable {
					fmt.Fprintf(out, "      caduca %s · ya no da tiempo a aprovecharlo\n", day(c.DeclaredExpiry))
					continue
				}
				fmt.Fprintf(out, "      canjear %s · sirve hasta %s (declara %s) · empezar a gastar como tarde %s\n",
					day(c.RedeemAt), day(c.UsefulExpiry), day(c.DeclaredExpiry), day(c.LatestStart))
			}
		}
		if !r.RedeemRestartsWeekVerified.IsZero() {
			fmt.Fprintf(out, "  supuesto: %s\n", r.Params.RedeemAssumption())
		} else if len(r.Credits) > 0 {
			fmt.Fprintf(out, "  supuesto: %s\n", r.Credits[0].Assumption)
		}
		if r.Month == nil {
			fmt.Fprintln(out, "  Mes: cuota semanal desconocida")
		} else {
			weeks := make([]string, 0, len(r.Month.Weeks))
			for i, week := range r.Month.Weeks {
				deadDays := "días muertos"
				if week.DeadDays == 1 {
					deadDays = "día muerto"
				}
				weeks = append(weeks, fmt.Sprintf("semana %d %s–%s, %s pts planificados, %s perdidos, %s heredados a la siguiente, %d %s",
					i+1, week.From.Format("02/01"), week.To.AddDate(0, 0, -1).Format("02/01"),
					num(week.Planned), num(week.Lost), num(week.Carryover), week.DeadDays, deadDays))
			}
			fmt.Fprintf(out, "  Mes: %s (estimado)\n", strings.Join(weeks, " · "))
		}
		franja := time.Time{}.Add(r.Params.DayStart).Format("15:04") + "–" + endHour(r.Params.DayEnd)
		findes := "findes solo si hay cuota en juego"
		if r.Params.Weekends {
			findes = "findes incluidos"
		}
		fmt.Fprintf(out, "  Ritmo: %d ventanas al día entre %s, hasta %d si hay cuota en juego · %s\n",
			r.Params.WindowsPerDay, franja, r.Params.MaxWindowsPerDay, findes)
	}
}

// endHour imprime la hora de cierre de la franja; 24 h es medianoche.
func endHour(d time.Duration) string {
	if d <= 0 {
		return "sin límite"
	}
	if d >= 24*time.Hour {
		return "00:00"
	}
	return time.Time{}.Add(d).Format("15:04")
}
