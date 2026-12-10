// Package config resuelve rutas XDG y opciones explícitas sin dependencias extra.
package config

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

type Config struct {
	Accounts          []model.Account
	DB                string
	Snapshot          string
	File              string
	Auth              string
	Sessions          string
	AllowCodexAPI     bool
	AllowClaudeAPI    bool
	Timeout           time.Duration
	Freshness         time.Duration
	ServeAllowedHosts []string
	Availability      *plan.Availability
}

func Load() (Config, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return Config{}, fmt.Errorf("home directory unavailable")
	}
	env := func(k, fallback string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return fallback
	}
	data := env("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	conf := env("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	c := Config{DB: filepath.Join(data, "aisched", "aisched.db"), Snapshot: filepath.Join(data, "aisched", "claude-usage.json"), File: env("AISCHED_CONFIG", filepath.Join(conf, "aisched", "config.toml")), Auth: filepath.Join(home, ".codex", "auth.json"), Sessions: filepath.Join(home, ".codex", "sessions"), Timeout: 30 * time.Second, Freshness: 300000 * time.Millisecond}
	if err := c.readFile(); err != nil {
		return c, err
	}
	for envKey, key := range map[string]string{"AISCHED_DB": "db", "AISCHED_CLAUDE_SNAPSHOT": "claude_snapshot", "AISCHED_CODEX_AUTH": "codex_auth", "AISCHED_CODEX_SESSIONS": "codex_sessions", "AISCHED_ALLOW_CODEX_API": "allow_codex_api", "AISCHED_ALLOW_CLAUDE_API": "allow_claude_api", "AISCHED_TIMEOUT": "timeout", "AISCHED_FRESHNESS": "freshness"} {
		if value, ok := os.LookupEnv(envKey); ok {
			if key == "db" || key == "claude_snapshot" || key == "codex_auth" || key == "codex_sessions" || key == "timeout" || key == "freshness" {
				value = strconv.Quote(value)
			}
			if err := c.set(key, value); err != nil {
				return c, err
			}
		}
	}
	c.Accounts = c.EffectiveAccounts()
	return c, c.prepareAccounts(home)
}

// ReadAvailability relee el fichero sin aplicar cambios al resto de la configuración.
func ReadAvailability(path string) (*plan.Availability, error) {
	c := Config{File: path}
	err := c.readFile()
	return c.Availability, err
}

func (c *Config) readFile() error {
	if c.File == "" {
		return nil
	}
	f, err := os.Open(c.File)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("configuration unreadable; check AISCHED_CONFIG")
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	var account *model.Account
	var accountKeys map[string]bool
	var availability *availabilityConfig
	inAvailability := false
	for sc.Scan() {
		line := strings.TrimSpace(stripComment(sc.Text()))
		switch line {
		case "":
			continue
		case "[[account]]":
			c.Accounts = append(c.Accounts, model.Account{})
			account = &c.Accounts[len(c.Accounts)-1]
			accountKeys = make(map[string]bool)
			inAvailability = false
			continue
		case "[availability]":
			if availability != nil {
				return fmt.Errorf("duplicate [availability] section")
			}
			availability = &availabilityConfig{keys: make(map[string]bool)}
			inAvailability = true
			account = nil
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			if inAvailability {
				return fmt.Errorf("[availability] expects key = value")
			}
			return fmt.Errorf("configuration expects key = value")
		}
		key, value := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		switch {
		case inAvailability:
			err = availability.set(key, value)
		case account != nil:
			if accountKeys[key] {
				return fmt.Errorf("duplicate account configuration key %q", key)
			}
			accountKeys[key] = true
			err = setAccount(account, key, value)
		default:
			err = c.set(key, value)
		}
		if err != nil {
			return err
		}
	}
	if sc.Err() != nil {
		return fmt.Errorf("configuration read failed")
	}
	if availability != nil {
		c.Availability, err = availability.resolve()
	}
	return err
}

// Subconjunto deliberado de TOML: claves globales documentadas.

func (c *Config) set(key, value string) error {
	bad := func() error {
		return fmt.Errorf("invalid configuration key or value for %s", key)
	}
	switch key {
	case "serve_allowed_hosts":
		authorities, ok := stringList(value)
		if !ok {
			return bad()
		}
		for _, authority := range authorities {
			host, port, err := net.SplitHostPort(authority)
			number, portErr := strconv.ParseUint(port, 10, 16)
			if err != nil || portErr != nil || number == 0 || host == "" ||
				net.JoinHostPort(host, port) != authority || strings.ContainsAny(host, "*/\\?#@[]") ||
				strings.ContainsFunc(host, func(r rune) bool { return r <= ' ' || r == 127 }) {
				return fmt.Errorf("invalid serve_allowed_hosts entry %q: expected host:port with a port from 1 to 65535", authority)
			}
		}
		c.ServeAllowedHosts = authorities
	case "allow_codex_api", "allow_claude_api":

		v, e := strconv.ParseBool(value)
		if e != nil {
			return bad()
		}
		if key == "allow_codex_api" {
			c.AllowCodexAPI = v
		} else {
			c.AllowClaudeAPI = v
		}

	case "db", "claude_snapshot", "codex_auth", "codex_sessions", "timeout", "freshness":

		v, e := strconv.Unquote(value)
		if e != nil || v == "" {
			return bad()
		}
		switch key {
		case "db":

			c.DB = v

		case "claude_snapshot":

			c.Snapshot = v

		case "codex_auth":

			c.Auth = v

		case "codex_sessions":

			c.Sessions = v

		default:

			d, e := time.ParseDuration(v)
			if e != nil || d <= 0 {
				return bad()
			}
			if key == "timeout" {
				c.Timeout = d
			} else {
				c.Freshness = d
			}
		}

	default:

		return bad()
	}
	return nil
}

// stripComment quita un comentario al final de la línea (`valor # nota`), válido en TOML,
// sin tocar un # que esté dentro de una cadena entre comillas.
func stripComment(v string) string {
	inString := false
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '\\':
			if inString {
				i++
			}
		case '"':
			inString = !inString
		case '#':
			if !inString {
				return v[:i]
			}
		}
	}
	return v
}
