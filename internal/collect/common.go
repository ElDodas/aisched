// Package collect adapta entradas no confiables a muestras normalizadas.
package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

const internalAPIDisabled = "internal API disabled"

type SourceUnavailable struct {
	Source  string
	Reason  string
	Remedy  string
	RetryAt time.Time
}

func (e *SourceUnavailable) Error() string {
	return e.Source + ": " + e.Reason + "; " + e.Remedy
}

func unavailable(source, reason, remedy string) error {
	return &SourceUnavailable{Source: source, Reason: reason, Remedy: remedy}
}

func rateLimited(source string, until time.Time) *SourceUnavailable {
	return &SourceUnavailable{
		Source: source, Reason: "HTTP 429: rate limited by the provider",
		Remedy:  "waiting until " + until.Local().Format("15:04") + " before asking again",
		RetryAt: until,
	}
}

type AuthError struct {
	Source       string
	Expired      bool
	MissingScope bool
	login        string
}

func (e *AuthError) Error() string {
	if e.MissingScope {
		return e.Source + ": token lacks user:profile; sign in with Claude Code (setup-token is insufficient)"
	}
	if e.Expired {
		return e.Source + ": expired token; sign in again with the provider CLI"
	}
	if e.login != "" {
		return e.Source + ": invalid token; run " + e.login
	}
	return e.Source + ": invalid token; sign in again with the provider CLI"
}

type Clock func() time.Time

type Source interface {
	Collect(context.Context) (model.Sample, error)
}

type SourceFunc func(context.Context) (model.Sample, error)

func (f SourceFunc) Collect(c context.Context) (model.Sample, error) {
	return f(c)
}

type flexTime struct {
	time.Time
}

func (t *flexTime) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	var s string
	if len(b) > 0 && b[0] == '"' {
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		v, e := time.Parse(time.RFC3339Nano, s)
		t.Time = v
		return e
	}
	n, e := strconv.ParseFloat(string(b), 64)
	if e != nil || n < 0 || n > 253402300799 {
		return fmt.Errorf("invalid timestamp")
	}
	t.Time = time.Unix(int64(n), int64((n-float64(int64(n)))*1e9)).UTC()
	return nil
}

func finish(s model.Sample) (model.Sample, error) {
	s.SetAccount(model.DefaultAccountID(s.Provider))
	s.StampWindows()
	if err := s.Validate(); err != nil {
		return model.Sample{}, unavailable(s.Source, "invalid provider data", "update aisched or inspect the source schema")
	}
	return s, nil
}

func decode(b []byte, v any) error {
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("invalid JSON data")
	}
	return nil
}

// La URL es fija; ni redirecciones ni errores del transporte pueden filtrar el bearer.

func get(ctx context.Context, client *http.Client, timeout time.Duration, url string, headers map[string]string, source string, expired bool) ([]byte, error) {
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := http.Client{}
	if client != nil {
		c = *client
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if until := cooldownUntil(source, headers["Authorization"]); !until.IsZero() {
		return nil, rateLimited(source, until)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, unavailable(source, "invalid request", "update aisched")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, unavailable(source, "GET failed or timed out", "check connectivity and configured timeout")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		// Solo se interpreta el código; el cuerpo de error nunca se incorpora al mensaje.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var status struct {
			Code  string          `json:"code"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(body, &status) == nil {
			code := status.Code
			var nested struct {
				Code string `json:"code"`
			}
			if json.Unmarshal(status.Error, &nested) == nil && nested.Code != "" {
				code = nested.Code
			}
			if code == "" {
				_ = json.Unmarshal(status.Error, &code)
			}
			expired = expired || code == "token_expired" || code == "expired_token"
		}
		return nil, &AuthError{Source: source, Expired: expired}
	}
	if resp.StatusCode == 403 && source == "claude-api" {
		return nil, unavailable(source, "access denied", "verify user:profile scope and account permissions")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, rateLimited(source, startCooldown(source, headers["Authorization"], resp.Header))
	}
	if resp.StatusCode != 200 {
		return nil, unavailable(source, fmt.Sprintf("HTTP %d", resp.StatusCode), "check provider availability and sign-in")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024+1))
	if err != nil || len(b) > 4*1024*1024 {
		return nil, unavailable(source, "invalid or oversized response", "retry or update aisched")
	}
	return b, nil
}

func DetectVersion(ctx context.Context, binary string) (string, error) {
	b, e := exec.CommandContext(ctx, binary, "--version").Output()
	if e != nil {
		return "", unavailable(binary, "CLI version unavailable", "install the provider CLI and add it to PATH")
	}
	v := regexp.MustCompile(`\b\d+\.\d+\.\d+(?:[-+][\w.-]+)?\b`).FindString(string(b))
	if v == "" {
		return "", unavailable(binary, "CLI version unrecognized", "update the provider CLI")
	}
	return v, nil
}

func safeVersion(v string) bool {
	return regexp.MustCompile(`^\d+\.\d+\.\d+(?:[-+][\w.-]+)?$`).MatchString(strings.TrimSpace(v))
}

// El timeout cubre también detección de versión y lectura del Keychain.

func collectionContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	return context.WithTimeout(ctx, timeout)
}

func (e *AuthError) Unwrap() error {
	return &SourceUnavailable{Source: e.Source, Reason: "authentication unavailable", Remedy: "sign in with the provider CLI"}
}

func bindAccount(sample model.Sample, err error, accountID string) (model.Sample, error) {
	if err == nil && accountID != "" {
		sample.SetAccount(accountID)
	}
	return sample, err
}

// loginCommand acota la variable a la invocación indicada y cita la ruta para el shell.
func loginCommand(variable, dir, command string) string {
	if dir == "" {
		return "env -u " + variable + " " + command
	}
	return variable + "='" + strings.ReplaceAll(dir, "'", `'\''`) + "' " + command
}
