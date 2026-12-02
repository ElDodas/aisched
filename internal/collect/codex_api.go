package collect

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type CodexAPI struct {
	Now       Clock
	AccountID string
	ConfigDir string
	Enabled   bool
	AuthPath  string
	Client    *http.Client
	Timeout   time.Duration
	Version   func(context.Context) (string, error)
}

type codexAuth struct {
	Tokens struct {
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
		IDToken     string `json:"id_token"`
	} `json:"tokens"`
}

func jwtClaims(token string) map[string]json.RawMessage {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	b, e := base64.RawURLEncoding.DecodeString(parts[1])
	if e != nil {
		return nil
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(b, &m)
	return m
}

func jwtExpired(token string, now time.Time) bool {
	var exp int64
	_ = json.Unmarshal(jwtClaims(token)["exp"], &exp)
	return exp > 0 && now.Unix() >= exp
}

func codexPlan(token string) string {
	m := jwtClaims(token)
	var nested map[string]json.RawMessage
	_ = json.Unmarshal(m["https://api.openai.com/auth"], &nested)
	var plan string
	_ = json.Unmarshal(nested["chatgpt_plan_type"], &plan)
	if plan == "" {
		_ = json.Unmarshal(m["https://api.openai.com/auth/chatgpt_plan_type"], &plan)
	}
	return plan
}

func (c CodexAPI) Collect(ctx context.Context) (model.Sample, error) {
	if !c.Enabled {
		remedy := "set AISCHED_ALLOW_CODEX_API=true or allow_codex_api = true in config"
		if c.ConfigDir != "" {
			remedy += "; to sign in to this account, run " + loginCommand("CODEX_HOME", c.ConfigDir, "codex login")
		}
		return model.Sample{}, unavailable("codex-api", "internal API disabled", remedy)
	}
	ctx, cancel := collectionContext(ctx, c.Timeout)
	defer cancel()
	authPath := c.AuthPath
	if c.ConfigDir != "" {
		authPath = filepath.Join(c.ConfigDir, "auth.json")
	}
	b, err := os.ReadFile(authPath)
	if err != nil {
		return model.Sample{}, unavailable("codex-api", "OAuth credentials unavailable", "run "+loginCommand("CODEX_HOME", c.ConfigDir, "codex login"))
	}
	var a codexAuth
	if decode(b, &a) != nil || a.Tokens.AccessToken == "" || a.Tokens.AccountID == "" {
		return model.Sample{}, unavailable("codex-api", "OAuth credentials invalid", "run "+loginCommand("CODEX_HOME", c.ConfigDir, "codex login"))
	}
	version := c.Version
	if version == nil {
		version = func(ctx context.Context) (string, error) {
			return DetectVersion(ctx, "codex")
		}
	}
	v, err := version(ctx)
	if err != nil {
		return model.Sample{}, err
	}
	if !safeVersion(v) {
		return model.Sample{}, unavailable("codex-api", "invalid CLI version", "update Codex CLI")
	}
	now := c.Now()
	headers := map[string]string{"Authorization": "Bearer " + a.Tokens.AccessToken, "chatgpt-account-id": a.Tokens.AccountID, "User-Agent": "codex_cli_rs/" + v}
	usage, err := get(ctx, c.Client, c.Timeout, "https://chatgpt.com/backend-api/wham/usage", headers, "codex-api", jwtExpired(a.Tokens.AccessToken, now))
	if err != nil {
		return model.Sample{}, err
	}
	credits, err := get(ctx, c.Client, c.Timeout, "https://chatgpt.com/backend-api/wham/rate-limit-reset-credits", headers, "codex-api", jwtExpired(a.Tokens.AccessToken, now))
	if err != nil {
		return model.Sample{}, err
	}
	s, err := ParseCodexAPI(usage, credits, now)
	if err == nil && s.Plan == "" {
		s.Plan = codexPlan(a.Tokens.IDToken)
	}
	return bindAccount(s, err, c.AccountID)
}

type codexWindow struct {
	Used    *float64 `json:"used_percent"`
	Seconds int64    `json:"limit_window_seconds"`
	After   *int64   `json:"reset_after_seconds"`
	Reset   flexTime `json:"reset_at"`
}

func ParseCodexAPI(usage, credits []byte, now time.Time) (model.Sample, error) {
	s := model.Sample{Provider: model.Codex, Source: "codex-api", CapturedAt: now.UTC(), Confidence: model.Confirmed}
	var u struct {
		Plan   string `json:"plan_type"`
		Limits *struct {
			Primary   *codexWindow `json:"primary_window"`
			Secondary *codexWindow `json:"secondary_window"`
		} `json:"rate_limit"`
		Summary struct {
			Available  *int `json:"available_count"`
			Applicable *int `json:"applicable_available_count"`
		} `json:"rate_limit_reset_credits"`
		Credits json.RawMessage `json:"credits"`
	}
	var inventory struct {
		Credits *[]struct {
			ID            string     `json:"id"`
			Supported     bool       `json:"is_supported_by_plan"`
			Status        string     `json:"status"`
			Title         string     `json:"title"`
			Granted       time.Time  `json:"granted_at"`
			Expires       time.Time  `json:"expires_at"`
			RedeemStarted *time.Time `json:"redeem_started_at"`
			Redeemed      *time.Time `json:"redeemed_at"`
		} `json:"credits"`
	}
	if decode(usage, &u) != nil || decode(credits, &inventory) != nil || u.Limits == nil || inventory.Credits == nil {
		return model.Sample{}, unavailable(s.Source, "invalid provider schema", "update aisched")
	}
	s.Plan = u.Plan
	s.AvailableCount = u.Summary.Available
	s.ApplicableAvailableCount = u.Summary.Applicable
	s.Credits = u.Credits
	s.InventoryKnown = true
	for i, w := range []*codexWindow{u.Limits.Primary, u.Limits.Secondary} {
		if w == nil || w.Used == nil {
			continue
		}
		kind := model.Session
		if i == 1 {
			kind = model.Weekly
		}
		started := !(*w.Used == 0 && w.After != nil && *w.After == w.Seconds)
		s.Windows = append(s.Windows, model.NewWindow(kind, "all", *w.Used, time.Duration(w.Seconds)*time.Second, w.Reset.Time, started))
	}
	for _, r := range *inventory.Credits {
		var applicable *bool
		// El resumen es global; cero sí demuestra que ninguno es aplicable.
		if s.ApplicableAvailableCount != nil && *s.ApplicableAvailableCount == 0 {
			v := false
			applicable = &v
		}
		s.ResetCredits = append(s.ResetCredits, model.ResetCredit{ID: r.ID, Provider: model.Codex, Title: r.Title, Scope: []model.WindowKind{model.Session, model.Weekly}, Status: r.Status, GrantedAt: r.Granted, ExpiresAt: r.Expires, RedeemStartedAt: r.RedeemStarted, RedeemedAt: r.Redeemed, ApplicableNow: applicable, SupportedByPlan: r.Supported})
	}
	return finish(s)
}
