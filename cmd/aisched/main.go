package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
	"github.com/spf13/cobra"
)

func main() {
	if err := newCommand(time.Now).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newCommand(now func() time.Time) *cobra.Command {
	root := &cobra.Command{Use: "aisched", Short: "Monitor de cuotas de Codex y Claude", SilenceUsage: true, SilenceErrors: true}
	var format string
	root.PersistentFlags().StringVar(&format, "format", "text", "Formato: text o json")
	for _, name := range []string{"status", "collect"} {
		var since string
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
			return run(cmd.Context(), cmd.OutOrStdout(), c, now, cmd.Name(), format, start)
		}
		if name == "collect" {
			cmd.Flags().StringVar(&since, "since", "", "Importar rollouts desde una fecha RFC3339")
		}
		root.AddCommand(cmd)
	}
	return root
}

type statusReport struct {
	CapturedAt time.Time        `json:"reported_at"`
	Providers  []providerReport `json:"providers"`
	Inserted   int              `json:"inserted"`
}

type providerReport struct {
	collect.Result
	AgeSeconds          *float64 `json:"age_seconds"`
	InventoryAgeSeconds *float64 `json:"inventory_age_seconds"`
}

func run(ctx context.Context, out io.Writer, c config.Config, now func() time.Time, command, format string, since *time.Time) error {
	db, e := store.Open(c.DB)
	if e != nil {
		return e
	}
	defer db.Close()
	local := collect.CodexRollout{Now: now, Root: c.Sessions, Freshness: c.Freshness}
	resolver := collect.Resolver{Now: now, Cache: db, CodexAPI: collect.CodexAPI{Now: now, Enabled: c.AllowCodexAPI, AuthPath: c.Auth, Timeout: c.Timeout}, CodexLocal: local, ClaudeLocal: collect.ClaudeSnapshot{Now: now, Path: c.Snapshot, Freshness: c.Freshness}, ClaudeAPI: collect.ClaudeAPI{Now: now, Enabled: c.AllowClaudeAPI, Timeout: c.Timeout}}
	report := statusReport{CapturedAt: now(), Providers: []providerReport{}}
	failed := false
	if since != nil {
		history, e := local.Since(ctx, *since)
		if e != nil {
			return e
		}
		for _, s := range history {
			added, e := db.Append(ctx, s)
			if e != nil {
				return e
			}
			if added {
				report.Inserted++
			}
		}
	}
	for _, p := range []model.Provider{model.Codex, model.Claude} {
		result := resolver.Resolve(ctx, p)
		for _, s := range result.Observations {
			added, e := db.Append(ctx, s)
			if e != nil {
				return e
			}
			if added {
				report.Inserted++
			}
		}
		if result.Sample != nil {
			history, e := db.History(ctx, p, time.Time{})
			if e != nil {
				return e
			}
			monitor := engine.NewMonitor(now)
			// El respaldo de inventario no sustituye las ventanas del snapshot preferente.
			for _, s := range history {
				if len(s.Windows) > 0 && s.CapturedAt.Before(result.Sample.CapturedAt) {
					monitor.Observe(s)
				}
			}
			published := monitor.Observe(*result.Sample)
			published.Stale = result.Sample.Stale
			result.Sample = &published
			if published.PendingWeeklyReset {
				result.Warnings = append(result.Warnings, "weekly reset awaiting a second compatible reading; previous weekly value retained with its original capture time")
			}
		}
		pr := providerReport{Result: result}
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
		return fmt.Errorf("one or more providers unavailable; review source diagnostics")
	}
	return nil
}

func writeText(out io.Writer, report statusReport) {
	fmt.Fprintf(out, "Muestras nuevas: %d\n", report.Inserted)
	for _, p := range report.Providers {
		fmt.Fprintf(out, "\n%s\n", p.Provider)
		if p.Sample != nil {
			s := p.Sample
			fmt.Fprintf(out, "  %s · %s · antigüedad %s · obsoleta=%t · plan=%s\n", s.Source, s.Confidence, collect.Age(report.CapturedAt, s.CapturedAt).Round(time.Second), s.Stale, unknown(s.Plan))
			for _, w := range s.Windows {
				fmt.Fprintf(out, "  %s/%s: %.2f%% · iniciada=%t · fuente=%s · antigüedad=%s", w.Kind, w.Scope, w.UsedPercent, w.Started, w.Source, collect.Age(report.CapturedAt, w.CapturedAt).Round(time.Second))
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
		if p.Inventory != nil {
			inv := p.Inventory
			fmt.Fprintf(out, "  Inventario: fuente=%s · %s · antigüedad=%s · obsoleta=%t · disponibles=%s · aplicables=%s\n", inv.Source, inv.Confidence, collect.Age(report.CapturedAt, inv.CapturedAt).Round(time.Second), inv.Stale, number(inv.AvailableCount), number(inv.ApplicableAvailableCount))
			for _, r := range inv.ResetCredits {
				fmt.Fprintf(out, "    %s · %s · estado=%s · caduca %s (local) / %s (UTC) · usable_now=%s\n", r.ID, r.Title, r.Status, r.ExpiresAt.Local().Format(time.RFC3339), r.ExpiresAt.UTC().Format(time.RFC3339), boolean(r.UsableNow))
			}
		} else {
			fmt.Fprintln(out, "  Inventario desconocido")
		}
		for _, warning := range p.Warnings {
			fmt.Fprintln(out, "  Aviso:", warning)
		}
	}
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
