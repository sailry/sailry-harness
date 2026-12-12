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

// FormatAge renders t as a compact relative age ("45s", "12m", "1h", "2d")
// matching Harness sidebar rows, returning "" for zero times.
func FormatAge(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	d := max(now.Sub(t), 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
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

// CombineLocalDateTime joins two picker values, rejecting local times that
// are missing or ambiguous across an offset change. Preserve the original
// milliseconds if the pickers still show the same second.
func CombineLocalDateTime(datePart, timePart time.Time, original int64, loc *time.Location) (int64, bool) {
	if datePart.IsZero() || timePart.IsZero() {
		return 0, false
	}
	if loc == nil {
		loc = time.Local
	}
	year, month, day := datePart.In(loc).Date()
	hour, minute, second := timePart.In(loc).Clock()
	wall := time.Date(year, month, day, hour, minute, second, 0, time.UTC)
	var match int64
	found := false
	for _, observed := range []time.Time{wall.Add(-48 * time.Hour), wall, wall.Add(48 * time.Hour)} {
		_, offset := observed.In(loc).Zone()
		at := wall.Add(-time.Duration(offset) * time.Second)
		if _, actual := at.In(loc).Zone(); actual != offset {
			continue
		}
		if found && match != at.UnixMilli() {
			return 0, false
		}
		match, found = at.UnixMilli(), true
	}
	if found && original > 0 && time.UnixMilli(original).Truncate(time.Second).UnixMilli() == match {
		return original, true
	}
	return match, found
}
