package kit

import (
	"fmt"
	"time"
)

// FormatTimestamp renders t as a compact standard wall-clock timestamp
// relative to now's local calendar:
//   - same day: "15:04"
//   - same year (different day): "01-02 15:04"
//   - different year: "2006-01-02 15:04"
func FormatTimestamp(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	lt := t.In(loc)
	ln := now.In(loc)
	y1, m1, d1 := lt.Date()
	y2, m2, d2 := ln.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return lt.Format("15:04")
	case y1 == y2:
		return lt.Format("01-02 15:04")
	default:
		return lt.Format("2006-01-02 15:04")
	}
}

// FormatTimestampMs formats a Unix millisecond timestamp using FormatTimestamp.
func FormatTimestampMs(unixMs int64, now time.Time) string {
	if unixMs <= 0 {
		return ""
	}
	return FormatTimestamp(time.UnixMilli(unixMs), now)
}

// FormatDuration formats an elapsed run duration as compact wall-clock time
// (e.g. "9s", "1m05s", "1h02m05s"), returning "" for negative durations.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		return ""
	}
	s := int(d / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	default:
		return fmt.Sprintf("%dh%02dm%02ds", s/3600, s/60%60, s%60)
	}
}
