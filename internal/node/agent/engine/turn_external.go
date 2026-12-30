package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

func turnContextFor(inv *store.AgentInvocation) contract.TurnContext {
	if inv == nil {
		return contract.TurnContext{}
	}
	var projectID protocol.ProjectID
	if inv.Worktree.Project != nil {
		projectID = *inv.Worktree.Project
	}
	roleID := inv.ExecutingBot()
	if roleID == (protocol.RoleID{}) {
		roleID = inv.Turn.Roles.SelectedRole
	}
	var origin *protocol.TurnOrigin
	if inv.Run.TurnOrigin != nil {
		cp := *inv.Run.TurnOrigin
		cp.Locales = maps.Clone(inv.Run.TurnOrigin.Locales)
		origin = &cp
	}
	tc := contract.TurnContext{
		SessionID:    inv.Session.ID,
		TurnID:       inv.Run.Turn,
		ProjectID:    projectID,
		WorktreePath: inv.Worktree.Path,
		RoleID:       roleID,
		Model:        inv.Turn.Config.Model,
		Mode:         inv.Turn.Config.Mode,
		Permission:   inv.Turn.Config.Permission,
		TurnOrigin:   origin,
	}
	if inv.Provider != nil {
		tc.ProviderID = inv.Provider.ID
		tc.ProviderName = inv.Provider.Name
		if inv.Provider.Preset != nil {
			tc.ProviderPreset = strings.TrimSpace(inv.Provider.Preset.ID)
		}
		if inv.Provider.Binding != nil && *inv.Provider.Binding != nil {
			tc.ProviderPackage = strings.TrimSpace((*inv.Provider.Binding).Package.Name)
		}
	}
	return tc
}

func (r *Runtime) matchExternalBackend(ctx context.Context, inv *store.AgentInvocation) contract.TurnBackend {
	if len(r.externalBackends) == 0 || inv == nil || inv.Run.Kind == protocol.ConversationRunKindCompaction {
		return nil
	}
	tc := turnContextFor(inv)
	for _, backend := range r.externalBackends {
		if backend != nil && backend.Match(ctx, tc) {
			return backend
		}
	}
	return nil
}

func (r *Runtime) runExternalTurn(x *execution, backend contract.TurnBackend) error {
	inv := x.inv
	groupInput := inv.Turn.Roles.GroupReplyTo
	if groupInput == nil && !inv.Run.Notice && inv.Run.Kind != protocol.ConversationRunKindCompaction {
		if err := r.save(x.ctx, inv.Session.ID, r.invocationInput(inv)); err != nil {
			return wrapTurnStage("setup", "", err)
		}
	}
	var notes []string
	if r.modelContextForTurn != nil {
		mc, err := r.modelContextForTurn(x.ctx, inv)
		if err != nil {
			return wrapTurnStage("model_capture", "", err)
		}
		notes = append(notes, mc...)
	}
	for _, inst := range inv.Instructions {
		if t := strings.TrimSpace(inst.Text); t != "" {
			notes = append(notes, t)
		}
	}
	speaker := capturedReplySpeaker(inv)
	var speakerRole *protocol.RoleID
	if role := inv.GroupChatReplyRole(); role != nil {
		id := role.ID
		speakerRole = &id
	}
	allowedAttachments := slices.Clone(inv.Message.Attachments)
	var readAttachment func(context.Context, protocol.AttachmentID) (protocol.Attachment, []byte, error)
	if r.attachment != nil && r.attachmentBytes != nil {
		readAttachment = func(ctx context.Context, id protocol.AttachmentID) (protocol.Attachment, []byte, error) {
			if !slices.Contains(allowedAttachments, id) {
				return protocol.Attachment{}, nil, errors.New("attachment not captured for this turn")
			}
			meta, found, err := r.attachment(ctx, inv.Run.Turn, id)
			if err != nil {
				return protocol.Attachment{}, nil, err
			}
			if !found {
				return protocol.Attachment{}, nil, errors.New("attachment not found")
			}
			body, err := r.attachmentBytes(ctx, meta)
			if err != nil {
				return protocol.Attachment{}, nil, err
			}
			return meta, body, nil
		}
	}
	req := contract.ExternalTurnRequest{
		Context:        turnContextFor(inv),
		Prompt:         inv.Message.Text,
		Attachments:    allowedAttachments,
		ReadAttachment: readAttachment,
		SystemPrompt:   r.systemPrompt,
		SystemNotes:    notes,
	}

	consumedSteer := make(map[string]bool)
	if state, err := r.load(x.ctx, inv.Session.ID); err == nil {
		for _, rec := range state.Records {
			if rec.Metadata.Runtime != nil && rec.Metadata.Runtime.Steer {
				consumedSteer[rec.ID] = true
			}
		}
	}

	r.mu.Lock()
	x.externalBackend = backend
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		x.externalBackend = nil
		r.mu.Unlock()
	}()

	for {
		sink := newExternalTurnSink(r, x, speaker, speakerRole)
		execCtx, endStep := r.beginModelStep(x)
		execErr := backend.Execute(execCtx, req, sink)
		endStep()

		if Steered(execCtx) && x.ctx.Err() == nil {
			if err := sink.flushAssistant(context.WithoutCancel(x.ctx), canonical.Interrupted, nil); err != nil {
				return wrapTurnStage("external_backend", backend.ID(), err)
			}
			joined, err := r.guidance(x)
			if err != nil {
				return wrapTurnStage("orchestration", "", err)
			}
			if !joined {
				return nil
			}
			state, err := r.load(x.ctx, inv.Session.ID)
			if err != nil {
				return wrapTurnStage("history", "", err)
			}
			var steerTexts []string
			for _, rec := range state.Records {
				if rec.Metadata.Runtime == nil || !rec.Metadata.Runtime.Steer || consumedSteer[rec.ID] {
					continue
				}
				consumedSteer[rec.ID] = true
				if msg := rec.Message(); msg != nil && msg.Role == canonical.User {
					for _, blk := range msg.Content {
						if tc, ok := blk.Data.(*canonical.TextContent); ok && strings.TrimSpace(tc.Text) != "" {
							steerTexts = append(steerTexts, tc.Text)
						}
					}
				}
			}
			if len(steerTexts) == 0 {
				return nil
			}
			req.Prompt = strings.Join(steerTexts, "\n\n")
			continue
		}

		finish := canonical.Completed
		if x.ctx.Err() != nil {
			finish = canonical.Interrupted
		} else if execErr != nil {
			finish = canonical.Failed
		}
		if err := sink.flushAssistant(context.WithoutCancel(x.ctx), finish, execErr); err != nil && execErr == nil {
			execErr = err
		}
		if execErr == nil && x.ctx.Err() == nil {
			_, _ = r.guidance(x)
		}
		if execErr != nil {
			return wrapTurnStage("external_backend", backend.ID(), execErr)
		}
		return nil
	}
}

type externalTurnSink struct {
	r           *Runtime
	x           *execution
	speaker     string
	speakerRole *protocol.RoleID

	mu         sync.Mutex
	recordID   string
	thinking   strings.Builder
	text       strings.Builder
	toolCalls  []canonical.ToolRequest
	toolNames  map[string]string
	usage      *canonical.Usage
	hasContent bool
}

func newExternalTurnSink(r *Runtime, x *execution, speaker string, speakerRole *protocol.RoleID) *externalTurnSink {
	return &externalTurnSink{
		r:           r,
		x:           x,
		speaker:     speaker,
		speakerRole: speakerRole,
		recordID:    canonical.NewRecord(x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant), r.clock.Now()).ID,
		toolNames:   make(map[string]string),
	}
}

func (s *externalTurnSink) TextDelta(delta string) error {
	if delta == "" {
		return nil
	}
	s.mu.Lock()
	s.text.WriteString(delta)
	s.hasContent = true
	id := s.recordID
	s.mu.Unlock()
	return s.r.feed.Delta(s.x.inv.Session.ID, protocol.ConversationDraft{
		ID: id, Turn: s.x.inv.Run.Turn, Author: "assistant",
		Speaker: s.speaker, SpeakerRole: s.speakerRole,
		Parts: []protocol.ConversationPart{{Kind: "text", Data: delta}},
	})
}

func (s *externalTurnSink) ReasoningDelta(delta string) error {
	if delta == "" {
		return nil
	}
	s.mu.Lock()
	s.thinking.WriteString(delta)
	s.hasContent = true
	id := s.recordID
	s.mu.Unlock()
	return s.r.feed.Delta(s.x.inv.Session.ID, protocol.ConversationDraft{
		ID: id, Turn: s.x.inv.Run.Turn, Author: "assistant",
		Speaker: s.speaker, SpeakerRole: s.speakerRole,
		Parts: []protocol.ConversationPart{{Kind: "thinking", Data: delta}},
	})
}

func (s *externalTurnSink) ToolStarted(call contract.ExternalToolCall) error {
	args := normalizeToolJSON(call.Arguments)
	name := call.Name
	if name == "" {
		name = call.Title
	}
	if name == "" {
		name = "external_tool"
	}
	s.mu.Lock()
	s.toolNames[call.CallID] = name
	s.toolCalls = append(s.toolCalls, canonical.ToolRequest{
		ID: call.CallID, Name: name, Arguments: args,
	})
	s.hasContent = true
	s.mu.Unlock()

	s.x.observedMu.Lock()
	if s.x.observed.Tools == nil {
		s.x.observed.Tools = map[string]int{}
	}
	s.x.observed.Tools[name]++
	s.x.observedMu.Unlock()

	return s.publishToolProgress(call.CallID, name, "tool_started")
}

func (s *externalTurnSink) ToolUpdated(call contract.ExternalToolCall) error {
	name := call.Name
	if name == "" {
		name = call.Title
	}
	s.mu.Lock()
	if name != "" {
		s.toolNames[call.CallID] = name
	} else {
		name = s.toolNames[call.CallID]
	}
	s.mu.Unlock()
	return s.publishToolProgress(call.CallID, name, "tool_updated")
}

func (s *externalTurnSink) publishToolProgress(callID, name, kind string) error {
	data, _ := json.Marshal(struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	}{kind, callID, name})
	_ = s.r.feed.Delta(s.x.inv.Session.ID, protocol.ConversationDraft{
		ID: "ext-tool:" + callID, Turn: s.x.inv.Run.Turn, Author: "sailry",
		Parts: []protocol.ConversationPart{{Kind: "resource", Data: json.RawMessage(data)}},
	})
	return nil
}

func (s *externalTurnSink) ToolFinished(res contract.ExternalToolResult) error {
	s.mu.Lock()
	name := s.toolNames[res.CallID]
	s.mu.Unlock()
	if name == "" {
		name = "external_tool"
	}
	if err := s.flushAssistant(context.WithoutCancel(s.x.ctx), canonical.Completed, nil); err != nil {
		return err
	}
	status := canonical.ToolSuccess
	if res.IsError || res.Status == "failed" || res.Status == "cancelled" {
		status = canonical.ToolErrorStatus
	}
	raw, _ := json.Marshal(map[string]any{"output": res.Output, "status": res.Status})
	sum := blake3.Sum256(raw)
	block := canonical.Block{
		Index: 0,
		Kind:  "tool_response",
		Data: &canonical.ToolResponse{
			ID: res.CallID, Name: name, Status: status,
			Result: canonical.Payload{Value: raw}, Revision: fmt.Sprintf("%x", sum),
		},
	}
	rec := canonical.NewRecord(s.x.inv.Run.Turn, "message", canonical.NewMessage(canonical.User, block), s.r.clock.Now())
	rec.Provenance.Author = "tool"
	if err := s.r.save(context.WithoutCancel(s.x.ctx), s.x.inv.Session.ID, rec); err != nil {
		return err
	}
	s.r.feed.Publish(s.x.inv.Session.ID, protocol.ConversationChange{
		Kind: "hidden", Data: protocol.ConversationChangeHiddenPayload{Turn: s.x.inv.Run.Turn, ID: "ext-tool:" + res.CallID},
	})
	return nil
}

func (s *externalTurnSink) RequestPermission(ctx context.Context, req contract.ExternalPermissionRequest) (contract.ExternalPermissionDecision, error) {
	pick := func(kinds ...string) (contract.ExternalPermissionDecision, bool) {
		for _, k := range kinds {
			for _, opt := range req.Options {
				if opt.Kind == k {
					return contract.ExternalPermissionDecision{OptionID: opt.ID}, true
				}
			}
		}
		return contract.ExternalPermissionDecision{Cancelled: true}, false
	}
	if s.x.inv.Turn.Config.Permission == protocol.PermissionFull {
		d, _ := pick("allow_once", "allow_always")
		return d, nil
	}
	if s.x.inv.Turn.Config.Mode == protocol.WorkModePlan {
		d, _ := pick("reject_once", "reject_always")
		return d, nil
	}
	args := normalizeToolJSON(req.Arguments)
	name := req.ToolName
	if name == "" {
		name = req.Title
	}
	if name == "" {
		name = "external_tool"
	}
	call := canonical.ToolRequest{ID: req.CallID, Name: name, Arguments: args}
	s.mu.Lock()
	found := false
	for _, existing := range s.toolCalls {
		if existing.ID == req.CallID {
			found = true
			break
		}
	}
	if !found {
		s.toolCalls = append(s.toolCalls, call)
		s.toolNames[req.CallID] = name
		s.hasContent = true
	}
	s.mu.Unlock()
	if err := s.flushAssistant(context.WithoutCancel(s.x.ctx), canonical.Completed, nil); err != nil {
		return contract.ExternalPermissionDecision{Cancelled: true}, err
	}
	step, endStep := s.r.beginToolStep(s.x)
	defer endStep()
	stop := context.AfterFunc(ctx, func() { endStep() })
	defer stop()
	approved, err := s.r.approval(s.x, step, call, &Tool{Approval: true})
	if err != nil {
		if faultErr, ok := err.(*protocol.Fault); ok && faultErr.Code == protocol.ErrorCodePermissionDenied {
			d, _ := pick("reject_once", "reject_always")
			return d, nil
		}
		return contract.ExternalPermissionDecision{Cancelled: true}, err
	}
	if approved {
		d, _ := pick("allow_once", "allow_always")
		return d, nil
	}
	d, _ := pick("reject_once", "reject_always")
	return d, nil
}

func (s *externalTurnSink) Usage(u contract.ExternalUsage) {
	in := uint64(max(0, u.InputTokens))
	out := uint64(max(0, u.OutputTokens))
	total := in + out
	reas := uint64(max(0, u.ReasoningTokens))
	cacheRead := uint64(max(0, u.CacheReadTokens))
	s.mu.Lock()
	s.usage = &canonical.Usage{
		Input:     &in,
		Output:    &out,
		Total:     &total,
		Reasoning: &reas,
		CacheRead: &cacheRead,
	}
	s.mu.Unlock()
}

func (s *externalTurnSink) flushAssistant(ctx context.Context, finish canonical.Finish, execErr error) error {
	s.mu.Lock()
	if !s.hasContent && s.usage == nil && execErr == nil {
		s.mu.Unlock()
		return nil
	}
	id := s.recordID
	thinkText := s.thinking.String()
	bodyText := s.text.String()
	calls := append([]canonical.ToolRequest(nil), s.toolCalls...)
	usage := s.usage

	s.thinking.Reset()
	s.text.Reset()
	s.toolCalls = nil
	s.usage = nil
	s.hasContent = false
	s.recordID = canonical.NewRecord(s.x.inv.Run.Turn, "message", canonical.NewMessage(canonical.Assistant), s.r.clock.Now()).ID
	s.mu.Unlock()

	var blocks []canonical.Block
	if thinkText != "" {
		blocks = append(blocks, canonical.Block{Index: uint64(len(blocks)), Kind: "thinking", Data: &canonical.Thinking{Text: thinkText}})
	}
	if bodyText != "" {
		blocks = append(blocks, canonical.Block{Index: uint64(len(blocks)), Kind: "text", Data: &canonical.TextContent{Text: bodyText}})
	}
	for i := range calls {
		call := calls[i]
		blocks = append(blocks, canonical.Block{Index: uint64(len(blocks)), Kind: "tool_request", Data: &call})
	}
	msg := canonical.NewMessage(canonical.Assistant, blocks...)
	msg.Usage = usage
	if finish != "" {
		f := finish
		msg.Finish = &f
	}
	if execErr != nil && finish == canonical.Failed {
		msg.Error = &canonical.ResponseError{Message: execErr.Error()}
	}
	rec := canonical.NewRecord(s.x.inv.Run.Turn, "message", msg, s.r.clock.Now())
	rec.ID = id
	rec.Provenance.Author = "assistant"
	rec.Metadata.Runtime = &canonical.Runtime{UserVisible: true, AgentVisible: true}
	if s.speaker != "" {
		rec.Metadata.Presentation = &canonical.Presentation{Speaker: s.speaker, SpeakerRole: s.speakerRole}
	}
	return s.r.save(ctx, s.x.inv.Session.ID, rec)
}

func normalizeToolJSON(raw json.RawMessage) json.RawMessage {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(trimmed)
}
