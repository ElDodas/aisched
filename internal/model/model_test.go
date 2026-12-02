package model

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestWindowResetInvariant(t *testing.T) {
	for _, started := range []bool{false, true} {
		t.Run(map[bool]string{false: "inactive", true: "active"}[started], func(t *testing.T) {
			w := NewWindow(Weekly, "all", 0, 7*24*time.Hour, time.Unix(1000, 0), started)
			_, ok := w.ResetsAt()
			if ok != started {
				t.Fatal("reset validity")
			}
			b, e := json.Marshal(w)
			if e != nil {
				t.Fatal(e)
			}
			var doc map[string]any
			_ = json.Unmarshal(b, &doc)
			if (doc["resets_at"] != nil) != started {
				t.Fatal(string(b))
			}
			var decoded Window
			if e = json.Unmarshal(b, &decoded); e != nil {
				t.Fatal(e)
			}
			_, ok = decoded.ResetsAt()
			if ok != started {
				t.Fatal("roundtrip")
			}
		})
	}
	var w Window
	if e := json.Unmarshal([]byte(`{"started":false,"resets_at":"2026-12-02T00:00:00Z"}`), &w); e != nil {
		t.Fatal(e)
	}
	if _, ok := w.ResetsAt(); ok {
		t.Fatal("untrusted date exposed")
	}
}

func TestSampleInvariants(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	base := Sample{Provider: Codex, Source: "fixture", Confidence: Confirmed, CapturedAt: now, Windows: []Window{NewWindow(Session, "all", 2, 5*time.Hour, now.Add(time.Hour), true)}}
	base.SetAccount(PersonalCodex)
	tests := []struct {
		name   string
		change func(*Sample)
		valid  bool
	}{
		{"absent weekly stays absent", func(s *Sample) {}, true},
		{"missing source", func(s *Sample) {
			s.Source = ""
		}, false}, {"missing capture", func(s *Sample) {
			s.CapturedAt = time.Time{}
		}, false},
		{"provider", func(s *Sample) {
			s.Provider = "other"
		}, false}, {"confidence", func(s *Sample) {
			s.Confidence = "other"
		}, false},
		{"percent", func(s *Sample) {
			s.Windows[0].UsedPercent = 101
		}, false}, {"nan", func(s *Sample) {
			s.Windows[0].UsedPercent = math.NaN()
		}, false},
		{"inactive consumption", func(s *Sample) {
			s.Windows[0].Started = false
		}, false}, {"duration", func(s *Sample) {
			s.Windows[0].Duration = 0
		}, false},
		{"duplicate", func(s *Sample) {
			s.Windows = append(s.Windows, s.Windows[0])
		}, false},
		{"invalid tokens", func(s *Sample) {
			n := int64(-1)
			s.Tokens = &TokenUsage{ModelContextWindow: &n}
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := base.Clone()
			tt.change(&s)
			if (s.Validate() == nil) != tt.valid {
				t.Fatal("validation")
			}
			if tt.valid && len(s.Windows) != 1 {
				t.Fatal("invented missing window")
			}
		})
	}
	clone := base.Clone()
	clone.Windows[0].UsedPercent = 90
	if base.Windows[0].UsedPercent != 2 {
		t.Fatal("history mutated")
	}
}

func TestAvailableInventory(t *testing.T) {
	now := time.Unix(1000, 0)
	r := ResetCredit{Provider: Claude, Status: "available", GrantedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour), ResetsLeft: 2}
	no := false
	r.UsableNow = &no
	if r.Available(now) != 2 {
		t.Fatal("usable_now must not affect count")
	}
	for _, change := range []func(*ResetCredit){func(r *ResetCredit) {
		r.Paused = true
	}, func(r *ResetCredit) {
		r.GrantedAt = now.Add(time.Minute)
	}, func(r *ResetCredit) {
		r.ExpiresAt = now
	}, func(r *ResetCredit) {
		r.Status = "redeemed"
	}} {
		copy := r
		change(&copy)
		if copy.Available(now) != 0 {
			t.Fatal("unavailable grant counted")
		}
	}
}

func TestAbsentTokenFieldsRemainUnknown(t *testing.T) {
	var usage TokenUsage
	if e := json.Unmarshal([]byte(`{"total_token_usage":{"total_tokens":0}}`), &usage); e != nil {
		t.Fatal(e)
	}
	if usage.Total.TotalTokens == nil || *usage.Total.TotalTokens != 0 || usage.Total.InputTokens != nil || usage.ModelContextWindow != nil {
		t.Fatal("absent token count became zero")
	}
}
