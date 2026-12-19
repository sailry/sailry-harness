package conversation

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// ContextStats is what a session's context meter shows: the window's
// occupancy, the session's usage, its time and its connection. A nil amount
// is unmeasured. Durations are in microseconds.
type ContextStats struct {
	Model string
	// Tokens is the context used, estimated where no request reported it.
	Tokens    *uint64
	Estimated bool
	// Limit is the model's window, Threshold the size that starts automatic
	// compaction and Reserve the room kept for output; 0 where unknown.
	Limit, Threshold, Reserve uint64
	Compacting                bool
	Compactions               uint64
	// Steps are each turn's latest request, oldest first; Parts the context
	// categories summed over them.
	Steps    []ContextStep
	Parts    []ContextPart
	Complete bool
	// LastCompaction is the latest compaction, nil for none; Reveal scrolls
	// the transcript to it, nil where it cannot.
	LastCompaction *ContextCompaction

	// Total input includes cache reads. Current counts describe one request;
	// Input and Cached cover the session.
	CurrentInput, CurrentCached *uint64
	// PreviousCacheRate is the preceding request's measured percentage in
	// the same session, never a fallback to an older sample or another run.
	PreviousCacheRate *float64
	// Token counts are lower bounds if some responses or runs are missing.
	PartialTokens bool

	Turns                            *uint64
	Cost                             string
	Input, Output, Cached, Reasoning *uint64
	Tools                            []ContextTool
	ToolCalls                        *uint64
	Children, Delegated              uint64

	Active *uint64
	Phases []ContextPhase
	Speed  *float64

	// RecentSpeed/AvgSpeed and RecentFirstToken/AvgFirstToken separate the
	// latest observed step from the Bot's session/group average.
	RecentSpeed      *float64
	AvgSpeed         *float64
	RecentFirstToken *uint64
	AvgFirstToken    *uint64
	RecentTurns      *uint64
	AvgTurns         *float64
	RunCount         int

	Response, FirstToken, Elapsed        *uint64
	PairedResponse, WaitingAfterResponse *uint64

	// Peers lists the primary conversation and its distinct participating Bots
	// so telemetry popovers can switch perspectives in place.
	Peers []ContextMeterPeer
}

// ContextMeterPeer is one selectable Bot inside the composer telemetry popovers.
type ContextMeterPeer struct {
	ID        string
	RoleID    string
	Avatar    string
	Name      string
	TaskTitle string
	Model     string
	Status    string // running, waiting, completed, failed, idle
	Primary   bool
	RunCount  int
	Stats     *ContextStats
	Loading   bool
	OnSelect  func()
}

// ContextStep is a turn's latest request as a bar of the history.
type ContextStep struct {
	Speed        *float64
	FirstTokenUs *uint64
	ID           string
	Step         uint64
	Tokens       *uint64
	Estimated    bool
	Model        string
	Limit        uint64
	Parts        []ContextPart
	Complete     bool
}

// ContextPart is a category of the context: its label key, tokens and chart
// color (theme Chart index). Identified estimates the source text it found.
type ContextPart struct {
	Key        string
	Tokens     *uint64
	Chart      int
	Identified bool
}

// ContextTool is a tool and how often the session called it.
type ContextTool struct {
	Name  string
	Count uint64
}

// ContextPhase is a part of the session's active time: its label key,
// microseconds and chart color, -1 for the muted one.
type ContextPhase struct {
	Key    string
	Micros uint64
	Chart  int
}

// ContextCompaction is the latest compaction's outcome.
type ContextCompaction struct {
	Succeeded bool
	Reveal    func()
}

// ContextMeterState is a meter's popover: whether it shows, whether it shows
// the details, the history step chosen and the folds open.
type ContextMeterState struct {
	Open, Expanded bool
	Selected       string
	// ActivePopover keeps quota/tps/turns/context popovers mutually exclusive.
	ActivePopover string
	meterPopovers
	// ActivePeer holds the selected Bot group ID ("" for primary).
	ActivePeer string
	// Compact narrows the strip on tight widths, keeping the context ring.
	Compact bool
	// Simple renders a single compact inline ring button (for Bot/Group composer
	// toolbars) with a consumer-friendly summary popover and no details drawer.
	Simple bool
	// SimpleFooter, when non-nil with Simple, replaces the developer telemetry
	// tiles with a custom footer (e.g. used & remaining credits) below the
	// context window and compaction summary.
	SimpleFooter func(*ui.Context)
	folds        map[string]bool
	// Metrics are the usage figures the summary lists under the context:
	// the providers' quotas as bars, then each owner's figures; nil for
	// none. The composer supplies it when mounting the meter.
	Metrics func(c *ui.Context) MetricSet
}

func (s *ContextMeterState) fold(id string) bool { return s.folds[id] }

func (s *ContextMeterState) toggle(id string) {
	if s.folds == nil {
		s.folds = map[string]bool{}
	}
	s.folds[id] = !s.folds[id]
}

// percent is the part of the window used, -1 where either is unknown.
func (d *ContextStats) percent() float64 {
	if d.Tokens == nil || d.Limit == 0 {
		return -1
	}
	return float64(*d.Tokens) * 100 / float64(d.Limit)
}

// State is the occupancy in a word, as its i18n key, and its tone: measured
// against the compaction threshold where there is one, else against the
// window. The meter's name is the title and that word.
func (d *ContextStats) State() (string, kit.Tone) {
	switch {
	case d.Compacting:
		return "meter_compacting", kit.Info
	case d.Tokens == nil || d.Limit == 0:
		return "meter_state_unknown", kit.Neutral
	}
	whole := d.Limit
	if d.Threshold > 0 && d.Threshold < whole {
		whole = d.Threshold
	}
	switch f := float64(*d.Tokens) / float64(whole); {
	case f < 0.5:
		return "meter_state_plenty", kit.Info
	case f < 0.8:
		return "meter_state_filling", kit.Info
	case d.percent() >= 100:
		return "meter_state_near", kit.Negative
	}
	return "meter_state_near", kit.Caution
}

func (d *ContextStats) remaining(limit uint64) *uint64 {
	if d.Tokens == nil || limit == 0 {
		return nil
	}
	remaining := limit - min(limit, *d.Tokens)
	return &remaining
}

const contextUnknown = "—"

// Cached input and reasoning are subsets, not additional tokens.
func (d *ContextStats) totalTokens() string {
	if d.Input == nil && d.Output == nil {
		return contextUnknown
	}
	var n uint64
	if d.Input != nil {
		n += *d.Input
	}
	if d.Output != nil {
		n += *d.Output
	}
	return d.usageCount(n)
}

func (d *ContextStats) usageCount(n uint64) string {
	if d.PartialTokens {
		return fmt.Sprintf("≥ %d", n)
	}
	return Count(int(n))
}

// CacheHitRate returns the percentage of input tokens read from cache.
// A missing measurement is distinct from a reported zero.
func CacheHitRate(input, cached *uint64) (float64, bool) {
	if input == nil || *input == 0 || cached == nil || *cached > *input {
		return 0, false
	}
	return float64(*cached) * 100 / float64(*input), true
}

// Reserve the two endpoints for actual zero and full cache hits.
func CacheHitLabel(rate float64) string {
	rounded := math.Round(rate*10) / 10
	if rounded == 100 && rate < 100 {
		return ">99.9%"
	}
	if rounded == 0 && rate > 0 {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", rounded)
}

func contextBoundLabel(n uint64) string {
	if n == 0 {
		return contextUnknown
	}
	return tokenLabel(&n, false)
}

// percentLabel writes a share with one decimal under 10%, whole above.
func percentLabel(v float64) string {
	if v < 10 {
		return fmt.Sprintf("%.1f%%", v)
	}
	return fmt.Sprintf("%.0f%%", math.Min(v, 999))
}

// contextDuration writes microseconds as the statistics do: milliseconds
// under a second, seconds under a minute, then minutes and seconds.
func contextDuration(c *ui.Context, us uint64) string {
	switch {
	case us < 1_000_000:
		return strings.ReplaceAll(i18n.T(c, "meter_duration_ms"), "%{value}", fmt.Sprintf("%.1f", float64(us)/1000))
	case us < 60_000_000:
		return strings.ReplaceAll(i18n.T(c, "meter_duration_s"), "%{value}", fmt.Sprintf("%.2f", float64(us)/1_000_000))
	}
	return strings.NewReplacer("%{minutes}", fmt.Sprint(us/60_000_000), "%{seconds}", fmt.Sprint(us/1_000_000%60)).
		Replace(i18n.T(c, "meter_minutes"))
}

// tokenLabel is a token count, marked ≈ where estimated, — where unknown.
func tokenLabel(n *uint64, estimated bool) string {
	if n == nil {
		return contextUnknown
	}
	if estimated {
		return "≈ " + Count(int(*n))
	}
	return Count(int(*n))
}
