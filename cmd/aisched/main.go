package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/eldodas/aisched/internal/buildinfo"
	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
	"github.com/spf13/cobra"
)

func main() {
	ensureToolPath()
	if runCommand(newCommand(time.Now)) != nil {
		os.Exit(1)
	}
}

func runCommand(cmd *cobra.Command) error {
	err := cmd.Execute()
	if err != nil {
		if _, writeErr := fmt.Fprintln(cmd.ErrOrStderr(), err); writeErr != nil {
			fmt.Fprintln(os.Stderr, err)
			fmt.Fprintln(os.Stderr, writeErr)
		}
	}
	return err
}

func newCommand(now func() time.Time) *cobra.Command {
	root := &cobra.Command{Use: "aisched", Short: "Monitor de cuotas de Codex y Claude", SilenceUsage: true, SilenceErrors: true}
	var format string
	root.PersistentFlags().StringVar(&format, "format", "text", "Formato: text o json")
	root.PersistentFlags().Var(&logFileFlag{root: root}, "log-file", "Ruta para stdout y stderr, con rotación a 1 MiB")
	for _, name := range []string{"status", "collect"} {
		var since, accountID string
		cmd := &cobra.Command{Use: name, Short: map[string]string{"status": "Mostrar cuotas e inventario con procedencia", "collect": "Acumular muestras de forma idempotente (cron)"}[name], Args: cobra.NoArgs}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			if format != "text" && format != "json" {
				return fmt.Errorf("format must be text or json")
			}
			var start *time.Time
			if since != "" {
				t, e := time.Parse(time.RFC3339, since)
				if e != nil {
					return fmt.Errorf("since must be RFC3339")
				}
				start = &t
			}
			c, e := config.Load()
			if e != nil {
				return e
			}
			return run(cmd.Context(), cmd.OutOrStdout(), c, now, format, start, accountID, name == "status")
		}
		if name == "status" {
			cmd.Flags().StringVar(&accountID, "account", "", "Mostrar solo esta cuenta")
		}
		if name == "collect" {
			cmd.Flags().StringVar(&since, "since", "", "Importar rollouts desde una fecha RFC3339")
		}
		root.AddCommand(cmd)
	}
	root.AddCommand(&cobra.Command{
		Use: "version", Short: "Mostrar la identificación de esta compilación", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), buildinfo.Current())
			return err
		},
	})
	root.AddCommand(planCommand(now, &format))
	root.AddCommand(archiveCommand(now, &format))
	root.AddCommand(serveCommand(now))
	root.AddCommand(notifyCommand(now))
	return root
}

type statusReport struct {
	CapturedAt time.Time        `json:"reported_at"`
	Providers  []providerReport `json:"providers"`
	Inserted   int              `json:"inserted"`
}

type providerReport struct {
	collect.Result
	auth                *store.AuthEvent
	Account             model.Account                `json:"account"`
	WindowPoints        *server.WindowPoints         `json:"window_points,omitempty"`
	Redemption          *server.RedemptionProvenance `json:"redeem_restarts_week,omitempty"`
	Budget              *weeklyBudget                `json:"weekly_budget,omitempty"`
	AgeSeconds          *float64                     `json:"age_seconds"`
	InventoryAgeSeconds *float64                     `json:"inventory_age_seconds"`
	Events              []engine.QuotaEvent          `json:"events,omitempty"`
}

type weeklyBudget struct {
	UsedPoints              *float64         `json:"used_points"`
	ReservedPoints          *float64         `json:"reserved_points"`
	SurplusPoints           *float64         `json:"surplus_points"`
	ConfigurationIncomplete bool             `json:"configuration_incomplete"`
	Source                  string           `json:"source,omitempty"`
	CapturedAt              *time.Time       `json:"captured_at,omitempty"`
	Confidence              model.Confidence `json:"confidence"`
	Stale                   bool             `json:"stale"`
}

func selectAccounts(c config.Config, accountID string) ([]model.Account, error) {
	accounts := c.EffectiveAccounts()
	if accountID != "" {
		var selected []model.Account
		for _, account := range accounts {
			if account.ID == accountID {
				selected = append(selected, account)
			}
		}
		if len(selected) == 0 {
			return nil, fmt.Errorf("unknown account %q; check config.toml", accountID)
		}
		accounts = selected
	}
	return accounts, nil
}

func run(ctx context.Context, out io.Writer, c config.Config, now func() time.Time, format string, since *time.Time, accountID string, status bool) error {
	accounts, e := selectAccounts(c, accountID)
	if e != nil {
		return e
	}
	db, e := store.Open(c.DB)
	if e != nil {
		return e
	}
	defer db.Close()
	report, failed, e := gather(ctx, db, c, now, since, accounts)
	if e != nil {
		return e
	}
	if status {
		learned, err := learnFromHistory(ctx, db, c, c.EffectiveAccounts())
		if err != nil {
			return err
		}
		for i := range report.Providers {
			pr := &report.Providers[i]
			_, points := server.AccountParams(pr.Account, learned.pointsPerWindow[pr.Account.ID], time.Local)
			pr.WindowPoints = &points
			redemption := learned.redemptionFor(pr.Account)
			pr.Redemption = &redemption
		}
	}
	if format == "json" {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if e = enc.Encode(report); e != nil {
			return e
		}
	} else {
		writeText(out, report)
	}
	if failed {
		return fmt.Errorf("one or more accounts unavailable; review source diagnostics")
	}
	return nil
}

// gather consulta las fuentes de cada cuenta, persiste lo observado y devuelve el estado.
func gather(ctx context.Context, db *store.Store, c config.Config, now func() time.Time, since *time.Time, accounts []model.Account) (statusReport, bool, error) {
	// Los periodos de espera tras un 429 se comparten entre procesos (serve, notify, CLI).
	collect.SetCooldownDir(filepath.Dir(c.DB))
	report := statusReport{CapturedAt: now(), Providers: []providerReport{}}
	failed := false
	for _, account := range accounts {
		resolver := collect.Resolver{Now: now, Cache: db}
		var historyImport []model.Sample
		var importErr error
		switch account.Provider {
		case model.Codex:
			sessions := c.Sessions
			if account.ConfigDir != "" {
				sessions = filepath.Join(account.ConfigDir, "sessions")
			}
			local := collect.CodexRollout{Now: now, Root: sessions, Freshness: c.Freshness, AccountID: account.ID, Projects: account.Projects}
			resolver.CodexAPI = collect.CodexAPI{Now: now, Enabled: c.AllowCodexAPI, AuthPath: c.Auth, Timeout: c.Timeout, AccountID: account.ID, ConfigDir: account.ConfigDir}
			resolver.CodexLocal = local
			if since != nil {
				historyImport, importErr = local.Since(ctx, *since)
			}
		case model.Claude:
			resolver.ClaudeLocal = collect.ClaudeSnapshot{Now: now, Path: account.Snapshot, Freshness: c.Freshness, AccountID: account.ID}
			resolver.ClaudeAPI = collect.ClaudeAPI{Now: now, Enabled: c.AllowClaudeAPI, Timeout: c.Timeout, AccountID: account.ID, ConfigDir: account.ConfigDir}
		}
		result := resolver.Resolve(ctx, account)
		auth, err := observeAuth(ctx, db, account.ID, result, now())
		if err != nil {
			return report, failed, err
		}
		if importErr != nil {
			result.Warnings = append(result.Warnings, importErr.Error())
			result.Failed = true
		}
		var events []engine.QuotaEvent
		inserted, err := db.AppendObserved(ctx, account.ID, func(history []model.Sample) []model.Sample {
			var observations []model.Sample
			observations, events = observeAccount(&result, history, append(historyImport, result.Observations...), now)
			return observations
		})
		if err != nil {
			return report, failed, err
		}
		report.Inserted += inserted
		pr := providerReport{Result: result, Account: account, Events: events, auth: auth}
		if account.Policy == model.Mixed {
			pr.Budget = budgetFor(account, result.Sample)
		}
		if result.Sample != nil {
			age := collect.Age(report.CapturedAt, result.Sample.CapturedAt).Seconds()
			pr.AgeSeconds = &age
		}
		if result.Inventory != nil {
			age := collect.Age(report.CapturedAt, result.Inventory.CapturedAt).Seconds()
			pr.InventoryAgeSeconds = &age
		}
		report.Providers = append(report.Providers, pr)
		failed = failed || result.Failed
	}
	return report, failed, nil
}

func writeText(out io.Writer, report statusReport) {
	fmt.Fprintf(out, "Muestras nuevas: %d\n", report.Inserted)
	for _, p := range report.Providers {
		fmt.Fprintf(out, "\n%s (%s) · política=%s\n", p.Account.ID, p.Provider, p.Account.Policy)
		if p.WindowPoints != nil {
			fmt.Fprintf(out, "  %s\n", p.WindowPoints.Description())
		}
		if p.Redemption != nil {
			fmt.Fprintln(out, " ", p.Redemption.Description())
		}
		if p.Sample != nil {
			s := p.Sample
			fmt.Fprintf(out, "  %s · %s · antigüedad %s · obsoleta=%t · plan=%s\n", s.Source, s.Confidence, collect.Age(report.CapturedAt, s.CapturedAt).Round(time.Second), s.Stale, unknown(s.Plan))
			for _, w := range s.Windows {
				fmt.Fprintf(out, "  %s/%s: %.2f%% · iniciada=%t · fuente=%s · antigüedad=%s", w.Kind, w.Scope, w.UsedPercent, w.Started, w.Source, collect.Age(report.CapturedAt, w.CapturedAt).Round(time.Second))
				if w.Stale {
					fmt.Fprint(out, " · obsoleta=true")
				}
				if reset, ok := w.ResetsAt(); ok {
					fmt.Fprintf(out, " · reinicio %s (local) / %s (UTC)", reset.Local().Format(time.RFC3339), reset.UTC().Format(time.RFC3339))
				} else {
					fmt.Fprint(out, " · reinicio desconocido")
				}
				fmt.Fprintln(out)
			}
		} else {
			fmt.Fprintln(out, "  Cuota desconocida")
		}
		if b := p.Budget; b != nil {
			fmt.Fprintf(out, " Consumo semanal: %s · reserva: %s · excedente disponible: %s", points(b.UsedPoints), points(b.ReservedPoints), points(b.SurplusPoints))
			if b.ConfigurationIncomplete {
				fmt.Fprint(out, " · configuración incompleta (falta reserved_points)")
			}
			if b.CapturedAt != nil {
				fmt.Fprintf(out, " · fuente=%s · %s · antigüedad %s · obsoleta=%t", b.Source, b.Confidence, collect.Age(report.CapturedAt, *b.CapturedAt).Round(time.Second), b.Stale)
			}
			fmt.Fprintln(out)
		}
		if p.Inventory != nil {
			inv := p.Inventory
			fmt.Fprintf(out, "  Inventario: fuente=%s · %s · antigüedad=%s · obsoleta=%t · disponibles=%s · aplicables=%s", inv.Source, inv.Confidence, collect.Age(report.CapturedAt, inv.CapturedAt).Round(time.Second), inv.Stale, number(inv.AvailableCount), number(inv.ApplicableAvailableCount))
			if p.InventoryRetryAt != nil {
				fmt.Fprintf(out, " · captura=%s", inv.CapturedAt.Local().Format(time.RFC3339))
			}
			writeInventoryWait(out, p.InventoryRetryAt)
			for _, r := range inv.ResetCredits {
				fmt.Fprintf(out, "    %s · %s · estado=%s · caduca %s (local) / %s (UTC) · usable_now=%s\n", r.ID, r.Title, r.Status, r.ExpiresAt.Local().Format(time.RFC3339), r.ExpiresAt.UTC().Format(time.RFC3339), boolean(r.UsableNow))
			}
		} else {
			fmt.Fprint(out, "  Inventario desconocido")
			writeInventoryWait(out, p.InventoryRetryAt)
		}
		if p.WeeklyQuotaWarning != "" {
			fmt.Fprintln(out, "  Aviso:", p.WeeklyQuotaWarning)
		}
		for _, warning := range p.Warnings {
			fmt.Fprintln(out, "  Aviso:", warning)
		}
	}
}

func writeInventoryWait(out io.Writer, retryAt *time.Time) {
	if retryAt != nil {
		fmt.Fprintf(out, " · en espera por 429 hasta las %s", retryAt.Local().Format("15:04"))
	}
	fmt.Fprintln(out)
}

func budgetFor(account model.Account, sample *model.Sample) *weeklyBudget {
	b := &weeklyBudget{ReservedPoints: account.ReservedPoints, ConfigurationIncomplete: account.ReservedPoints == nil, Confidence: model.Unknown}
	if sample != nil {
		for _, w := range sample.Windows {
			if w.Kind != model.Weekly || w.Scope != "all" {
				continue
			}
			b.UsedPoints = &w.UsedPercent
			b.Source = w.Source
			b.CapturedAt = &w.CapturedAt
			b.Confidence = sample.Confidence
			b.Stale = sample.Stale || w.Stale || sample.PendingWeeklyReset && w.CapturedAt.Before(sample.CapturedAt)
			if account.ReservedPoints != nil && !b.Stale {
				surplus := math.Max(0, 100-w.UsedPercent-*account.ReservedPoints)
				b.SurplusPoints = &surplus
			}
			break
		}
	}
	return b
}

func points(value *float64) string {
	if value == nil {
		return "desconocido"
	}
	return fmt.Sprintf("%.2f puntos", *value)
}

func unknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func number(n *int) string {
	if n == nil {
		return "unknown"
	}
	return fmt.Sprint(*n)
}

func boolean(v *bool) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprint(*v)
}
