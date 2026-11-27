package live

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The composer's context meter is the core's: the window's occupancy and the
// session's usage, read from the statistics the Node records for the
// session. Packages keep the composer's indicator slot for rings of their
// own (Context.Indicators).

type contextMeterCache struct {
	valid      bool
	statistics *protocol.ConversationStatistics
	model      string
	limit      uint32
	compacting bool
	revision   uint64
	comp       *composer.State
	indicator  func(*ui.Context)
}

// projectContextMeter gives a session's composer its context meter. A draft
// has no session and no meter.
func (r *Runtime) projectContextMeter(cv *viewmodel.Conversation, comp *composer.State, config protocol.SessionConfig) {
	comp.Indicator = nil
	session, exists := r.session(cv.ID)
	if !exists {
		if catalog := r.composerCatalogs[cv.ID]; catalog != nil {
			catalog.meter = contextMeterCache{}
		}
		return
	}
	history, loaded := r.conversationState(session.ID)
	if !loaded {
		if catalog := r.composerCatalogs[cv.ID]; catalog != nil {
			catalog.meter = contextMeterCache{}
		}
		return
	}
	compacting := slices.ContainsFunc(history.Snapshot.Drafts, func(draft protocol.ConversationDraft) bool {
		return draftPhase(draft.Parts) == conversation.Compacting
	}) || slices.ContainsFunc(history.Snapshot.Page.Runs, func(run protocol.ConversationRun) bool {
		return run.Kind == protocol.ConversationRunKindCompaction &&
			(run.Status == protocol.ConversationStatusQueued || run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusStopping)
	})
	limit := uint32(0)
	for _, provider := range r.snapshot().Providers {
		if provider.ID != config.Provider {
			continue
		}
		for _, model := range provider.Models {
			if model.ID == config.Model {
				limit = model.Context
			}
		}
	}
	statistics := history.Snapshot.Statistics
	revision := history.Snapshot.Page.Revision
	catalog := r.composerCatalog(cv.ID)
	cache := &catalog.meter
	if cache.valid && cache.model == config.Model && cache.limit == limit && cache.compacting == compacting && cache.revision == revision && cache.comp == comp {
		if cache.statistics == statistics {
			comp.Indicator = cache.indicator
			return
		}
		if sameComposerStatistics(cache.statistics, statistics) {
			cache.statistics = statistics
			comp.Indicator = cache.indicator
			return
		}
	}
	stats := contextStats(statistics, config.Model, limit, compacting)
	if statistics != nil && statistics.LastCompaction != nil && stats.LastCompaction != nil {
		sessionID := cv.ID
		target := *statistics.LastCompaction
		stats.LastCompaction.Reveal = func() {
			comp.Meter.Open = false
			if r.App.Messages.Reveal == nil {
				return
			}
			r.App.Messages.Reveal(sessionID, conversation.Match{
				Turn: -1, Target: target.Turn.String(), TurnSequence: target.TurnSequence, Entry: target.ID, Revision: revision,
			}, func(index int, found bool) {
				if found {
					r.App.Messages.List(sessionID).ScrollTo(index, ui.Center)
				}
			})
		}
	}
	indicator := func(c *ui.Context) { conversation.ContextMeter(c, &comp.Meter, stats) }
	*cache = contextMeterCache{
		valid:      true,
		statistics: statistics,
		model:      config.Model,
		limit:      limit,
		compacting: compacting,
		revision:   revision,
		comp:       comp,
		indicator:  indicator,
	}
	comp.Indicator = indicator
}

// contextStats are a session's statistics as the meter shows them. model and
// limit are the composer's selection: where the session's last request ran
// another model, its occupancy no longer applies and the meter shows the
// selected model's window unmeasured.
func contextStats(s *protocol.ConversationStatistics, model string, limit uint32, compacting bool) *conversation.ContextStats {
	d := &conversation.ContextStats{Model: model, Limit: uint64(limit), Compacting: compacting}
	if s == nil {
		return d
	}
	changed := model != "" && s.ContextModel != nil && model != *s.ContextModel
	if !changed {
		d.Tokens = s.ContextTokens
		if d.Tokens == nil {
			d.Tokens = s.ContextEstimate
		}
		d.Estimated = s.ContextTokens == nil && d.Tokens != nil
		if s.ContextModel != nil {
			d.Model = *s.ContextModel
		}
		if s.ContextLimit != nil {
			d.Limit = uint64(*s.ContextLimit)
		} else if d.Tokens != nil {
			d.Limit = 0
		}
	}
	if b := s.Budget; b != nil && b.Model == d.Model && uint64(b.ContextLimit) == d.Limit {
		d.Threshold, d.Reserve = b.TriggerTokens, uint64(b.OutputReserve)
	}
	o := s.Observations
	d.Compactions = o.Compactions
	d.Steps = contextSteps(o.Recent)
	d.Parts, d.Complete = contextAggregate(d.Steps)
	if r := s.LastCompaction; r != nil && r.ID != "" && r.TurnSequence > 0 {
		d.LastCompaction = &conversation.ContextCompaction{Succeeded: r.Outcome.Kind == "succeeded"}
	}

	turns := s.Turns
	d.Turns = &turns
	if s.Cost != nil && s.Cost.Responses == s.Responses {
		d.Cost = fmt.Sprintf("%d.%02d", s.Cost.UsdMicros/1_000_000, s.Cost.UsdMicros%1_000_000/10_000)
	}
	if u := s.Usage; u != nil {
		d.Input, d.Output = &u.Input, &u.Output
		if o.CacheRead != nil && s.IncompleteTokenResponses == 0 {
			d.Cached = &u.CachedInput
		}
	}
	if len(o.Recent) > 0 {
		attempts := o.Recent[len(o.Recent)-1].Attempts
		if len(attempts) > 0 {
			last := attempts[len(attempts)-1]
			if u := last.Usage; u != nil {
				d.CurrentInput = &u.Input
				if last.CacheReported {
					d.CurrentCached = &u.CachedInput
				}
			}
		}
	}
	d.Reasoning = o.Reasoning
	grouped := make(map[string]uint64, len(o.Tools))
	var calls uint64
	for name, count := range o.Tools {
		grouped[contextToolName(name)] += count
		calls += count
	}
	if len(grouped) > 0 {
		d.Tools = make([]conversation.ContextTool, 0, len(grouped))
		for name, count := range grouped {
			d.Tools = append(d.Tools, conversation.ContextTool{Name: name, Count: count})
		}
		slices.SortFunc(d.Tools, func(a, b conversation.ContextTool) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Name, b.Name))
		})
	}
	d.ToolCalls = &calls
	d.Children = o.Children
	if t := s.Delegated.Tokens; t != nil {
		d.Delegated = t.Input + t.Output
	}

	d.Active = o.Phases.ActiveUs
	d.Phases = make([]conversation.ContextPhase, 0, 4)
	for _, phase := range [4]struct {
		key   string
		value *uint64
		chart int
	}{
		{"meter_wait", o.Phases.WaitingUs, 2}, {"meter_reply", o.Phases.OutputUs, 5},
		{"meter_tools_time", o.Phases.ToolsUs, 3}, {"meter_other", o.Phases.OtherUs, -1},
	} {
		if phase.value != nil {
			d.Phases = append(d.Phases, conversation.ContextPhase{Key: phase.key, Micros: *phase.value, Chart: phase.chart})
		}
	}
	if len(d.Phases) == 0 {
		d.Phases = nil
	}
	if throughput := s.Throughput; throughput != nil && throughput.ElapsedUs > 0 {
		speed := modelTPS(throughput.OutputTokens, throughput.ElapsedUs)
		d.Speed = &speed
	}
	d.PairedResponse, d.WaitingAfterResponse = o.Latency.PairedResponseUs, o.Latency.WaitingUs
	d.Response, d.FirstToken, d.Elapsed = o.Latency.ResponseUs, o.Latency.FirstTokenUs, o.Latency.ElapsedUs
	return d
}

func modelTPS(outputTokens, elapsedUs uint64) float64 {
	return float64(outputTokens) * 1_000_000 / float64(elapsedUs)
}

// contextCategories are the context's categories in the meter's order, with
// their label keys and chart colors.
var contextCategories = []struct {
	kind  protocol.ConversationObservationCategoryKind
	key   string
	chart int
}{
	{"system", "meter_system", 4}, {"tools", "meter_tools", 1}, {"user", "meter_user", 3}, {"skills", "meter_skills", 5},
	{"injected", "meter_injected", 4}, {"assistant", "meter_assistant", 2}, {"results", "meter_results", 3},
}

// identifiedMethod is the estimate of the source text a category's content
// was identified as, which the details note.
const identifiedMethod = "identified_source_characters_quarter"

// contextSteps keeps each turn's latest request, never a sum of its
// requests, in the turns' order. A request without its turn or its place in
// it is left out rather than shown as an invented step.
func contextSteps(recent []protocol.ConversationObservationRequest) []conversation.ContextStep {
	if len(recent) == 0 {
		return nil
	}
	turns := make(map[protocol.TurnID]int, len(recent))
	steps := make([]conversation.ContextStep, 0, len(recent))
	for _, request := range recent {
		if request.Turn == (protocol.TurnID{}) || request.TurnIndex == nil || *request.TurnIndex < 1 {
			continue
		}
		at, seen := turns[request.Turn]
		id := ""
		if seen {
			id = steps[at].ID
		} else {
			id = request.Turn.String()
		}
		step := conversation.ContextStep{ID: id, Step: *request.TurnIndex, Model: request.Model}
		if request.ContextLimit != nil {
			step.Limit = uint64(*request.ContextLimit)
		}
		if len(request.Attempts) > 0 {
			attempt := request.Attempts[len(request.Attempts)-1]
			step.Complete = attempt.CompleteContext
			step.FirstTokenUs = attempt.FirstTokenUs
			step.Parts = make([]conversation.ContextPart, len(contextCategories))
			whole, known := uint64(0), true
			for i, category := range contextCategories {
				part := conversation.ContextPart{Key: category.key, Chart: category.chart}
				for _, value := range attempt.Categories {
					if value.Kind == category.kind {
						part.Tokens = value.Tokens
						part.Identified = value.Method != nil && *value.Method == identifiedMethod
					}
				}
				if part.Tokens == nil {
					known = false
				} else {
					whole += *part.Tokens
				}
				step.Parts[i] = part
			}
			if u := attempt.Usage; u != nil {
				total := u.Input + u.Output
				step.Tokens = &total
				if elapsed := attempt.ElapsedUs; elapsed != nil && *elapsed > 0 &&
					(step.FirstTokenUs == nil || *step.FirstTokenUs <= *elapsed) {
					speed := modelTPS(u.Output, *elapsed)
					step.Speed = &speed
				}
			} else if attempt.CompleteContext && known {
				step.Tokens, step.Estimated = &whole, true
			}
		}
		if seen {
			steps[at] = step
			continue
		}
		turns[request.Turn] = len(steps)
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		return nil
	}
	slices.SortStableFunc(steps, func(a, b conversation.ContextStep) int { return cmp.Compare(a.Step, b.Step) })
	return steps
}

// contextAggregate sums the steps' categories, a category unknown where a
// step does not know it, and reports whether every step saw its whole
// context.
func contextAggregate(steps []conversation.ContextStep) ([]conversation.ContextPart, bool) {
	if len(steps) == 0 {
		return nil, false
	}
	complete := true
	parts := make([]conversation.ContextPart, len(contextCategories))
	for i, category := range contextCategories {
		parts[i] = conversation.ContextPart{Key: category.key, Chart: category.chart, Identified: true}
		var sum uint64
		known := true
		for _, step := range steps {
			if i >= len(step.Parts) || step.Parts[i].Tokens == nil {
				known = false
				continue
			}
			sum += *step.Parts[i].Tokens
			parts[i].Identified = parts[i].Identified && step.Parts[i].Identified
		}
		if known {
			parts[i].Tokens = &sum
		}
	}
	for _, step := range steps {
		complete = complete && step.Complete
	}
	return parts, complete
}

// Model-facing tool aliases carry package and MCP digests; the meter counts
// a tool by its own name, an MCP tool's as its calls show it.
var pluginToolAlias = regexp.MustCompile(`^plugin_[0-9a-f]{16}_(.+)$`)

func contextToolName(name string) string {
	if strings.HasPrefix(name, "plugin_") {
		if m := pluginToolAlias.FindStringSubmatch(name); m != nil {
			return m[1]
		}
	}
	if display, ok := mcp.AliasDisplay(name); ok {
		return display.Label
	}
	return name
}
