package collect

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type Cache interface {
	Latest(context.Context, string) (model.Sample, error)
}

type InventoryCache interface {
	LatestInventory(context.Context, string) (model.Sample, error)
}

type Resolver struct {
	Now         Clock
	Cache       Cache
	CodexAPI    Source
	CodexLocal  Source
	ClaudeLocal Source
	ClaudeAPI   Source
}

type Result struct {
	Provider           model.Provider `json:"provider"`
	Sample             *model.Sample  `json:"sample"`
	Inventory          *model.Sample  `json:"inventory,omitempty"`
	InventoryRetryAt   *time.Time     `json:"inventory_retry_at,omitempty"`
	AuthError          *AuthError     `json:"-"`
	AuthSample         *model.Sample  `json:"-"`
	Observations       []model.Sample `json:"-"`
	WeeklyQuotaWarning string         `json:"weekly_quota_warning,omitempty"`
	Warnings           []string       `json:"warnings"`
	FromCache          bool           `json:"from_cache"`
	Fallback           bool           `json:"fallback,omitempty"`
	Failed             bool           `json:"failed"`
}

func (r Resolver) Resolve(ctx context.Context, account model.Account) Result {
	p := account.Provider
	out := Result{Provider: p, Warnings: []string{}}
	localCanConfirmAuth := true
	attempt := func(source Source, api bool) *model.Sample {
		if source == nil {
			return nil
		}
		s, e := source.Collect(ctx)
		if e != nil {
			var auth *AuthError
			if errors.As(e, &auth) {
				// Los diagnósticos de autenticación usan una fuente fija y mensajes propios.
				safe := &AuthError{Source: string(p) + "-api", Expired: auth.Expired, MissingScope: auth.MissingScope}
				if p == model.Claude && auth.login != "" {
					safe.login = claudeLogin(account.ConfigDir)
				}
				out.AuthError = safe
				out.AuthSample = nil
				out.Warnings = append(out.Warnings, safe.Error())
				return nil
			}
			var unavailable *SourceUnavailable
			if errors.As(e, &unavailable) {
				if !unavailable.RetryAt.IsZero() {
					out.InventoryRetryAt = &unavailable.RetryAt
				}
			}
			if api {
				localCanConfirmAuth = unavailable != nil && unavailable.Reason == internalAPIDisabled
			}
			out.Warnings = append(out.Warnings, e.Error())
			return nil
		}
		if api {
			localCanConfirmAuth = false
		}
		if e = s.Validate(); e != nil || s.Provider != p || s.AccountID != account.ID {
			out.Warnings = append(out.Warnings, "invalid source sample; refresh or update the collector")
			return nil
		}
		if out.AuthError == nil && (api || localCanConfirmAuth) && !s.Stale && len(s.Windows) > 0 {
			out.AuthSample = &s
		}
		out.Observations = append(out.Observations, s)
		out.Warnings = append(out.Warnings, s.Warnings...)
		if s.InventoryKnown {
			copy := inventoryOnly(s)
			out.Inventory = &copy
		}
		return &s
	}
	if p == model.Codex {
		out.Sample = attempt(r.CodexAPI, true)
		if out.Sample == nil || len(out.Sample.Windows) == 0 {
			out.Sample = attempt(r.CodexLocal, false)
		}
	} else {
		out.Sample = attempt(r.ClaudeAPI, true)
		if out.Sample == nil || len(out.Sample.Windows) == 0 {
			reason := "claude-api: source not configured"
			if out.Sample != nil {
				reason = "claude-api: usage windows not reported"
			} else if len(out.Warnings) > 0 {
				reason = out.Warnings[len(out.Warnings)-1]
			}
			out.Sample = attempt(r.ClaudeLocal, false)
			if out.Sample != nil && len(out.Sample.Windows) > 0 {
				out.Fallback = true
				out.Warnings = append(out.Warnings, "claude-hud fallback: "+reason)
			}
		}
	}
	if out.Sample != nil && len(out.Sample.Windows) == 0 {
		out.Warnings = append(out.Warnings, "usage windows not reported; refresh the provider session")
		out.Sample = nil
	}
	if out.Sample == nil {
		out.Failed = true
		if r.Cache != nil {
			s, e := r.Cache.Latest(ctx, account.ID)
			if e == nil && s.Provider == p && s.AccountID == account.ID {
				out.Sample = &s
				out.FromCache = true
				out.Sample.Stale = true
				if p == model.Claude {
					out.Sample.AvailableCount = nil
					out.Sample.ApplicableAvailableCount = nil
				}
				if s.InventoryKnown && out.Inventory == nil && out.InventoryRetryAt == nil {
					copy := cachedInventory(s)
					out.Inventory = &copy
				}
			}
		}
		if out.Sample == nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s: no known usage; open a provider session or explicitly enable its API", p))
		}
	}
	// La antigüedad es la captura original, también cuando se restaura desde SQLite.
	if out.Inventory == nil {
		if cache, ok := r.Cache.(InventoryCache); ok {
			if s, e := cache.LatestInventory(ctx, account.ID); e == nil && s.Provider == p && s.AccountID == account.ID {
				copy := cachedInventory(s)
				out.Inventory = &copy
			}
		}
	}
	if out.Inventory == nil && out.InventoryRetryAt != nil && out.FromCache && out.Sample.InventoryKnown {
		copy := cachedInventory(*out.Sample)
		out.Inventory = &copy
	}
	if out.Inventory == nil {
		out.Warnings = append(out.Warnings, "reset inventory unknown; explicitly enable provider API to refresh it")
	}
	return out
}

func Age(now, captured time.Time) time.Duration {
	d := now.Sub(captured)
	if d < 0 {
		return 0
	}
	return d
}

func inventoryOnly(s model.Sample) model.Sample {
	s = s.Clone()
	s.Windows = nil
	s.Tokens = nil
	s.SevenDayBreakdown = nil
	s.Credits = nil
	return s
}

func cachedInventory(s model.Sample) model.Sample {
	s = inventoryOnly(s)
	s.Stale = true
	if s.Provider == model.Claude {
		s.AvailableCount = nil
		s.ApplicableAvailableCount = nil
	}
	return s
}
