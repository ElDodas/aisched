package collect

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Back-off after HTTP 429. `serve`, `notify` and manual commands are separate processes,
// so the cool-down lives in a small file, not in memory: without it each process kept
// hitting the Claude usage endpoint and kept the rate limit alive.
//
// The key is the source plus a hash of the Authorization header, so two accounts of the
// same provider back off independently. The token itself is never stored.

var (
	cooldownMu  sync.Mutex
	cooldownDir string
	nowFunc     = time.Now
)

const (
	cooldownDefault = 10 * time.Minute
	cooldownMin     = 2 * time.Minute
	cooldownMax     = time.Hour
)

// SetCooldownDir sets where cool-downs persist. Empty disables persistence.
func SetCooldownDir(dir string) {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	cooldownDir = dir
}

func cooldownPath(source, auth string) string {
	if cooldownDir == "" {
		return ""
	}
	h := sha256.Sum256([]byte(source + "\x00" + auth))
	return filepath.Join(cooldownDir, "cooldown-"+source+"-"+hex.EncodeToString(h[:6])+".json")
}

// cooldownUntil returns when the source may be queried again, or zero if it may now.
func cooldownUntil(source, auth string) time.Time {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	p := cooldownPath(source, auth)
	if p == "" {
		return time.Time{}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return time.Time{}
	}
	var v struct {
		Until time.Time `json:"until"`
	}
	if json.Unmarshal(b, &v) != nil || !v.Until.After(nowFunc()) {
		return time.Time{}
	}
	return v.Until
}

// startCooldown records a 429, honouring Retry-After (seconds or HTTP date) within limits.
func startCooldown(source, auth string, h http.Header) time.Time {
	now := nowFunc()
	wait := cooldownDefault
	if ra := h.Get("Retry-After"); ra != "" {
		if secs, err := strconv.Atoi(ra); err == nil {
			wait = time.Duration(secs) * time.Second
		} else if t, err := http.ParseTime(ra); err == nil {
			wait = t.Sub(now)
		}
	}
	wait = min(max(wait, cooldownMin), cooldownMax)
	until := now.Add(wait)
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	p := cooldownPath(source, auth)
	if p == "" {
		return until
	}
	if os.MkdirAll(filepath.Dir(p), 0o700) == nil {
		b, _ := json.Marshal(map[string]time.Time{"until": until})
		tmp := p + ".tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			_ = os.Rename(tmp, p)
		}
	}
	return until
}
