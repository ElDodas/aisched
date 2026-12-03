package collect

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A 429 must stop every later request for that source and account until the cool-down
// ends, across processes (it is persisted), and must honour Retry-After.
func TestGetBacksOffAfter429(t *testing.T) {
	SetCooldownDir(t.TempDir())
	t.Cleanup(func() { SetCooldownDir("") })
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "300")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	h := map[string]string{"Authorization": "Bearer synthetic-a"}

	_, err := get(context.Background(), srv.Client(), time.Second, srv.URL, h, "claude-api", false)
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("first call must report the 429: %v", err)
	}
	_, err = get(context.Background(), srv.Client(), time.Second, srv.URL, h, "claude-api", false)
	if err == nil || calls != 1 {
		t.Fatalf("second call must not reach the server during the cool-down: calls=%d err=%v", calls, err)
	}
	until := cooldownUntil("claude-api", h["Authorization"])
	if d := time.Until(until); d < 4*time.Minute || d > 6*time.Minute {
		t.Fatalf("Retry-After 300 s must set ~5 min, got %v", d)
	}
	// Another account of the same provider is not blocked.
	other := map[string]string{"Authorization": "Bearer synthetic-b"}
	_, _ = get(context.Background(), srv.Client(), time.Second, srv.URL, other, "claude-api", false)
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
