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
