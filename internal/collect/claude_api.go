package collect

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"

	"encoding/json"
	"github.com/eldodas/aisched/internal/unicode"
	"net/http"
	"os/exec"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type ClaudeAPI struct {
	Now         Clock
	AccountID   string
	ConfigDir   string
	Enabled     bool
	Client      *http.Client
	Timeout     time.Duration
	Credentials func(context.Context) ([]byte, error)
	Version     func(context.Context) (string, error)
}

// ClaudeKeychainService replica la regla documentada en RESEARCH.md §2.5.
func ClaudeKeychainService(configDir string) (string, error) {
	const service = "Claude Code-credentials"
	if configDir == "" {
		return service, nil
	}
	path, err := filepath.Abs(configDir)
	if err != nil {
		return "", unavailable("claude-api", "configuration directory unavailable", "set an absolute config_dir")
	}
	sum := sha256.Sum256([]byte(unicode.NFC(path)))
	return fmt.Sprintf("%s-%x", service, sum[:4]), nil
}

func KeychainCredentials(ctx context.Context) ([]byte, error) {
	return keychainCredentials(ctx, "")
}

func keychainCredentials(ctx context.Context, configDir string) ([]byte, error) {
	service, err := ClaudeKeychainService(configDir)
	if err != nil {
		return nil, err
	}
	b, err := exec.CommandContext(ctx, "security", "find-generic-password", "-s", service, "-w").Output()
	if err != nil {
		return nil, unavailable("claude-api", "Keychain credentials unavailable", "run "+claudeLogin(configDir)+" and allow Keychain access")
	}
	return b, nil
}

func claudeLogin(configDir string) string {
	return loginCommand("CLAUDE_CONFIG_DIR", configDir, "claude auth login")
}

func (c ClaudeAPI) Collect(ctx context.Context) (model.Sample, error) {
	if !c.Enabled {
		remedy := "set AISCHED_ALLOW_CLAUDE_API=true or allow_claude_api = true in config"
		if c.ConfigDir != "" {
			remedy += "; to sign in to this account, run " + claudeLogin(c.ConfigDir)
		}
		return model.Sample{}, unavailable("claude-api", "internal API disabled", remedy)
	}
	ctx, cancel := collectionContext(ctx, c.Timeout)
	defer cancel()
	cred := c.Credentials
	if cred == nil {
		cred = func(ctx context.Context) ([]byte, error) {
			return keychainCredentials(ctx, c.ConfigDir)
		}
	}
	b, e := cred(ctx)
	if e != nil {
		return model.Sample{}, unavailable("claude-api", "Keychain credentials unavailable", "run "+claudeLogin(c.ConfigDir)+" and allow Keychain access")
	}
	var a struct {
		OAuth struct {
			Token   string   `json:"accessToken"`
			Expires int64    `json:"expiresAt"`
			Scopes  []string `json:"scopes"`
			Plan    string   `json:"subscriptionType"`
		} `json:"claudeAiOauth"`
	}
	if decode(b, &a) != nil || a.OAuth.Token == "" {
		return model.Sample{}, unavailable("claude-api", "invalid Keychain credentials", "run "+claudeLogin(c.ConfigDir))
	}
	profile := false
	for _, s := range a.OAuth.Scopes {
		if s == "user:profile" {
			profile = true
		}
	}
	if !profile {
		return model.Sample{}, &AuthError{Source: "claude-api", MissingScope: true}
	}
	version := c.Version
	if version == nil {
		version = func(ctx context.Context) (string, error) {
			return DetectVersion(ctx, "claude")
		}
	}
	v, e := version(ctx)
	if e != nil {
		return model.Sample{}, e
	}
	if !safeVersion(v) {
		return model.Sample{}, unavailable("claude-api", "invalid CLI version", "update Claude Code")
	}
	now := c.Now()
	b, e = get(ctx, c.Client, c.Timeout, "https://api.anthropic.com/api/oauth/usage?cedar_ember=1", map[string]string{"Authorization": "Bearer " + a.OAuth.Token, "anthropic-beta": "oauth-2025-04-20", "User-Agent": "claude-cli/" + v + " (external, cli)"}, "claude-api", a.OAuth.Expires > 0 && now.UnixMilli() >= a.OAuth.Expires)
	if e != nil {
		return model.Sample{}, e
	}
	s, e := ParseClaudeAPI(b, now)
	s.Plan = a.OAuth.Plan
	// Sin esto, la muestra de una cuenta que no es la predeterminada salía como
	// personal-claude y el resolvedor la descartaba: la API no servía para esas cuentas.
	return bindAccount(s, e, c.AccountID)
}

func precise(p, v *float64) *float64 {
	if p != nil {
		return p
	}
	return v
}

func ParseClaudeAPI(b []byte, now time.Time) (model.Sample, error) {
	s := model.Sample{Provider: model.Claude, Source: "claude-api", CapturedAt: now.UTC(), Confidence: model.Confirmed}
	var v struct {
		Five   *claudeWindow `json:"five_hour"`
		Seven  *claudeWindow `json:"seven_day"`
		OAuth  *claudeWindow `json:"seven_day_oauth_apps"`
		Opus   *claudeWindow `json:"seven_day_opus"`
		Sonnet *claudeWindow `json:"seven_day_sonnet"`
		Limits *[]struct {
			Kind    string          `json:"kind"`
			Group   string          `json:"group"`
			Scope   json.RawMessage `json:"scope"`
			Percent *float64        `json:"percent"`
			Precise *float64        `json:"percent_precise"`
			Reset   flexTime        `json:"resets_at"`
			Active  *bool           `json:"is_active"`
		} `json:"limits"`
		Breakdown json.RawMessage `json:"seven_day_breakdown"`
		Cedar     *struct {
			Eligible bool   `json:"eligible"`
			Reason   string `json:"ineligible_reason"`
			Grants   []struct {
				ID       string    `json:"id"`
				Label    string    `json:"label"`
				Total    int       `json:"resets_total"`
				Left     int       `json:"resets_left"`
				Start    time.Time `json:"starts_at"`
				End      time.Time `json:"ends_at"`
				Clears   []string  `json:"clears"`
				Paused   bool      `json:"paused"`
				Usable   *bool     `json:"usable_now"`
				Requires *bool     `json:"use_requires_limit"`
			} `json:"grants"`
		} `json:"cedar_ember"`
	}
	if decode(b, &v) != nil {
		return model.Sample{}, unavailable(s.Source, "invalid API data", "update aisched")
	}
	if v.Cedar != nil && v.Cedar.Reason == "cli_version" {
		return model.Sample{}, unavailable(s.Source, "Claude rejected CLI version (cli_version)", "update Claude Code and retry")
	}
	add := func(w *claudeWindow, k model.WindowKind, scope string) {
		if w == nil {
			return
		}
		used := precise(w.Precise, w.Utilization)
		if used == nil {
			return
		}
		d := 7 * 24 * time.Hour
		if k == model.Session {
			d = 5 * time.Hour
		}
		s.Windows = append(s.Windows, model.NewWindow(k, scope, *used, d, w.Reset.Time, true))
	}
	if v.Limits != nil {
		for _, l := range *v.Limits {
			k := model.WindowKind("")
			switch l.Kind {
			case "five_hour", "session":
				k = model.Session
			case "seven_day", "weekly", "weekly_all":
				k = model.Weekly
			case "weekly_scoped":
				k = model.WeeklyScoped
			default:
				s.Warnings = append(s.Warnings, fmt.Sprintf("claude-api: unknown limit kind %q", l.Kind))
				switch l.Group {
				case "session":
					k = model.Session
				case "weekly":
					k = model.Weekly
				default:
					continue
				}
				// Un tipo nuevo no debe duplicar una ventana general que ya llegó por su
				// nombre conocido: el duplicado invalidaba la muestra entera.
				if hasWindow(s.Windows, k, "all") {
					continue
				}
			}
			scope := "all"
			if k == model.WeeklyScoped {
				var name string
				_ = json.Unmarshal(l.Scope, &name)
				if name == "" {
					var obj struct {
						Model string `json:"model"`
						Name  string `json:"display_name"`
					}
					_ = json.Unmarshal(l.Scope, &obj)
					name = obj.Model
					if name == "" {
						name = obj.Name
					}
				}
				if name == "" {
					name = l.Group
				}
				scope = name
			}
			reset := l.Reset
			if reset.IsZero() {
				switch k {
				case model.Session:

					if v.Five != nil {
						reset = v.Five.Reset
					}

				case model.Weekly:

					if v.Seven != nil {
						reset = v.Seven.Reset
					}
				}
			}
			add(&claudeWindow{Utilization: l.Percent, Precise: l.Precise, Reset: reset}, k, scope)
		}
		var hasSession, hasWeekly bool
		for _, w := range s.Windows {
			switch w.Kind {
			case model.Session:
				hasSession = true
			case model.Weekly:
				hasWeekly = true
			}
		}
		if !hasSession {
			add(v.Five, model.Session, "all")
		}
		if !hasWeekly {
			add(v.Seven, model.Weekly, "all")
		}
	} else {
		add(v.Five, model.Session, "all")
		weekly := v.Seven
		if weekly == nil {
			weekly = v.OAuth
		}
		add(weekly, model.Weekly, "all")
		add(v.Opus, model.WeeklyScoped, "opus")
		add(v.Sonnet, model.WeeklyScoped, "sonnet")
	}
	s.SevenDayBreakdown = v.Breakdown
	if v.Cedar != nil {
		s.InventoryKnown = true
		count := 0
		s.AvailableCount = &count
		for _, g := range v.Cedar.Grants {
			status := "available"
			if g.Left == 0 {
				status = "redeemed"
			} else if !now.Before(g.End) {
				status = "expired"
			}
			scopes := []model.WindowKind{}
			for _, c := range g.Clears {
				switch c {
				case "five_hour":

					scopes = append(scopes, model.Session)

				case "seven_day":

					scopes = append(scopes, model.Weekly)
				}
			}
			r := model.ResetCredit{ID: g.ID, Provider: model.Claude, Title: g.Label, Scope: scopes, Status: status, GrantedAt: g.Start, ExpiresAt: g.End, ApplicableNow: g.Usable, SupportedByPlan: v.Cedar.Eligible, UsableNow: g.Usable, UseRequiresLimit: g.Requires, ResetsTotal: g.Total, ResetsLeft: g.Left, Paused: g.Paused}
			s.ResetCredits = append(s.ResetCredits, r)
			if v.Cedar.Eligible {
				count += r.Available(now)
			}
		}
	}
	if v.Limits == nil && v.Five == nil && v.Seven == nil && v.OAuth == nil && v.Cedar == nil {
		return model.Sample{}, unavailable(s.Source, "missing usage data", "update aisched")
	}
	return finish(s)
}

func hasWindow(ws []model.Window, k model.WindowKind, scope string) bool {
	for _, w := range ws {
		if w.Kind == k && w.Scope == scope {
			return true
		}
	}
	return false
}
