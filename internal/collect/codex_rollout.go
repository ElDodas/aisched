package collect

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type CodexRollout struct {
	Now       Clock
	Root      string
	Freshness time.Duration
}

func (c CodexRollout) Collect(ctx context.Context) (model.Sample, error) {
	samples, e := c.read(ctx, nil)
	if e != nil {
		return model.Sample{}, e
	}
	if len(samples) == 0 {
		return model.Sample{}, unavailable("codex-rollout", "no quota events found", "open a Codex session or enable the internal API explicitly")
	}
	return samples[len(samples)-1], nil
}

func (c CodexRollout) Since(ctx context.Context, since time.Time) ([]model.Sample, error) {
	return c.read(ctx, &since)
}

// Solo se enumeran los directorios de fechas en orden inverso. La lectura de última
// muestra se detiene en el primer día con eventos; no recorre el histórico entero.

func (c CodexRollout) read(ctx context.Context, since *time.Time) ([]model.Sample, error) {
	now := c.Now()
	var result []model.Sample
	dirs := func(path string) []string {
		entries, _ := os.ReadDir(path)
		names := []string{}
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		return names
	}
	if _, err := os.Stat(c.Root); err != nil {
		return nil, unavailable("codex-rollout", "sessions directory unavailable", "open a Codex session or set AISCHED_CODEX_SESSIONS")
	}
	for _, y := range dirs(c.Root) {
		for _, m := range dirs(filepath.Join(c.Root, y)) {
			for _, d := range dirs(filepath.Join(c.Root, y, m)) {
				if ctx.Err() != nil {
					return nil, unavailable("codex-rollout", "collection cancelled", "retry collection")
				}
				_, err := time.Parse("2006/01/02", y+"/"+m+"/"+d)
				if err != nil {
					continue
				}
				entries, err := os.ReadDir(filepath.Join(c.Root, y, m, d))
				if err != nil {
					continue
				}
				var daily []model.Sample
				for _, entry := range entries {
					if entry.IsDir() || !strings.HasPrefix(entry.Name(), "rollout-") || !strings.HasSuffix(entry.Name(), ".jsonl") {
						continue
					}
					f, err := os.Open(filepath.Join(c.Root, y, m, d, entry.Name()))
					if err != nil {
						continue
					}
					scan := bufio.NewScanner(f)
					scan.Buffer(make([]byte, 64*1024), 4*1024*1024)
					for scan.Scan() {
						if ctx.Err() != nil {
							_ = f.Close()
							return nil, unavailable("codex-rollout", "collection cancelled", "retry collection")
						}
						s, e := ParseCodexRollout(scan.Bytes())
						if e != nil {
							continue
						}
						if since != nil && s.CapturedAt.Before(*since) {
							continue
						}
						fresh := c.Freshness
						if fresh == 0 {
							fresh = 5 * time.Minute
						}
						s.Stale = now.Sub(s.CapturedAt) > fresh
						daily = append(daily, s)
					}
					scanErr := scan.Err()
					_ = f.Close()
					if scanErr != nil {
						return nil, unavailable("codex-rollout", "rollout read failed or line too large", "check session file permissions and format")
					}
				}
				result = append(result, daily...)
				if since == nil && len(daily) > 0 {
					sort.Slice(result, func(i, j int) bool {
						return result[i].CapturedAt.Before(result[j].CapturedAt)
					})
					return result, nil
				}
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CapturedAt.Before(result[j].CapturedAt)
	})
	return result, nil
}

func ParseCodexRollout(b []byte) (model.Sample, error) {
	s := model.Sample{Provider: model.Codex, Source: "codex-rollout", Confidence: model.Confirmed}
	type rw struct {
		Used    *float64 `json:"used_percent"`
		Minutes int64    `json:"window_minutes"`
		Reset   flexTime `json:"resets_at"`
	}
	var v struct {
		Timestamp flexTime `json:"timestamp"`
		Type      string   `json:"type"`
		Payload   struct {
			Type   string            `json:"type"`
			Info   *model.TokenUsage `json:"info"`
			Limits *struct {
				Primary   *rw             `json:"primary"`
				Secondary *rw             `json:"secondary"`
				Plan      string          `json:"plan_type"`
				Credits   json.RawMessage `json:"credits"`
			} `json:"rate_limits"`
		} `json:"payload"`
	}
	if decode(b, &v) != nil || v.Type != "event_msg" || v.Payload.Type != "token_count" || v.Payload.Limits == nil {
		return model.Sample{}, unavailable(s.Source, "not a quota event", "wait for a Codex token_count event")
	}
	s.CapturedAt = v.Timestamp.Time
	s.Tokens = v.Payload.Info
	s.Plan = v.Payload.Limits.Plan
	s.Credits = v.Payload.Limits.Credits
	for i, w := range []*rw{v.Payload.Limits.Primary, v.Payload.Limits.Secondary} {
		if w == nil || w.Used == nil {
			continue
		}
		kind := model.Session
		if i == 1 {
			kind = model.Weekly
		}
		s.Windows = append(s.Windows, model.NewWindow(kind, "all", *w.Used, time.Duration(w.Minutes)*time.Minute, w.Reset.Time, true))
	}
	return finish(s)
}
