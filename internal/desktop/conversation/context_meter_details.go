package conversation

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// The context meter's details: the occupancy with its history of steps, the
// session's usage, its active time and its connection.

// historySlots is how many steps the history draws: fixed slots keep the
// bars' width, empty ones a short stub.
const (
	historySlots  = 16
	historyHeight = 34
	historyStub   = 3
)

const contextTPSLabel = "TPS"

func (d *ContextStats) occupancyAside(c *ui.Context) string {
	var parts []string
	if d.Model != "" {
		parts = append(parts, d.Model)
	}
	if d.Compactions > 0 {
		parts = append(parts, i18n.T(c, "meter_compactions", "count", Count(int(d.Compactions))))
	}
	return strings.Join(parts, " · ")
}

// stepTip is a step's hover card: the step over a row for each measured
// field, those not measured left out.
func stepTip(c *ui.Context, step *ContextStep) kit.ChartTip {
	tip := kit.ChartTip{Heading: strings.ReplaceAll(i18n.T(c, "meter_step"), "%{count}", fmt.Sprint(step.Step))}
	if step.Tokens != nil {
		tip.Rows = append(tip.Rows, kit.ChartTipRow{Label: i18n.T(c, "meter_tokens"), Value: tokenLabel(step.Tokens, step.Estimated)})
	}
	if step.Model != "" {
		tip.Rows = append(tip.Rows, kit.ChartTipRow{Label: i18n.T(c, "meter_model"), Value: step.Model})
	}
	if step.Speed != nil {
		tip.Rows = append(tip.Rows, kit.ChartTipRow{Label: contextTPSLabel, Value: fmt.Sprintf("%.1f", *step.Speed)})
	}
	if step.FirstTokenUs != nil {
		tip.Rows = append(tip.Rows, kit.ChartTipRow{Label: i18n.T(c, "meter_first_response"), Value: contextDuration(c, *step.FirstTokenUs)})
	}
	return tip
}

// Latency colors: an API response over a second is slow and over three very
// slow; a first token after ten seconds is slow and after fifteen very slow.
const (
	responseSlow, responseVerySlow = 1_000_000, 3_000_000
	firstSlow, firstVerySlow       = 10_000_000, 15_000_000
)
