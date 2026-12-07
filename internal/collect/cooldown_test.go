package collect

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Un 429 bloquea las peticiones de la misma fuente y cuenta hasta el final de la
// espera persistida y respeta Retry-After.
func TestGetBacksOffAfter429(t *testing.T) {
	SetCooldownDir(t.TempDir())
	t.Cleanup(func() { SetCooldownDir("") })
	calls := 0
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		calls++
		resp := response(http.StatusTooManyRequests, "")
		resp.Header.Set("Retry-After", "300")
		return resp, nil
	})}
	const url = "https://example.invalid"
	h := map[string]string{"Authorization": "Bearer synthetic-a"}

	_, err := get(context.Background(), client, time.Second, url, h, "claude-api", false)
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("first call must report the 429: %v", err)
	}
	_, err = get(context.Background(), client, time.Second, url, h, "claude-api", false)
	if err == nil || calls != 1 {
		t.Fatalf("second call must not reach the server during the cool-down: calls=%d err=%v", calls, err)
	}
	until := cooldownUntil("claude-api", h["Authorization"])
	var unavailable *SourceUnavailable
	if !errors.As(err, &unavailable) || !unavailable.RetryAt.Equal(until) {
		t.Fatalf("expected typed retry time %s, got %v", until, err)
	}
	if d := time.Until(until); d < 4*time.Minute || d > 6*time.Minute {
		t.Fatalf("Retry-After 300 s must set ~5 min, got %v", d)
	}
	// Another account of the same provider is not blocked.
	other := map[string]string{"Authorization": "Bearer synthetic-b"}
	_, _ = get(context.Background(), client, time.Second, url, other, "claude-api", false)
	if calls != 2 {
		t.Fatalf("another account must back off independently: calls=%d", calls)
	}
}

func TestCooldownLimits(t *testing.T) {
	SetCooldownDir(t.TempDir())
	t.Cleanup(func() { SetCooldownDir("") })
	h := http.Header{}
	h.Set("Retry-After", "1")
	if d := time.Until(startCooldown("x", "a", h)); d < cooldownMin-time.Second {
		t.Fatalf("too-short Retry-After must be raised to the minimum, got %v", d)
	}
	h.Set("Retry-After", "86400")
	if d := time.Until(startCooldown("x", "b", h)); d > cooldownMax+time.Second {
		t.Fatalf("too-long Retry-After must be capped, got %v", d)
	}
	if d := time.Until(startCooldown("x", "c", http.Header{})); d < cooldownDefault-time.Second {
		t.Fatalf("missing Retry-After must use the default, got %v", d)
	}
}
