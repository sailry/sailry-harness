package i18n

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Ago is how long before now a moment was, in the window's language: just
// now, then whole minutes, hours or days ago. A future moment is just now.
func Ago(c *ui.Context, at, now time.Time) string {
	switch d := now.Sub(at); {
	case d < time.Minute:
		return T(c, "notifications_time_now")
	case d < time.Hour:
		return T(c, "notifications_time_minutes", "count", int(d/time.Minute))
	case d < 24*time.Hour:
		return T(c, "notifications_time_hours", "count", int(d/time.Hour))
	default:
		return T(c, "notifications_time_days", "count", int(d/(24*time.Hour)))
	}
}
