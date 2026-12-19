package conversation

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

const (
	popoverQuota   = "quota"
	popoverTPS     = "tps"
	popoverTurns   = "turns"
	popoverContext = "context"
)

type quotaChipChoice struct {
	Provider string
	RowLabel string
	Label    string
	Percent  float64
	balance  string
	icon     *ui.SVG
	tier     int
	primary  bool
}

// A provider can report an absolute balance with no known capacity.
// Keep simple footer values without account details in the context summary.
func hasQuotaDetails(m Metric) bool {
	for _, row := range m.Rows {
		if row.Meter || (row.Key != "reset" && strings.TrimSpace(row.Value) != "" && strings.TrimSpace(m.Value) != "") {
			return true
		}
	}
	return false
}

func collectQuotaMetrics(lead []Metric) []Metric {
	var out []Metric
	for _, m := range lead {
		if hasQuotaDetails(m) {
			out = append(out, m)
		}
	}
	return out
}

// pickPrimaryQuotaChip picks ONE single quota window for the bottom bar across
// all team providers/pools: the window with the highest usage (i.e. lowest
// remaining percentage), breaking ties by primary provider then shorter window
// (5h -> 7d -> 30d).
func pickPrimaryQuotaChip(metrics []Metric) (quotaChipChoice, bool) {
	if len(metrics) == 0 {
		return quotaChipChoice{}, false
	}
	var best quotaChipChoice
	found := false
	for _, m := range metrics {
		for _, r := range m.Rows {
			if !r.Meter {
				continue
			}
			short, tier := classifyQuotaRow(r)
			cand := quotaChipChoice{
				Provider: strings.TrimSpace(m.Label),
				RowLabel: strings.TrimSpace(r.Label),
				Label:    short,
				Percent:  math.Max(0, math.Min(100, r.Progress)),
				tier:     tier,
				primary:  m.Primary,
			}
			if !found || isMoreUrgentQuota(cand, best) {
				best = cand
				found = true
			}
		}
	}
	if !found {
		// Amounts from different providers cannot be compared. Prefer the
		// selected provider, keeping the declared order for ties.
		for _, m := range metrics {
			if (found && !m.Primary) || !hasQuotaDetails(m) {
				continue
			}
			best = quotaChipChoice{Provider: m.Label, balance: m.Value, icon: m.Icon}
			found = true
			if m.Primary {
				break
			}
		}
	}
	return best, found
}

// isMoreUrgentQuota orders by lowest remaining percentage first (most used),
// breaking ties by primary provider and then shorter window tier (5h -> 7d).
func isMoreUrgentQuota(a, b quotaChipChoice) bool {
	if math.Abs(a.Percent-b.Percent) > 0.05 {
		return a.Percent < b.Percent
	}
	if a.primary != b.primary {
		return a.primary
	}
	return a.tier < b.tier
}

func classifyQuotaRow(r Row) (shortLabel string, tier int) {
	k := strings.ToLower(r.Key)
	l := strings.ToLower(strings.TrimSpace(r.Label))
	switch {
	case strings.Contains(k, "five_hour") || l == "5h" || strings.HasSuffix(l, " 5h"):
		return "5h", 1
	case strings.Contains(k, "seven_day") || l == "7d" || strings.HasSuffix(l, " 7d"):
		return "7d", 2
	case strings.Contains(k, "monthly") || strings.Contains(k, "thirty_day") || strings.Contains(l, "30"):
		return "30d", 3
	default:
		lbl := strings.TrimSpace(r.Label)
		if lbl == "" {
			lbl = "quota"
		}
		return lbl, 4
	}
}

func quotaChipPercentLabel(pct float64) string {
	return fmt.Sprintf("%.0f%%", math.Round(math.Max(0, math.Min(100, pct))))
}

func quotaRingTone(remPct float64) kit.Tone {
	switch {
	case remPct <= 5:
		return kit.Negative
	case remPct <= 25:
		return kit.Caution
	default:
		return kit.Positive
	}
}

func shortResetLabel(detail string) string {
	// Trim leading "YYYY-" when formatted as "YYYY-MM-DD HH:MM" to keep popover rows compact.
	if len(detail) == 16 && detail[4] == '-' && detail[7] == '-' && detail[10] == ' ' {
		return detail[5:]
	}
	return detail
}

func quotaPopoverWidth(metrics []Metric) float32 {
	for _, m := range metrics {
		meters := 0
		for _, r := range m.Rows {
			if r.Meter {
				meters++
			}
		}
		if meters > 1 {
			return 428
		}
	}
	return 356
}

func formatQuotaPercent(remPct float64) string {
	clamped := math.Max(0, math.Min(100, remPct))
	rounded := math.Round(clamped*10) / 10
	if rounded == math.Trunc(rounded) {
		return fmt.Sprintf("%.0f%%", rounded)
	}
	return fmt.Sprintf("%.1f%%", rounded)
}

func quotaTileValueText(row Row, remPct float64) string {
	if v := strings.TrimSpace(row.Value); v != "" {
		return v
	}
	return formatQuotaPercent(remPct)
}

func formatAvgTurns(v float64) string {
	if math.Abs(v-math.Round(v)) < 0.05 {
		return fmt.Sprintf("%.0f", math.Round(v))
	}
	return fmt.Sprintf("%.1f", v)
}

func resolvePeerStats(s *ContextMeterState, d *ContextStats) (*ContextStats, bool) {
	if len(d.Peers) == 0 {
		return d, false
	}
	if s.ActivePeer != "" {
		for _, peer := range d.Peers {
			if peer.ID == s.ActivePeer {
				if peer.Stats != nil {
					return peer.Stats, peer.Loading
				}
				return nil, peer.Loading
			}
		}
		s.ActivePeer = ""
	}
	for _, peer := range d.Peers {
		if peer.Primary && peer.Stats != nil {
			return peer.Stats, peer.Loading
		}
	}
	return d, false
}

func peerAvatarMetrics(count int, maxWidth float32) (btnSize, avSize, gap float32) {
	if count <= 5 {
		return 34, 28, 6
	}
	gap = 4
	if count >= 8 {
		gap = 2
	}
	avail := maxWidth - float32(count-1)*gap
	btnSize = min(float32(34), max(float32(18), avail/float32(count)))
	inset := float32(6)
	if btnSize < 26 {
		inset = 4
	}
	avSize = max(float32(14), btnSize-inset)
	return btnSize, avSize, gap
}
