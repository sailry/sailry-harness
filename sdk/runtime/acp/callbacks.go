package acp

import (
	"context"
	"encoding/json"

	wire "github.com/coder/acp-go-sdk"
	"github.com/sailry/sailry-harness/sdk/runtime"
)

type callbacks struct{ client *Client }

var _ wire.Client = callbacks{}

func (h callbacks) SessionUpdate(ctx context.Context, n wire.SessionNotification) error {
	c := h.client
	c.mu.Lock()
	s := c.remote[n.SessionId]
	if s == nil {
		c.mu.Unlock()
		return nil
	}
	if config := n.Update.ConfigOptionUpdate; config != nil {
		s.config = config.ConfigOptions
	}
	if tc := n.Update.ToolCall; tc != nil && tc.ToolCallId != "" {
		if s.toolCalls == nil {
			s.toolCalls = make(map[wire.ToolCallId]wire.SessionUpdateToolCall)
		}
		s.toolCalls[tc.ToolCallId] = *tc
	}
	if tu := n.Update.ToolCallUpdate; tu != nil && tu.ToolCallId != "" {
		if existing, ok := s.toolCalls[tu.ToolCallId]; ok {
			if tu.Title != nil {
				existing.Title = *tu.Title
			}
			if tu.RawInput != nil {
				existing.RawInput = tu.RawInput
			}
			if tu.Meta != nil {
				existing.Meta = tu.Meta
			}
			s.toolCalls[tu.ToolCallId] = existing
		}
	}
	t := s.active
	c.mu.Unlock()
	if t != nil {
		select {
		case t.events <- message{update: &n.Update}:
		case <-t.ctx.Done():
		case <-ctx.Done():
		}
	}
	return nil
}

func eventFor(update wire.SessionUpdate) (runtime.Event, error) {
	if m := update.AgentMessageChunk; m != nil && m.Content.Text != nil {
		return runtime.Event{Kind: runtime.Text, Text: m.Content.Text.Text}, nil
	}
	data, err := json.Marshal(update)
	if err != nil {
		return runtime.Event{}, err
	}
	event := runtime.Event{Kind: runtime.Update, Data: data}
	switch {
	case update.ToolCall != nil:
		t := update.ToolCall
		event.Kind, event.ID, event.Name, event.Status = runtime.Tool, string(t.ToolCallId), t.Title, string(t.Status)
	case update.ToolCallUpdate != nil:
		t := update.ToolCallUpdate
		event.Kind, event.ID = runtime.Tool, string(t.ToolCallId)
		if t.Title != nil {
			event.Name = *t.Title
		}
		if t.Status != nil {
			event.Status = string(*t.Status)
		}
	default:
		var kind struct {
			Name string `json:"sessionUpdate"`
		}
		if err := json.Unmarshal(data, &kind); err != nil {
			return runtime.Event{}, err
		}
		event.Name = kind.Name
	}
	return event, nil
}

func (h callbacks) RequestPermission(ctx context.Context, req wire.RequestPermissionRequest) (wire.RequestPermissionResponse, error) {
	denied := wire.RequestPermissionResponse{Outcome: wire.NewRequestPermissionOutcomeCancelled()}
	c := h.client
	c.mu.Lock()
	s := c.remote[req.SessionId]
	if s == nil || s.active == nil || !s.active.prompting {
		c.mu.Unlock()
		return denied, nil
	}
	t := s.active
	cached, hasCached := s.toolCalls[req.ToolCall.ToolCallId]
	c.mu.Unlock()
	if t.ctx.Err() != nil || ctx.Err() != nil || req.ToolCall.ToolCallId == "" {
		return denied, nil
	}
	if hasCached {
		if req.ToolCall.Title == nil && cached.Title != "" {
			title := cached.Title
			req.ToolCall.Title = &title
		}
		if req.ToolCall.RawInput == nil && cached.RawInput != nil {
			req.ToolCall.RawInput = cached.RawInput
		}
		if req.ToolCall.Meta == nil && cached.Meta != nil {
			req.ToolCall.Meta = cached.Meta
		}
	}
	var selected wire.PermissionOptionId
	allowed := make(map[wire.PermissionOptionId]bool, len(req.Options))
	for _, opt := range req.Options {
		if opt.OptionId == "" || allowed[opt.OptionId] {
			return denied, nil
		}
		switch opt.Kind {
		case wire.PermissionOptionKindRejectOnce:
			selected = opt.OptionId
		case wire.PermissionOptionKindRejectAlways, wire.PermissionOptionKindAllowOnce, wire.PermissionOptionKindAllowAlways:
		default:
			return denied, nil
		}
		allowed[opt.OptionId] = true
	}
	if permission := c.opts.Permission; permission != nil && len(allowed) > 0 {
		live, cancel := context.WithCancel(t.ctx)
		stop := context.AfterFunc(ctx, cancel)
		defer cancel()
		defer stop()
		selected = permission(live, t.local, req)
	}
	c.mu.Lock()
	current := s.active == t && t.prompting
	c.mu.Unlock()
	if !current || t.ctx.Err() != nil || ctx.Err() != nil || !allowed[selected] {
		return denied, nil
	}
	return wire.RequestPermissionResponse{Outcome: wire.NewRequestPermissionOutcomeSelected(selected)}, nil
}

// An agent cannot enable unadvertised file and terminal access by sending
// the request anyway. These methods do not touch any host resources.
func (callbacks) ReadTextFile(context.Context, wire.ReadTextFileRequest) (wire.ReadTextFileResponse, error) {
	return wire.ReadTextFileResponse{}, wire.NewMethodNotFound(wire.ClientMethodFsReadTextFile)
}
func (callbacks) WriteTextFile(context.Context, wire.WriteTextFileRequest) (wire.WriteTextFileResponse, error) {
	return wire.WriteTextFileResponse{}, wire.NewMethodNotFound(wire.ClientMethodFsWriteTextFile)
}
func (callbacks) CreateTerminal(context.Context, wire.CreateTerminalRequest) (wire.CreateTerminalResponse, error) {
	return wire.CreateTerminalResponse{}, wire.NewMethodNotFound(wire.ClientMethodTerminalCreate)
}
func (callbacks) KillTerminal(context.Context, wire.KillTerminalRequest) (wire.KillTerminalResponse, error) {
	return wire.KillTerminalResponse{}, wire.NewMethodNotFound(wire.ClientMethodTerminalKill)
}
func (callbacks) ReleaseTerminal(context.Context, wire.ReleaseTerminalRequest) (wire.ReleaseTerminalResponse, error) {
	return wire.ReleaseTerminalResponse{}, wire.NewMethodNotFound(wire.ClientMethodTerminalRelease)
}
func (callbacks) TerminalOutput(context.Context, wire.TerminalOutputRequest) (wire.TerminalOutputResponse, error) {
	return wire.TerminalOutputResponse{}, wire.NewMethodNotFound(wire.ClientMethodTerminalOutput)
}
func (callbacks) WaitForTerminalExit(context.Context, wire.WaitForTerminalExitRequest) (wire.WaitForTerminalExitResponse, error) {
	return wire.WaitForTerminalExitResponse{}, wire.NewMethodNotFound(wire.ClientMethodTerminalWaitForExit)
}
