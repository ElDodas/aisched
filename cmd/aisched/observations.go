package main

import (
	"sort"
	"time"

	"github.com/eldodas/aisched/internal/collect"
	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

type sampleKey struct {
	source string
	at     time.Time
}

type quotaWindow struct {
	kind  model.WindowKind
	scope string
}

func identity(s model.Sample) sampleKey {
	return sampleKey{s.Source, s.CapturedAt.UTC()}
}

func observeAccount(result *collect.Result, history, incoming []model.Sample, now func() time.Time) ([]model.Sample, []engine.QuotaEvent) {
	type observation struct {
		sample model.Sample
		new    bool
	}
	entries := make([]observation, 0, len(history)+len(incoming))
	for _, s := range history {
		if s.Provider == result.Provider {
			entries = append(entries, observation{sample: s})
		}
	}
	for _, s := range incoming {
		entries = append(entries, observation{sample: s, new: true})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].sample.CapturedAt.Before(entries[j].sample.CapturedAt)
	})

	monitor := engine.NewMonitor(now)
	seen := make(map[sampleKey]bool, len(entries))
	apiWindows := map[quotaWindow]model.Window{}
	var published, selected model.Sample
	var pendingWrites []model.Sample
	for _, entry := range entries {
		s := entry.sample
		key := identity(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(s.Windows) > 0 {
			var reason string
			published, reason = monitor.Record(s)
			s.DiscardReason = reason
			if reason == "" && s.Source == "claude-api" {
				for _, w := range published.Windows {
					if w.Source == s.Source {
						apiWindows[quotaWindow{w.Kind, w.Scope}] = w
					}
				}
			}
			if result.Sample != nil && key == identity(*result.Sample) {
				selected = published
				if reason != "" {
					result.Warnings = append(result.Warnings, s.Source+" discarded: "+reason)
				}
			}
		}
		if entry.new {
			pendingWrites = append(pendingWrites, s)
		}
	}
	events := monitor.RecentEvents(now())
	if result.Sample == nil {
		return pendingWrites, events
	}
	if (result.Sample.Source == "claude-api" || result.Sample.Source == "codex-api") && !result.FromCache && !selected.CapturedAt.IsZero() {
		published = selected
	}
	if published.CapturedAt.IsZero() {
		result.Sample = nil
		return pendingWrites, events
	}
	published.Stale = published.Stale || result.FromCache || identity(published) != identity(*result.Sample)
	if result.FromCache && published.Provider == model.Claude {
		published.AvailableCount = nil
		published.ApplicableAvailableCount = nil
	}
	if result.Fallback || result.FromCache && published.Source == "claude-hud" {
		for _, w := range published.Windows {
			delete(apiWindows, quotaWindow{w.Kind, w.Scope})
		}
		var retained []model.Window
		at := now()
		for _, w := range apiWindows {
			if reset, ok := w.ResetsAt(); ok && at.Before(reset) && !w.CapturedAt.After(at) {
				w.Stale = true
				retained = append(retained, w)
			}
		}
		sort.Slice(retained, func(i, j int) bool {
			if retained[i].Kind == retained[j].Kind {
				return retained[i].Scope < retained[j].Scope
			}
			return retained[i].Kind < retained[j].Kind
		})
		published.Windows = append(published.Windows, retained...)
	}
	if published.PendingWeeklyReset {
		result.Warnings = append(result.Warnings, "weekly usage awaiting a second compatible reading; previous weekly value retained with its original capture time")
	}
	result.WeeklyQuotaWarning = weeklyQuotaWarning(published, history, incoming)
	result.Sample = &published
	return pendingWrites, events
}

func weeklyQuotaWarning(s model.Sample, history, incoming []model.Sample) string {
	for _, w := range s.Windows {
		if w.Kind != model.Weekly || w.Scope != "all" {
			continue
		}
		var warning string
		switch {
		case s.WeeklyHUDRetained:
			warning = "Cuota semanal retenida: las instantáneas de claude-hud no se pueden ordenar en el tiempo."
		case w.Source == "claude-hud":
			warning = "Cuota semanal estimada: las instantáneas de claude-hud no se pueden ordenar en el tiempo."
		default:
			return ""
		}
		if reset, ok := w.ResetsAt(); ok {
			samples := append(append(make([]model.Sample, 0, len(history)+len(incoming)), history...), incoming...)
			for _, r := range plan.DetectRedemptions(samples) {
				if r.AccountID == s.AccountID && r.Provider == s.Provider && r.Restarted != nil &&
					r.WeeklyResetAfter.Round(time.Minute).Equal(reset.Round(time.Minute)) {
					return warning + " El valor puede ser anterior al canje."
				}
			}
		}
		return warning
	}
	return ""
}
