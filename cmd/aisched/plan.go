package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
)

func planCommand(now func() time.Time, format *string) *cobra.Command {
	var accountID, mode string
	var restarts bool
	var maxWindows string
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
			if err := applyMaxWindowsPerDay(cmd, &c, maxWindows); err != nil {
				return err
			}
			return runPlan(cmd.Context(), cmd.OutOrStdout(), c, now, *format, accountID, options{restarts: restarts, restartsExplicit: cmd.Flags().Changed("redeem-restarts-week"), mode: mode})
		},
	}
	cmd.Flags().StringVar(&accountID, "account", "", "Planificar solo esta cuenta")
	cmd.Flags().BoolVar(&restarts, "redeem-restarts-week", false, "Fijar si canjear un reinicio arranca una semana nueva")
	cmd.Flags().StringVar(&mode, "mode", plan.Adaptive, "Ritmo: adaptativo, intensivo o equilibrado")
	addMaxWindowsPerDayFlag(cmd, &maxWindows)
	return cmd
}

const maxWindowsPerDayFlag = "max-windows-per-day"

func addMaxWindowsPerDayFlag(cmd *cobra.Command, value *string) {
	cmd.Flags().StringVar(value, maxWindowsPerDayFlag, "", "Fijar en `n` el techo diario de ventanas para esta ejecución y todas las cuentas")
}

func applyMaxWindowsPerDay(cmd *cobra.Command, c *config.Config, raw string) error {
	if !cmd.Flags().Changed(maxWindowsPerDayFlag) {
		return nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return fmt.Errorf("--%s: expected an integer of at least 1", maxWindowsPerDayFlag)
	}
	availability := plan.Defaults(model.Codex, time.Local).Availability
	if c.Availability != nil {
		availability = *c.Availability
	}
	if value < availability.WindowsPerDay {
		return fmt.Errorf("--%s: must be at least the effective windows_per_day (%d)", maxWindowsPerDayFlag, availability.WindowsPerDay)
	}
	availability.MaxWindowsPerDay = value
	c.Availability = &availability
	return nil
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
func buildPlans(ctx context.Context, c config.Config, now func() time.Time, accountID string, o options) ([]server.AccountPlan, error) {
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

func buildPlansWithStore(ctx context.Context, db *store.Store, c config.Config, now func() time.Time, accounts []model.Account, o options) ([]server.AccountPlan, error) {
	status, _, e := gather(ctx, db, c, now, nil, accounts)
	if e != nil {
		return nil, e
	}
	learned, e := learnFromHistory(ctx, db, c, c.EffectiveAccounts())
	if e != nil {
		return nil, e
	}
	plans := []server.AccountPlan{}
	for _, pr := range status.Providers {
		input := server.PlanInput{
			Account: pr.Account, Sample: pr.Sample, Inventory: pr.Inventory, Availability: c.Availability,
			Calibration: learned.pointsPerWindow[pr.Account.ID], Warnings: pr.Warnings, Events: pr.Events,
			WeeklyQuotaWarning: pr.WeeklyQuotaWarning,
			Auth:               pr.auth, Fallback: pr.Fallback, Failed: pr.Failed, RedeemRestartsWeek: o.restarts, Mode: o.mode,
		}
		if !o.restartsExplicit {
			redemption := learned.redemptionFor(pr.Account)
			input.Redemption = &redemption
		}
		var at time.Time
		if pr.Account.Policy == model.Maximize && pr.Sample != nil {
			history, err := db.History(ctx, pr.Account.ID, now().Add(-24*time.Hour))
			if err != nil {
				return nil, err
			}
			input.History, at = history, now()
		}
		plans = append(plans, server.BuildAccountPlan(at, time.Local, input))
	}
	server.SortByPriority(plans)
	return plans, nil
}

func writePlan(out io.Writer, plans []server.AccountPlan) {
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
		fmt.Fprintf(out, "  %s\n", ap.WindowPoints.Description())
		if ap.Redemption != nil {
			fmt.Fprintln(out, " ", ap.Redemption.Description())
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
		findes := "findes solo si hay cuota en juego"
		switch {
		case r.Params.WeekendMode == plan.WeekendNever:
			findes = "findes excluidos"
		case r.Params.WeekendsAvailable():
			findes = "findes incluidos"
		}
		fmt.Fprintf(out, "  Ritmo: %d ventanas al día entre %s, hasta %d si hay cuota en juego · %s\n",
			r.Params.WindowsPerDay, availabilityHours(r.Params), r.Params.MaxWindowsPerDay, findes)
	}
}

func availabilityHours(p plan.Params) string {
	format := func(bands []plan.Band) string {
		hours := make([]string, 0, len(bands))
		for _, band := range bands {
			hours = append(hours, time.Time{}.Add(band.Start).Format("15:04")+"–"+time.Time{}.Add(band.End).Format("15:04"))
		}
		return strings.Join(hours, " y ")
	}
	base := p.Bands[time.Monday]
	names := [...]string{"dom", "lun", "mar", "mié", "jue", "vie", "sáb"}
	var groups []string
	var seen [7]bool
	for i := 0; i < len(names); i++ {
		day := time.Weekday((i + 1) % len(names))
		if seen[day] {
			continue
		}
		bands := p.Bands[day]
		var days []string
		for j := i; j < len(names); j++ {
			other := time.Weekday((j + 1) % len(names))
			if slices.Equal(bands, p.Bands[other]) {
				seen[other] = true
				days = append(days, names[other])
			}
		}
		if len(days) == len(names) {
			return format(base)
		}
		groups = append(groups, strings.Join(days, ", ")+" "+format(bands))
	}
	return strings.Join(groups, " · ")
}
