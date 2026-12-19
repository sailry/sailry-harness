package conversation

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
)

// Metric is a figure of the context bar: its label, icon and value as shown,
// and what its hover card lists under them (conversation/usage.rs Metric,
// usage/external.rs). Rows without a meter come first, the meters after a
// divider. Panel, a package's own details, takes the rows' place; Width is
// the card's, 0 for usageWidth. Order places the figure among those drawn
// side by side, whatever its group.
type Metric struct {
	// ID keys the figure among those of the bar.
	ID       string
	Order    int
	Label    string
	Subtitle string
	Model    string
	Primary  bool
	Icon     *ui.SVG
	Value    string
	Rows     []Row
	Width    float32
	Panel    func(c *ui.Context)
}

// MetricSet is a composer's usage figures: the providers' (lead) and each
// owner's (groups), as the context meter's summary lists them.
type MetricSet struct {
	Lead   []Metric
	Groups [][]Metric
}

// Row is a line of a metric's card: a label and its value, and with Meter a
// bar filled to Progress, 0 to 100.
type Row struct {
	Key          string
	Label, Value string
	Detail       string
	Meter        bool
	Progress     float64
}

// Metrics are a sample conversation's tokens, speed, cost, cache and turns.
// A live session's are the packages' (the statistics and footer slots).
func Metrics(c *ui.Context, u *Usage) []Metric {
	if u == nil {
		return nil
	}
	return []Metric{
		{ID: "composer_tokens", Order: 0, Label: i18n.T(c, "composer_tokens"), Icon: icons.ChartPie, Value: Count(u.Tokens)},
		{ID: "composer_speed", Order: 10, Label: i18n.T(c, "composer_speed"), Icon: icons.Gauge, Value: fmt.Sprintf("%.0f/s", u.Speed)},
		{ID: "composer_cost", Order: 20, Label: i18n.T(c, "composer_cost"), Icon: icons.DollarSign, Value: fmt.Sprintf("%.2f", u.Cost)},
		{ID: "composer_cache", Order: 30, Label: i18n.T(c, "composer_cache"), Icon: icons.MemoryStick, Value: Count(u.Cached)},
		{ID: "composer_turns", Order: 40, Label: i18n.T(c, "composer_turns"), Icon: icons.MessagesSquare, Value: fmt.Sprint(u.Turns)},
	}
}

// Count writes a token count short: 950, 1.2k, 3.4M.
func Count(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 1_000_000:
		return trim(fmt.Sprintf("%.1f", float64(n)/1000)) + "k"
	}
	return trim(fmt.Sprintf("%.1f", float64(n)/1_000_000)) + "M"
}

func trim(s string) string {
	if len(s) > 2 && s[len(s)-2:] == ".0" {
		return s[:len(s)-2]
	}
	return s
}

// usageWidth is the figures' card and panel width; usageInset the room at
// their sides.
const (
	usageWidth = 300
	usageInset = 14
)

func hasMeterRows(figures []Metric) bool {
	for _, m := range figures {
		if m.Panel != nil {
			continue
		}
		for _, row := range m.Rows {
			if row.Meter {
				return true
			}
		}
	}
	return false
}

// usagePanelHeight bounds the compact button's panel, which scrolls past it:
// the window's height less usagePanelRoom where that is less, and never
// under usagePanelLeast (summary.rs: the viewport less 80, at most 560).
const (
	usagePanelHeight = 560
	usagePanelRoom   = 80
	usagePanelLeast  = 100
)

// UsageContext is a sample conversation's usage as the context meter reads
// it: the context used of the window where the usage knows the window, with
// the compaction at four fifths of it, the tokens, cost, speed and turns. A
// sample has no requests, so its details hold no history, time or
// connection.
func UsageContext(u *Usage, model string) *ContextStats {
	if u == nil {
		return nil
	}
	d := &ContextStats{Model: model, Cost: fmt.Sprintf("%.2f", u.Cost)}
	if u.Window > 0 {
		used := uint64(math.Max(0, math.Min(1, u.Context))*float64(u.Window) + 0.5)
		d.Tokens, d.Limit, d.Threshold = &used, uint64(u.Window), uint64(u.Window)*4/5
	}
	tokens, cached, turns, speed := uint64(u.Tokens), uint64(u.Cached), uint64(u.Turns), u.Speed
	d.Input, d.Cached, d.Turns, d.Speed = &tokens, &cached, &turns, &speed
	return d
}
