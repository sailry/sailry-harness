package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const maxLongTaskDuration = 24 * time.Hour

var errLongTaskDeadline = errors.New("long task paused at its time limit; review progress before continuing")

// The active turn owns the deadline, tool ledger and all continuation attempts.
// No new user input, session, job or plugin callback is created for a retry.
type longTask struct {
	mode      model.PersistentMode
	deadline  time.Time
	continued bool
	stalled   int
	evidence  map[[sha256.Size]byte]struct{}
}

func longTaskContext(parent context.Context, inv *store.AgentInvocation, now time.Time) (context.Context, context.CancelFunc, longTask) {
	if !inv.IsLongTask() {
		ctx, cancel := context.WithCancel(parent)
		return ctx, cancel, longTask{}
	}
	b := model.Binding{Provider: *inv.Provider, Config: inv.Turn.Config, Session: inv.Session.ID, Turn: inv.Turn.ID}
	duration := model.PersistentBudgetFor(b)
	if duration <= 0 || duration > maxLongTaskDuration {
		duration = maxLongTaskDuration
	}
	ctx, cancel := context.WithTimeoutCause(parent, duration, errLongTaskDeadline)
	return ctx, cancel, longTask{mode: model.PersistentModeFor(b), deadline: now.Add(duration)}
}

func (p longTask) instructions(projectTask bool) string {
	if p.mode == "" {
		return ""
	}
	message := "Long task for this turn only. Keep the user's original scope, permissions and acceptance criteria. Work through remaining steps, verify the outcome and finish immediately once the task is complete. Never invent extra work to use the budget. Respect all stops and approval decisions. If blocked, explain the specific blocker and stop. Never replay an action whose outcome is unknown. After 120 seconds, an unanswered choice defaults to the first recommended option and pending tool approvals are granted once. An automatic recommendation is not a user statement or authorization. Never infer an answer to a free-text question."
	if p.mode == model.PersistentManaged {
		message += " For multi-step work, keep update_plan current when available. Leave only actionable unfinished work pending, and close the plan when verified. Do not mark unverified work complete."
	}
	if projectTask {
		message += " If blocked, report needs_input once and end the turn. Put delivery evidence in the final answer. The runtime submits it once at completion."
	}
	return message + " The hard deadline is " + p.deadline.UTC().Format(time.RFC3339) + "."
}

func longTaskFault(reason string) *protocol.Fault {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: reason}
}

// Only a verified plan receipt in this turn can request more autonomous work.
// Changes to the plan itself and repeated final answers are not work evidence.
func (r *Runtime) continueLongTask(x *execution, records []canonical.Record) (bool, error) {
	p := &x.persistence
	if p.mode == "" {
		return false, nil
	}
	if !r.clock.Now().Before(p.deadline) {
		return false, longTaskFault(errLongTaskDeadline.Error())
	}
	turn := x.inv.Run.Turn
	current := currentTaskRecords(records, turn)
	if x.inv.ProjectTask != nil {
		var waiting bool
		err := r.db.Read(x.ctx, func(db *sql.Conn) error {
			work, err := store.ListProjectTaskWork(x.ctx, db, protocol.ListProjectTaskWorkInput{Task: &x.inv.ProjectTask.ID}, nil)
			if err == nil && len(work.Tasks) == 1 {
				w := work.Tasks[0]
				waiting = w.ReportTurn != nil && *w.ReportTurn == turn && w.State == protocol.ProjectTaskWorkNeedsInput
			}
			return err
		})
		if err != nil || waiting {
			return false, err
		}
	}
	x.observedMu.Lock()
	expired := x.observed.Expired > 0
	x.observedMu.Unlock()
	if expired {
		// The model has already received the timeout and produced its reply.
		// Keep that reply, but never force another pass on a stale plan.
		return false, nil
	}
	if store.LatestAgentPlan(current) == nil {
		return false, nil
	}
	// A native final answer ends the provider turn. Reopening it here would
	// reset its budget and turn a single execution into two independent loops.
	if p.mode != model.PersistentManaged {
		return false, longTaskFault("long task paused with unfinished plan steps")
	}
	evidence, present := lastWorkReceipt(current)
	_, seen := p.evidence[evidence]
	if p.continued && (!present || seen) {
		p.stalled++
		if p.stalled >= 2 {
			return false, longTaskFault("long task paused after two continuations without progress")
		}
	} else {
		p.stalled = 0
	}
	if present {
		if p.evidence == nil {
			p.evidence = make(map[[sha256.Size]byte]struct{})
		}
		p.evidence[evidence] = struct{}{}
	}
	p.continued = true
	const note = "This turn still has unfinished plan steps. Continue only actionable work within the original scope. If already done, settle the plan without repeating work. If blocked, request the missing input and stop."
	record := prompt.ContextMessage(turn, nil, []string{note}, r.clock.Now())
	return true, r.save(x.ctx, x.inv.Session.ID, *record)
}

func currentTaskRecords(records []canonical.Record, turn protocol.TurnID) []canonical.Record {
	start := len(records)
	for start > 0 && records[start-1].Turn == turn {
		start--
	}
	return records[start:]
}

// Receipt IDs change even for repeated reads. Keep at most one digest per
// continuation and never retain the result body outside the transcript.
func lastWorkReceipt(records []canonical.Record) ([sha256.Size]byte, bool) {
	for i := len(records) - 1; i >= 0; i-- {
		rec := &records[i]
		if rec.Provenance.Author != "tool" {
			continue
		}
		msg := rec.Message()
		if msg == nil {
			continue
		}
		for _, b := range msg.Content {
			if result, ok := b.Data.(*canonical.ToolResponse); ok && result != nil && result.Status == canonical.ToolSuccess &&
				!operations.IsUpdatePlanTool(result.Name) && result.Name != "set_session_title" && !isClockTool(result.Name) {
				h := sha256.New()
				h.Write([]byte(result.Name))
				h.Write([]byte{0})
				h.Write(result.Result.Value)
				return [sha256.Size]byte(h.Sum(nil)), true
			}
		}
	}
	return [sha256.Size]byte{}, false
}

// Only the engine's own directive (including its clear) may become a developer
// message. Never promote neighboring tool, project or user-controlled context.
func turnContextRecords(turn protocol.TurnID, directive string, parts []prompt.Part, owned []string, now time.Time) []canonical.Record {
	var records []canonical.Record
	for i, part := range parts {
		if part.Key != "long_task" || part.Text != directive {
			continue
		}
		record := prompt.ContextMessage(turn, []prompt.Part{part}, nil, now)
		text := record.Message().Content[0].Data.(*canonical.TextContent).Text
		record.Metadata.Runtime.Notes.Context.LongTaskDirective = canonical.LongTaskDirectiveDigest(text)
		records = append(records, *record)
		parts = append(parts[:i:i], parts[i+1:]...)
		break
	}
	if record := prompt.ContextMessage(turn, parts, owned, now); record != nil {
		records = append(records, *record)
	}
	return records
}
