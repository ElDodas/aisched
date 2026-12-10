package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAvailabilityConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("AISCHED_CONFIG", file)
	data := `[availability]
weekdays = ["16:00-24:00", "09:00-14:00"]
friday = ["11:30-15:00"]
weekend = ["10:00-20:00"]
weekend_mode = "always"
windows_per_day = 1
max_windows_per_day = 2
fill_time = "2h30m"
`
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Availability
	if a == nil || a.WindowsPerDay != 1 || a.MaxWindowsPerDay != 2 || a.WeekendMode != "always" || a.FillTime != 150*time.Minute {
		t.Fatalf("availability = %+v", a)
	}
	for day, hours := range map[time.Weekday][]time.Duration{
		time.Monday:   {9 * time.Hour, 16 * time.Hour},
		time.Friday:   {11*time.Hour + 30*time.Minute},
		time.Saturday: {10 * time.Hour},
	} {
		got := a.Bands[day]
		if len(got) != len(hours) {
			t.Fatalf("%s bands = %v", day, got)
		}
		for i, start := range hours {
			if got[i].Start != start {
				t.Errorf("%s band %d = %+v, want start %v", day, i, got[i], start)
			}
		}
	}
}

func TestAvailabilityValidation(t *testing.T) {
	for _, tt := range []struct{ key, value, issue string }{
		{"weekdays", `["9:00-20:00"]`, "clock time"},
		{"weekdays", `["24:00-24:00"]`, "clock time"},
		{"weekdays", `["10:00-10:00"]`, "precede"},
		{"weekend", `["20:00-02:00"]`, "crosses midnight"},
		{"tuesday", `["12:00-17:00", "08:00-13:00"]`, "overlap"},
		{"fryday", `["09:00-24:00"]`, "unknown"},
		{"weekend_mode", `"sometimes"`, "at_risk"},
		{"windows_per_day", "0", "at least 1"},
		{"max_windows_per_day", "1", "at least windows_per_day"},
		{"fill_time", `"zero"`, "positive duration"},
		{"fill_time", `"0s"`, "positive duration"},
		{"fill_time", `"-1h"`, "positive duration"},
		{"fill_time", `"5h1s"`, "short window duration"},
	} {
		t.Run(tt.key+tt.value, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(file, []byte("[availability]\n"+tt.key+" = "+tt.value+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := ReadAvailability(file)
			if err == nil || !strings.Contains(err.Error(), "availability."+tt.key) || !strings.Contains(err.Error(), tt.issue) {
				t.Fatalf("expected error naming %s and %s, got %v", tt.key, tt.issue, err)
			}
		})
	}
}
