package kit

import (
	"testing"
	"time"
)

func TestFormatTimestamp(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 2, 14, 50, 0, 0, loc)
	for _, tc := range []struct {
		name string
		at   time.Time
		want string
	}{
		{"zero", time.Time{}, ""},
		{"same day", time.Date(2026, 12, 2, 10, 0, 0, 0, loc), "10:00"},
		{"cross day same year", time.Date(2026, 12, 1, 10, 0, 0, 0, loc), "12-01 10:00"},
		{"cross year", time.Date(2025, 12, 1, 10, 0, 0, 0, loc), "2025-12-01 10:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatTimestamp(tc.at, now); got != tc.want {
				t.Fatalf("FormatTimestamp(%v) = %q, want %q", tc.at, got, tc.want)
			}
		})
	}
	ms := time.Date(2026, 12, 1, 9, 5, 0, 0, loc).UnixMilli()
	if got := FormatTimestampMs(ms, now); got != "12-01 09:05" {
		t.Fatalf("FormatTimestampMs = %q, want 12-01 09:05", got)
	}
	if got := FormatTimestampMs(0, now); got != "" {
		t.Fatalf("FormatTimestampMs(0) = %q, want empty", got)
	}
}

func TestFormatDuration(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, ""},
		{0, "0s"},
		{9 * time.Second, "9s"},
		{65 * time.Second, "1m05s"},
		{3725 * time.Second, "1h02m05s"},
	} {
		if got := FormatDuration(tc.d); got != tc.want {
			t.Fatalf("FormatDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestCombineLocalDateTime(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Date(2026, time.March, 8, 12, 0, 0, 0, loc)
	clock := func(hour int) time.Time { return time.Date(2026, time.January, 1, hour, 30, 0, 0, loc) }
	at := time.Date(2026, time.March, 8, 3, 30, 0, 0, loc).UnixMilli()
	for _, tc := range []struct {
		name           string
		day, clock     time.Time
		original, want int64
		ok             bool
	}{
		{"missing date", time.Time{}, clock(1), 0, 0, false},
		{"missing time", date, time.Time{}, 0, 0, false},
		{"spring gap", date, clock(2), 0, 0, false},
		{"fall overlap", time.Date(2026, time.November, 1, 12, 0, 0, 0, loc), clock(1), 0, 0, false},
		{"after transition", date, clock(3), at - 1, at, true},
		{"unchanged milliseconds", date, clock(3), at + 999, at + 999, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := CombineLocalDateTime(tc.day, tc.clock, tc.original, loc); got != tc.want || ok != tc.ok {
				t.Fatalf("got (%d, %v), want (%d, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}
