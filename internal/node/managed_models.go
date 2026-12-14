package node

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type nodeManagedModelHost struct {
	node *Node
}

func (node *Node) managedModelHost() moduleapi.ManagedModelHost {
	return &nodeManagedModelHost{node: node}
}

func (h *nodeManagedModelHost) RegisterManagedModelRuntime(sourceID string, rt moduleapi.ManagedModelRuntime) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || h.node == nil {
		return
	}
	h.node.managedModelsMu.Lock()
	defer h.node.managedModelsMu.Unlock()
	if h.node.managedModels == nil {
		h.node.managedModels = make(map[string]moduleapi.ManagedModelRuntime)
	}
	if rt == nil {
		delete(h.node.managedModels, sourceID)
		return
	}
	h.node.managedModels[sourceID] = rt
}

func (h *nodeManagedModelHost) SyncManagedProvider(ctx context.Context, spec moduleapi.ManagedProviderSpec) error {
	if h == nil || h.node == nil || h.node.profile == nil || h.node.profile.Store.Node == nil {
		return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node storage is unavailable"}
	}
	sourceID := strings.TrimSpace(spec.SourceID)
	if sourceID == "" {
		return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "managed provider source_id is required"}
	}
	api := spec.API
	if api == "" {
		api = protocol.ConversationModelApiChatCompletions
	}
	models := make([]protocol.ConversationModel, 0, len(spec.Models))
	for _, m := range spec.Models {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		var displayName *string
		if name := strings.TrimSpace(m.Name); name != "" {
			displayName = &name
		}
		ctxWin := m.ContextWindow
		if ctxWin == 0 {
			ctxWin = 128_000
		}
		maxOut := m.MaxOutput
		if maxOut == 0 {
			maxOut = 16_384
		}
		tools := m.Tools == nil || *m.Tools
		reasoning := m.Reasoning || len(m.Efforts) > 0
		vision := slices.Contains(m.Inputs, "image")
		efforts := slices.Clone(m.Efforts)
		caps := &protocol.ConversationDiscoveryCapabilities{
			Tools:     &tools,
			Vision:    &vision,
			Reasoning: &reasoning,
		}
		if len(efforts) > 0 {
			caps.Efforts = &efforts
		}
		var defaultEffort protocol.Effort
		if m.DefaultEffort != nil && strings.TrimSpace(m.DefaultEffort.Kind) != "" {
			defaultEffort = *m.DefaultEffort
			defaultEffort.Kind = strings.TrimSpace(defaultEffort.Kind)
		} else if len(efforts) > 0 {
			defaultEffort = efforts[0]
			for _, e := range efforts {
				if e.Kind == "medium" {
					defaultEffort = e
					break
				}
			}
		}
		if defaultEffort.Kind != "" {
			de := defaultEffort
			caps.DefaultEffort = &de
		}
		cm := protocol.DefaultConversationModel()
		cm.ID = id
		cm.DisplayName = displayName
		cm.Badge = strings.TrimSpace(m.Badge)
		cm.Locked = m.Locked
		cm.Priority = m.Priority
		cm.Context = ctxWin
		cm.Output = maxOut
		cm.Tools = tools
		cm.Reasoning = reasoning
		cm.Vision = vision
		cm.Efforts = efforts
		if defaultEffort.Kind != "" {
			cm.DefaultEffort = defaultEffort
		}
		cm.Capabilities = caps
		cm.CustomCapabilities = true
		cm.Inputs = slices.Clone(m.Inputs)
		cm.Outputs = slices.Clone(m.Outputs)
		var generates []protocol.MediaGeneration
		for _, out := range m.Outputs {
			switch strings.ToLower(strings.TrimSpace(out)) {
			case "image":
				if !slices.Contains(generates, protocol.MediaGenerationImage) {
					generates = append(generates, protocol.MediaGenerationImage)
				}
			case "video":
				if !slices.Contains(generates, protocol.MediaGenerationVideo) {
					generates = append(generates, protocol.MediaGenerationVideo)
				}
			case "audio", "speech", "tts":
				if !cm.MusicOnly() && !slices.Contains(generates, protocol.MediaGenerationSpeech) {
					generates = append(generates, protocol.MediaGenerationSpeech)
				}
			}
		}
		cm.Generates = generates
		models = append(models, cm)
	}
	defaultModel := strings.TrimSpace(spec.DefaultModel)
	if defaultModel == "" && len(models) > 0 {
		defaultModel = models[0].ID
	}
	provider := protocol.DefaultConversationProvider()
	provider.ManagedSource = sourceID
	provider.Priority = spec.Priority
	provider.Name = strings.TrimSpace(spec.Name)
	if provider.Name == "" {
		provider.Name = sourceID
	}
	provider.Api = api
	provider.Authentication = protocol.AuthenticationApiKey
	provider.Endpoint = strings.TrimSpace(spec.Endpoint)
	provider.Headers = maps.Clone(spec.Headers)
	provider.Enabled = true
	provider.Models = models
	provider.DefaultModel = defaultModel

	return h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		_, events, syncErr := store.SyncManagedProvider(ctx, db, provider)
		return events, syncErr
	})
}

func (h *nodeManagedModelHost) RemoveManagedProvider(ctx context.Context, sourceID string) error {
	if h == nil || h.node == nil || h.node.profile == nil || h.node.profile.Store.Node == nil {
		return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "node storage is unavailable"}
	}
	return h.node.publishWrite(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		return store.RemoveManagedProvider(ctx, db, sourceID)
	})
}

func (node *Node) resolveManagedModel(ctx context.Context, binding model.Binding) (fantasy.LanguageModel, bool, error) {
	sourceID := strings.TrimSpace(binding.Provider.ManagedSource)
	if sourceID == "" {
		return nil, false, nil
	}
	if binding.Provider.ID != store.ManagedProviderID(sourceID) {
		return nil, true, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "managed provider identity mismatch"}
	}
	for _, m := range binding.Provider.Models {
		if m.ID == binding.Config.Model && m.Locked {
			return nil, true, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "selected managed model is locked"}
		}
	}
	node.managedModelsMu.RLock()
	rt := node.managedModels[sourceID]
	node.managedModelsMu.RUnlock()
	if rt == nil {
		return nil, true, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "managed model runtime is not registered"}
	}
	exec, err := rt.ResolveExecution(ctx, moduleapi.ManagedModelRequest{
		SourceID:  sourceID,
		Provider:  binding.Provider,
		Model:     binding.Config.Model,
		SessionID: binding.Session,
		TurnID:    binding.Turn,
	})
	if err != nil {
		return nil, true, err
	}
	if exec.CustomModel != nil {
		return exec.CustomModel, true, nil
	}
	adjusted := binding
	if ep := strings.TrimSpace(exec.Endpoint); ep != "" {
		adjusted.Provider.Endpoint = ep
	}
	if tok := strings.TrimSpace(exec.AccessToken); tok != "" {
		sec := protocol.NewSecret(tok)
		adjusted.Secret = &sec
		adjusted.Provider.Authentication = protocol.AuthenticationApiKey
	}
	if len(exec.Headers) > 0 {
		merged := maps.Clone(adjusted.Provider.Headers)
		if merged == nil {
			merged = make(map[string]string, len(exec.Headers))
		}
		for k, v := range exec.Headers {
			merged[k] = v
		}
		adjusted.Provider.Headers = merged
	}
	lm, err := model.New(ctx, adjusted)
	return lm, true, err
}

func (node *Node) hasManagedRuntime(sourceID string) bool {
	sourceID = strings.TrimSpace(sourceID)
	if node == nil || sourceID == "" {
		return false
	}
	node.managedModelsMu.RLock()
	_, ok := node.managedModels[sourceID]
	node.managedModelsMu.RUnlock()
	return ok
}

func (node *Node) resolveManagedMediaBinding(ctx context.Context, provider protocol.ConversationProvider, name string, session protocol.SessionID, turn protocol.TurnID) (model.Binding, error) {
	sourceID := strings.TrimSpace(provider.ManagedSource)
	if sourceID == "" {
		return model.Binding{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "provider is not managed"}
	}
	if provider.ID != store.ManagedProviderID(sourceID) {
		return model.Binding{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "managed provider identity mismatch"}
	}
	for _, m := range provider.Models {
		if m.ID == name && m.Locked {
			return model.Binding{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "selected managed model is locked"}
		}
	}
	node.managedModelsMu.RLock()
	rt := node.managedModels[sourceID]
	node.managedModelsMu.RUnlock()
	if rt == nil {
		return model.Binding{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "managed model runtime is not registered"}
	}
	exec, err := rt.ResolveExecution(ctx, moduleapi.ManagedModelRequest{
		SourceID:  sourceID,
		Provider:  provider,
		Model:     name,
		SessionID: session,
		TurnID:    turn,
	})
	if err != nil {
		return model.Binding{}, err
	}
	adjusted := provider
	if ep := strings.TrimSpace(exec.Endpoint); ep != "" {
		adjusted.Endpoint = ep
	}
	var secret *protocol.Secret
	if tok := strings.TrimSpace(exec.AccessToken); tok != "" {
		sec := protocol.NewSecret(tok)
		secret = &sec
		adjusted.Authentication = protocol.AuthenticationApiKey
	}
	if len(exec.Headers) > 0 {
		merged := maps.Clone(adjusted.Headers)
		if merged == nil {
			merged = make(map[string]string, len(exec.Headers))
		}
		for k, v := range exec.Headers {
			merged[k] = v
		}
		adjusted.Headers = merged
	}
	return model.Capture(adjusted, store.MediaConfig(adjusted.ID, name), secret, session)
}
