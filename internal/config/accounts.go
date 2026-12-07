package config

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/unicode"
)

func (c Config) EffectiveAccounts() []model.Account {
	if len(c.Accounts) != 0 {
		return c.Accounts
	}
	return []model.Account{
		{ID: model.PersonalCodex, Provider: model.Codex, Plan: "plus", Owner: "self", Policy: model.Maximize},
		{ID: model.PersonalClaude, Provider: model.Claude, Plan: "pro", Owner: "self", Policy: model.Maximize, Snapshot: c.Snapshot},
	}
}

func setAccount(account *model.Account, key, value string) error {
	bad := fmt.Errorf("invalid account configuration key or value %q", key)
	switch key {
	case "projects":
		projects, ok := stringList(value)
		if !ok || slices.Contains(projects, "") {
			return bad
		}
		account.Projects = projects
	case "reserved_points", "points_per_window":
		points, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(points) || points < 0 || points > 100 ||
			(key == "points_per_window" && points == 0) {
			return bad
		}
		if key == "points_per_window" {
			account.PointsPerWindow = &points
		} else {
			account.ReservedPoints = &points
		}
	case "id", "provider", "plan", "owner", "policy", "config_dir", "snapshot":
		v, err := strconv.Unquote(value)
		if err != nil {
			return bad
		}
		switch key {
		case "id":
			account.ID = v
		case "provider":
			account.Provider = model.Provider(v)
		case "plan":
			account.Plan = v
		case "owner":
			account.Owner = v
		case "policy":
			account.Policy = model.AccountPolicy(v)
		case "config_dir":
			account.ConfigDir = v
		case "snapshot":
			account.Snapshot = v
		}
	default:
		return bad
	}
	return nil
}

func stringList(value string) ([]string, bool) {
	body, ok := strings.CutPrefix(value, "[")
	body, closed := strings.CutSuffix(body, "]")
	if !ok || !closed {
		return nil, false
	}
	var values []string
	for body = strings.TrimSpace(body); body != ""; body = strings.TrimSpace(body) {
		quoted, err := strconv.QuotedPrefix(body)
		if err != nil {
			return nil, false
		}
		v, err := strconv.Unquote(quoted)
		if err != nil {
			return nil, false
		}
		values = append(values, v)
		body = strings.TrimSpace(body[len(quoted):])
		if body == "" {
			break
		}
		body, ok = strings.CutPrefix(body, ",")
		if !ok {
			return nil, false
		}
	}
	return values, true
}

func (c Config) prepareAccounts(home string) error {
	seen := map[string]bool{}
	sources := map[string]string{}
	for i := range c.Accounts {
		a := &c.Accounts[i]
		if strings.TrimSpace(a.ID) == "" || seen[a.ID] {
			return fmt.Errorf("account %d requires a unique id", i+1)
		}
		if model.DefaultAccountID(a.Provider) == "" ||
			(a.ID == model.PersonalCodex && a.Provider != model.Codex) ||
			(a.ID == model.PersonalClaude && a.Provider != model.Claude) {
			return fmt.Errorf("account %q has invalid provider", a.ID)
		}
		if a.Policy != model.Maximize && a.Policy != model.Mixed {
			return fmt.Errorf("account %q requires policy maximize or mixed", a.ID)
		}
		for _, path := range []*string{&a.ConfigDir, &a.Snapshot} {
			if *path == "" {
				continue
			}
			if relative, ok := strings.CutPrefix(*path, "~/"); ok {
				*path = filepath.Join(home, relative)
			}
			absolute, err := filepath.Abs(*path)
			if err != nil {
				return fmt.Errorf("account %q has invalid path", a.ID)
			}
			*path = absolute
		}
		for i, project := range a.Projects {
			if relative, ok := strings.CutPrefix(project, "~/"); ok {
				a.Projects[i] = filepath.Join(home, relative)
			}
		}
		type source struct{ kind, location string }
		var identities []source
		if a.Provider == model.Claude {
			identities = append(identities, source{"Claude Keychain service", unicode.NFC(a.ConfigDir)})
			if a.Snapshot != "" {
				identities = append(identities, source{"Claude snapshot", canonicalFile(a.Snapshot)})
			}
		} else {
			auth, sessions := c.Auth, c.Sessions
			if a.ConfigDir != "" {
				auth = filepath.Join(a.ConfigDir, "auth.json")
				sessions = filepath.Join(a.ConfigDir, "sessions")
			}
			identities = []source{{"Codex auth file", canonicalFile(auth)}, {"Codex sessions", canonicalFile(sessions)}}
		}
		for _, identity := range identities {
			key := identity.kind + "\x00" + identity.location
			if owner, exists := sources[key]; exists {
				return fmt.Errorf("accounts %q and %q share a %s; configure separate sources", owner, a.ID, identity.kind)
			}
			sources[key] = a.ID
		}
		seen[a.ID] = true
	}
	return nil
}

func canonicalFile(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	// Resuelve también el directorio si el fichero aún no existe.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	if parent, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(parent, filepath.Base(path))
	}
	return path
}
