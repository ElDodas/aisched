package config

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
)

type availabilityConfig struct {
	keys             map[string]bool
	bands            map[string][]plan.Band
	mode             plan.WeekendMode
	windows, ceiling int
	fillTime         time.Duration
}

func availabilityError(key, issue string) error {
	return fmt.Errorf("availability.%s: %s", key, issue)
}

func (a *availabilityConfig) set(key, value string) error {
	if a.keys[key] {
		return availabilityError(key, "duplicate key")
	}
	a.keys[key] = true
	switch key {
	case "fill_time":
		raw, _ := strconv.Unquote(value)
		duration, err := time.ParseDuration(raw)
		if err != nil || duration <= 0 {
			return availabilityError(key, "expected a positive duration such as 5h")
		}
		a.fillTime = duration
	case "windows_per_day", "max_windows_per_day":
		count, err := strconv.Atoi(value)
		if err != nil || count < 1 {
			return availabilityError(key, "expected an integer of at least 1")
		}
		if key == "windows_per_day" {
			a.windows = count
		} else {
			a.ceiling = count
		}
	case "weekend_mode":
		mode, _ := strconv.Unquote(value)
		a.mode = plan.WeekendMode(mode)
		switch a.mode {
		case plan.WeekendAlways, plan.WeekendAtRisk, plan.WeekendNever:
		default:
			return availabilityError(key, "expected always, at_risk or never")
		}
	case "weekdays", "weekend", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday":
		bands, err := parseBands(key, value)
		if err != nil {
			return err
		}
		if a.bands == nil {
			a.bands = make(map[string][]plan.Band)
		}
		a.bands[key] = bands
	default:
		return availabilityError(key, "unknown key or day")
	}
	return nil
}

func (a *availabilityConfig) resolve() (*plan.Availability, error) {
	defaults := plan.Defaults(model.Codex, time.Local)
	resolved := defaults.Availability
	if a.keys["fill_time"] {
		if a.fillTime > defaults.WindowDuration {
			return nil, availabilityError("fill_time", "must not exceed the short window duration")
		}
		resolved.FillTime = a.fillTime
	}
	if a.keys["windows_per_day"] {
		resolved.WindowsPerDay = a.windows
	}
	if a.keys["max_windows_per_day"] {
		resolved.MaxWindowsPerDay = a.ceiling
	}
	if resolved.MaxWindowsPerDay < resolved.WindowsPerDay {
		return nil, availabilityError("max_windows_per_day", "must be at least windows_per_day")
	}
	if a.keys["weekend_mode"] {
		resolved.WeekendMode = a.mode
	}
	for day := time.Sunday; day <= time.Saturday; day++ {
		group := "weekdays"
		if day == time.Saturday || day == time.Sunday {
			group = "weekend"
		}
		if bands, ok := a.bands[group]; ok {
			resolved.Bands[day] = bands
		}
		if bands, ok := a.bands[strings.ToLower(day.String())]; ok {
			resolved.Bands[day] = bands
		}
	}
	return &resolved, nil
}

func parseBands(key, value string) ([]plan.Band, error) {
	list, ok := stringList(value)
	if !ok || len(list) == 0 {
		return nil, availabilityError(key, "expected one or more bands in HH:MM-HH:MM format")
	}
	bands := make([]plan.Band, 0, len(list))
	for _, entry := range list {
		from, to, separated := strings.Cut(entry, "-")
		start, validStart := clockTime(from, false)
		end, validEnd := clockTime(to, true)
		if !separated || !validStart || !validEnd {
			return nil, availabilityError(key, "invalid clock time; expected HH:MM (24:00 only as the end)")
		}
		if end < start {
			return nil, availabilityError(key, "band crosses midnight; start must precede end")
		}
		if end == start {
			return nil, availabilityError(key, "start must precede end")
		}
		bands = append(bands, plan.Band{Start: start, End: end})
	}
	slices.SortFunc(bands, func(a, b plan.Band) int { return cmp.Compare(a.Start, b.Start) })
	for i := 1; i < len(bands); i++ {
		if bands[i].Start < bands[i-1].End {
			return nil, availabilityError(key, "bands overlap")
		}
	}
	return bands, nil
}

func clockTime(value string, end bool) (time.Duration, bool) {
	if value == "24:00" && end {
		return 24 * time.Hour, true
	}
	t, err := time.Parse("15:04", value)
	if err != nil || t.Format("15:04") != value {
		return 0, false
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, true
}
