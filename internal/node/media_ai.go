package node

import (
	"context"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func aiMediaUsage(u *protocol.AIUsage) canonical.Usage {
	if u == nil {
		return canonical.Usage{}
	}
	return canonical.Usage{Input: &u.InputTokens, Output: &u.OutputTokens}
}

func (node *Node) inspectWithDriver(ctx context.Context, inv *store.AgentInvocation, b model.Binding, input protocol.MediaActionInspectPayload, revision *uint64) (engine.ToolResult, error) {
	mime, data, err := node.mediaImage(ctx, inv, input.Source)
	if err != nil {
		return engine.ToolResult{}, err
	}
	out, err := node.runAI(ctx, protocol.AIRequest{Capability: protocol.AIVision, Text: input.Prompt, Data: data, MIME: mime, ExpectedRevision: revision}, false)
	if err != nil {
		return engine.ToolResult{}, err
	}
	if len(out.Text) > mediaAnswerBytes {
		return engine.ToolResult{}, mediaFault(protocol.ErrorCodeUnavailable, "vision response too large")
	}
	if err = node.recordMediaUsage(ctx, inv, b, protocol.MediaKindVision, aiMediaUsage(out.Usage)); err != nil {
		return engine.ToolResult{}, err
	}
	return engine.ToolResult{Value: map[string]any{"text": out.Text, "provider": b.Provider.Name, "model": out.Model}}, nil
}

// Once a provider has accepted a video job, only poll its ID. Preserve
// the ID on interruption so the existing resume flow never resubmits it.
func (node *Node) generateWithDriver(ctx context.Context, req protocol.AIRequest) (model.MediaOutput, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out := model.MediaOutput{Job: req.Job}
	delay := node.mediaPoll
	if delay <= 0 {
		delay = 2 * time.Second
	}
	for {
		v, err := node.runAI(ctx, req, false)
		if err != nil {
			return out, err
		}
		if v.Job != "" {
			if out.Job != "" && out.Job != v.Job {
				return out, mediaFault(protocol.ErrorCodeConflict, "video job changed")
			}
			out.Job = v.Job
		}
		if v.Usage != nil {
			out.Usage = aiMediaUsage(v.Usage)
		}
		if len(v.Data) > 0 {
			out.MediaType, out.Data = v.MIME, v.Data
			return out, nil
		}
		if req.Capability != protocol.AIVideo || out.Job == "" {
			return out, mediaFault(protocol.ErrorCodeUnavailable, "missing media result")
		}
		req.Job, req.Text = out.Job, ""
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(delay):
		}
	}
}
