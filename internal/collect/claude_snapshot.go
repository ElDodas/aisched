package collect

import (
	"context"
	"os"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type ClaudeSnapshot struct {
	Now       Clock
	AccountID string
	Path      string
	Freshness time.Duration
}

type claudeWindow struct {
	Used        *float64 `json:"used_percentage"`
	Utilization *float64 `json:"utilization"`
	Precise     *float64 `json:"utilization_precise"`
	Reset       flexTime `json:"resets_at"`
	DisplayName string   `json:"display_name"`
}

func (c ClaudeSnapshot) Collect(ctx context.Context) (model.Sample, error) {
	if err := ctx.Err(); err != nil {
		return model.Sample{}, unavailable("claude-hud", "collection cancelled", "retry collection")
	}
	b, e := os.ReadFile(c.Path)
	if e != nil {
		return model.Sample{}, unavailable("claude-hud", "snapshot unavailable", "enable claude-hud display.externalUsageWritePath and open a Claude session")
	}
	s, err := ParseClaudeSnapshot(b, c.Now(), c.Freshness)
	return bindAccount(s, err, c.AccountID)
}

func ParseClaudeSnapshot(b []byte, now time.Time, freshness time.Duration) (model.Sample, error) {
	s := model.Sample{Provider: model.Claude, Source: "claude-hud", Confidence: model.Confirmed}
	var v struct {
		Project string         `json:"project"`
		Updated flexTime       `json:"updated_at"`
		Five    *claudeWindow  `json:"five_hour"`
		Seven   *claudeWindow  `json:"seven_day"`
		Scoped  []claudeWindow `json:"model_scoped"`
	}
	if decode(b, &v) != nil || v.Updated.IsZero() {
		return model.Sample{}, unavailable(s.Source, "invalid snapshot or missing updated_at", "refresh claude-hud snapshot")
	}
	s.CapturedAt = v.Updated.Time.UTC()
	s.Project = v.Project
	if freshness == 0 {
		freshness = 300000 * time.Millisecond
	}
	s.Stale = now.Sub(s.CapturedAt) > freshness
	for i, w := range []*claudeWindow{v.Five, v.Seven} {
		if w == nil || w.Used == nil {
			continue
		}
		kind := model.Session
		d := 5 * time.Hour
		if i == 1 {
			kind = model.Weekly
			d = 7 * 24 * time.Hour
		}
		s.Windows = append(s.Windows, model.NewWindow(kind, "all", *w.Used, d, w.Reset.Time, true))
	}
	for _, w := range v.Scoped {
		if w.Utilization != nil {
			s.Windows = append(s.Windows, model.NewWindow(model.WeeklyScoped, w.DisplayName, *w.Utilization, 7*24*time.Hour, w.Reset.Time, true))
		}
	}
	return finish(s)
}
