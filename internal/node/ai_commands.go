package node

import (
	"context"
	"database/sql"
	"slices"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Inference carries transient media. Do not store it in the durable command ledger.
func (node *Node) dispatchAI(ctx context.Context, request protocol.Request) (link.Admission, error) {
	input, ok := request.Command.Data.(*protocol.AIRequest)
	if !ok || input == nil || input.Capability == protocol.AIDecision {
		return link.Admission{}, mediaFault(protocol.ErrorCodeInvalidRequest, "use a supported AI capability or the decide command")
	}
	if err := node.begin(); err != nil {
		return link.Admission{}, err
	}
	completion := make(chan link.Response, 1)
	go func() {
		defer node.work.Done()
		defer close(completion)
		operation, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(node.ctx, cancel)()
		result, err := node.runAI(operation, *input, false)
		completion <- response(protocol.Output{Kind: "ai_result", Data: result}, err)
	}()
	return link.Admission{Receipt: protocol.Receipt{ID: request.ID}, Completion: completion}, nil
}

func (node *Node) inferenceSettings(ctx context.Context) (protocol.AISettings, error) {
	if node.profile == nil {
		return protocol.DefaultAISettings(), nil
	}
	var settings protocol.AISettings
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		settings, err = store.ReadAISettings(ctx, db)
		return err
	})
	return settings, nodeFault(err)
}

func (node *Node) invalidateInference() {
	if node.knowledge != nil {
		node.knowledge.Invalidate()
	}
}

func (node *Node) aiCapabilities() []protocol.AICapability {
	kinds := []protocol.AICapability{}
	for _, m := range node.modules.Modules {
		if !node.moduleActive(m) {
			continue
		}
		if p, ok := m.(moduleapi.AICapabilityProvider); ok {
			for _, k := range p.AICapabilities() {
				if k != "" && !slices.Contains(kinds, k) {
					kinds = append(kinds, k)
				}
			}
		}
		if p, ok := m.(moduleapi.OCRProvider); ok && p.ProvidesOCR() && !slices.Contains(kinds, protocol.AIOCR) {
			kinds = append(kinds, protocol.AIOCR)
		}
	}
	return kinds
}

func (node *Node) hasAICapability(kind protocol.AICapability) bool {
	for _, m := range node.modules.Modules {
		if p, ok := m.(moduleapi.AICapabilityProvider); ok && node.moduleActive(m) && slices.Contains(p.AICapabilities(), kind) {
			return true
		}
		if p, ok := m.(moduleapi.OCRProvider); ok && kind == protocol.AIOCR && node.moduleActive(m) && p.ProvidesOCR() {
			return true
		}
	}
	return false
}

func (node *Node) validateAIChanges(ctx context.Context, settings *protocol.AISettings) error {
	if settings == nil || len(settings.Specs) != 0 || len(settings.Drivers) != 0 || len(settings.Capabilities) != 0 {
		return mediaFault(protocol.ErrorCodeInvalidRequest, "invalid AI settings")
	}
	current, err := node.inferenceSettings(ctx)
	if err != nil {
		return err
	}
	for k, b := range settings.Bindings {
		if prior, ok := current.Bindings[k]; ok && prior == b {
			continue
		}
		if !node.hasAICapability(k) {
			return moduleUnavailable(string(k))
		}
		if err := node.validateAIAdapter(k, b); err != nil {
			return err
		}
	}
	return nil
}

func (node *Node) aiSpec(kind protocol.AICapability) (protocol.AICapabilitySpec, bool) {
	for _, m := range node.modules.Modules {
		p, ok := m.(moduleapi.AISpecProvider)
		if !ok || !node.moduleActive(m) {
			continue
		}
		for _, s := range p.AISpecs() {
			if s.ID == kind {
				return s, true
			}
		}
	}
	return protocol.AICapabilitySpec{}, false
}

func (h nodeModuleHost) RunAI(ctx context.Context, r protocol.AIRequest) (protocol.AIResult, error) {
	if h.node == nil || h.moduleID == "" || !h.node.modules.HasModule(h.moduleID) || r.Capability == protocol.AIDecision {
		return protocol.AIResult{}, permissionDenied()
	}
	// Only active, trusted feature modules may ask the host to dispatch.
	for _, m := range h.node.modules.Modules {
		if m.ID() == h.moduleID && h.node.moduleActive(m) {
			return h.node.runAI(ctx, r, h.turnSession == (protocol.SessionID{}) && (r.Capability == protocol.AIOCR || r.Capability == protocol.AIEmbedding))
		}
	}
	return protocol.AIResult{}, permissionDenied()
}
