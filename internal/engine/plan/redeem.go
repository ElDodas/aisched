package plan

import (
	"sort"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

// Redemption conserva las fechas observadas. Restarted es nil si el efecto es desconocido.
type Redemption struct {
	AccountID         string         `json:"account_id"`
	Provider          model.Provider `json:"provider"`
	At                time.Time      `json:"at"`
	WeeklyResetBefore time.Time      `json:"weekly_reset_before"`
	WeeklyResetAfter  time.Time      `json:"weekly_reset_after,omitzero"`
	Restarted         *bool          `json:"restarted"`
}

// DetectRedemptions cruza inventarios consecutivos y ventanas semanales de una misma
// fuente. Los inventarios pueden venir en muestras separadas de las ventanas.
func DetectRedemptions(history []model.Sample) []Redemption {
	type account struct {
		id       string
		provider model.Provider
	}
	type interval struct {
		from, to time.Time
		source   string
	}
	type reading struct {
		at, reset time.Time
		used      float64
		plan      string
	}
	samples := append([]model.Sample(nil), history...)
	sort.SliceStable(samples, func(i, j int) bool {
		return samples[i].CapturedAt.Before(samples[j].CapturedAt)
	})
	lastInventory := map[account]model.Sample{}
	decreases := map[account][]interval{}
	weekly := map[account]map[string][]reading{}
	for _, s := range samples {
		if s.Stale || s.Confidence != model.Confirmed {
			continue
		}
		key := account{s.AccountID, s.Provider}
		if s.InventoryKnown {
			prev := lastInventory[key]
			if s.CapturedAt.After(prev.CapturedAt) && prev.AvailableCount != nil && s.AvailableCount != nil &&
				*prev.AvailableCount-*s.AvailableCount == 1 {
				decreases[key] = append(decreases[key], interval{prev.CapturedAt, s.CapturedAt, s.Source})
			}
			lastInventory[key] = s
		}
		for _, w := range s.Windows {
			if w.Kind != model.Weekly || w.Scope != "all" || w.Stale ||
				(!w.CapturedAt.IsZero() && !w.CapturedAt.Equal(s.CapturedAt)) {
				continue
			}
			reset, _ := w.ResetsAt()
			if weekly[key] == nil {
				weekly[key] = map[string][]reading{}
			}
			weekly[key][s.Source] = append(weekly[key][s.Source], reading{s.CapturedAt, reset, w.UsedPercent, s.Plan})
		}
	}

	var out []Redemption
	for key, gaps := range decreases {
		for _, gap := range gaps {
			var first Redemption
			var firstSource string
			for source, readings := range weekly[key] {
				i := sort.Search(len(readings), func(i int) bool { return readings[i].at.After(gap.from) })
				for i = max(1, i); i+1 < len(readings) && readings[i-1].at.Before(gap.to); i++ {
					before, after, confirmation := readings[i-1], readings[i], readings[i+1]
					if before.used < 90 || after.used > 5 || !before.reset.After(after.at) ||
						!after.at.After(before.at) || !confirmation.at.After(after.at) ||
						confirmation.used < after.used ||
						(!after.reset.IsZero() && (confirmation.reset.Sub(after.reset).Abs() > time.Minute ||
							!confirmation.at.Before(after.reset))) ||
						(after.reset.IsZero() && !confirmation.at.Before(before.reset)) ||
						(before.plan != "" && after.plan != "" && before.plan != after.plan) {
						continue
					}
					// La segunda lectura permite usar la caída original incluso cuando
					// el monitor la descartó por bajar el consumo con la misma ancla.
					anchor := after.reset
					// Algunas fuentes omiten el ancla hasta que se vuelve a usar la cuota.
					// Se admite la primera ancla real observada antes del antiguo reinicio.
					for j := i + 1; anchor.IsZero() && j < len(readings) && readings[j].at.Before(before.reset); j++ {
						anchor = readings[j].reset
					}
					r := Redemption{AccountID: key.id, Provider: key.provider, At: after.at,
						WeeklyResetBefore: before.reset, WeeklyResetAfter: anchor}
					switch {
					case anchor.Sub(after.at.Add(7*24*time.Hour)).Abs() <= time.Hour:
						restarted := true
						r.Restarted = &restarted
					case anchor.Sub(before.reset).Abs() <= 10*time.Minute:
						restarted := false
						r.Restarted = &restarted
					}
					preferredSource := source == gap.source || (firstSource != gap.source && source < firstSource)
					if first.At.IsZero() || r.At.Before(first.At) || (r.At.Equal(first.At) && preferredSource) {
						first, firstSource = r, source
					}
				}
			}
			if !first.At.IsZero() {
				out = append(out, first)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At.Equal(out[j].At) {
			return out[i].AccountID < out[j].AccountID
		}
		return out[i].At.Before(out[j].At)
	})
	return out
}
