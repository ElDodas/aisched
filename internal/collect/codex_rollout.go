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
	AccountID string
	Projects  []string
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

type rolloutFile struct {
	path     string
	modified time.Time
}

// La búsqueda rápida compara una semana de fechas candidatas. Si ahí no hay
// muestras, retrocede por días hasta encontrar la primera lectura histórica.
const quickRolloutDays = 7

func (c CodexRollout) read(ctx context.Context, since *time.Time) ([]model.Sample, error) {
	if _, err := os.Stat(c.Root); err != nil {
		return nil, unavailable("codex-rollout", "sessions directory unavailable", "open a Codex session or set AISCHED_CODEX_SESSIONS")
	}
	now := c.Now()
	var result []model.Sample
	var candidates []rolloutFile
	var newest time.Time
	for _, year := range rolloutDirs(c.Root) {
		for _, month := range rolloutDirs(filepath.Join(c.Root, year)) {
			for _, day := range rolloutDirs(filepath.Join(c.Root, year, month)) {
				if ctx.Err() != nil {
					return nil, rolloutCancelled()
				}
				date, err := time.Parse("2006/01/02", year+"/"+month+"/"+day)
				if err != nil {
					continue
				}
				if newest.IsZero() {
					newest = date
				}
				older := date.Before(newest.AddDate(0, 0, 1-quickRolloutDays))
				if since == nil && older && len(candidates) > 0 {
					result, err = c.latestFile(ctx, candidates, now)
					if err != nil || len(result) > 0 {
						return result, err
					}
					candidates = nil
				}
				files := rolloutFiles(filepath.Join(c.Root, year, month, day))
				if since == nil {
					if !older {
						candidates = append(candidates, files...)
						continue
					}
					result, err = c.latestFile(ctx, files, now)
					if err != nil || len(result) > 0 {
						return result, err
					}
					continue
				}
				for _, file := range files {
					samples, err := c.scanFile(ctx, file.path, now, since)
					if err != nil {
						return nil, err
					}
					result = append(result, samples...)
				}
			}
		}
	}
	if since == nil {
		return c.latestFile(ctx, candidates, now)
	}
	sort.SliceStable(result, func(i, j int) bool {
		return result[i].CapturedAt.Before(result[j].CapturedAt)
	})
	return result, nil
}

func rolloutDirs(path string) []string {
	entries, _ := os.ReadDir(path)
	var names []string
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].IsDir() {
			names = append(names, entries[i].Name())
		}
	}
	return names
}

func rolloutFiles(day string) []rolloutFile {
	entries, _ := os.ReadDir(day)
	var files []rolloutFile
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "rollout-") || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		info, err := entry.Info()
		if err == nil && info.Mode().IsRegular() {
			files = append(files, rolloutFile{filepath.Join(day, entry.Name()), info.ModTime()})
		}
	}
	return files
}

func (c CodexRollout) latestFile(ctx context.Context, files []rolloutFile, now time.Time) ([]model.Sample, error) {
	sort.SliceStable(files, func(i, j int) bool {
		return files[i].modified.After(files[j].modified)
	})
	for _, file := range files {
		samples, err := c.scanFile(ctx, file.path, now, nil)
		if err != nil || len(samples) > 0 {
			return samples, err
		}
	}
	return nil, nil
}

func rolloutCancelled() error {
	return unavailable("codex-rollout", "collection cancelled", "retry collection")
}

func (c CodexRollout) scanFile(ctx context.Context, path string, now time.Time, since *time.Time) ([]model.Sample, error) {
	if ctx.Err() != nil {
		return nil, rolloutCancelled()
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 64*1024), 4*1024*1024)
	fresh := c.Freshness
	if fresh == 0 {
		fresh = 5 * time.Minute
	}
	var result []model.Sample
	var project string
	for scan.Scan() {
		if ctx.Err() != nil {
			return nil, rolloutCancelled()
		}
		line := scan.Bytes()
		if len(c.Projects) > 0 {
			var entry struct {
				Type    string `json:"type"`
				Payload struct {
					CWD string `json:"cwd"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &entry) == nil && (entry.Type == "session_meta" || entry.Type == "turn_context") && entry.Payload.CWD != "" {
				project = rolloutProject(entry.Payload.CWD, c.Projects)
			}
		}
		s, err := ParseCodexRollout(line)
		if err != nil || since != nil && s.CapturedAt.Before(*since) {
			continue
		}
		if c.AccountID != "" {
			s.SetAccount(c.AccountID)
		}
		s.Project = project
		s.Stale = now.Sub(s.CapturedAt) > fresh
		if since != nil || len(result) == 0 {
			result = append(result, s)
		} else if s.CapturedAt.After(result[0].CapturedAt) || s.CapturedAt.Equal(result[0].CapturedAt) {
			result[0] = s
		}
	}
	if scan.Err() != nil {
		return nil, unavailable("codex-rollout", "rollout read failed or line too large", "check session file permissions and format")
	}
	return result, nil
}

func rolloutProject(cwd string, projects []string) string {
	if !filepath.IsAbs(cwd) {
		return ""
	}
	cwd = filepath.Clean(cwd)
	var best string
	for _, project := range projects {
		if filepath.IsAbs(project) && len(project) > len(best) {
			root := filepath.Clean(project)
			if cwd == root || strings.HasPrefix(cwd, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator)) {
				best = project
			}
		}
	}
	return best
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
