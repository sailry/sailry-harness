package moduleapi

import (
	"context"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ManagedModelSpec describes one model dynamically supplied by a downstream
// product (for example, fetched after enterprise/cloud user login).
type ManagedModelSpec struct {
	ID            string
	Name          string
	Badge         string
	Locked        bool
	Priority      int
	ContextWindow uint32
	MaxOutput     uint32
	Tools         *bool // nil defaults to true
	Reasoning     bool
	Efforts       []protocol.Effort
	DefaultEffort *protocol.Effort
	Inputs        []string
	Outputs       []string
}

// ManagedProviderSpec describes a product-managed model provider whose models
// are synced dynamically into the Node without requiring user-entered API keys.
type ManagedProviderSpec struct {
	SourceID     string
	Name         string
	API          protocol.ConversationModelApi
	Endpoint     string
	Headers      map[string]string
	Priority     int
	DefaultModel string
	Models       []ManagedModelSpec
}

// ManagedModelRequest carries runtime context when resolving credentials or a
// custom LanguageModel for a managed provider turn.
type ManagedModelRequest struct {
	SourceID  string
	Provider  protocol.ConversationProvider
	Model     string
	SessionID protocol.SessionID
	TurnID    protocol.TurnID
}

// ManagedModelExecution overrides runtime transport credentials (without
// persisting ephemeral tokens to SQLite) or supplies a custom LanguageModel.
type ManagedModelExecution struct {
	Endpoint    string
	AccessToken string
	Headers     map[string]string
	CustomModel fantasy.LanguageModel
}

// ManagedModelRuntime resolves live credentials or a custom model implementation
// for a product-managed model source.
type ManagedModelRuntime interface {
	ResolveExecution(ctx context.Context, req ManagedModelRequest) (ManagedModelExecution, error)
}

// ManagedModelRuntimeFunc adapts a function to ManagedModelRuntime.
type ManagedModelRuntimeFunc func(ctx context.Context, req ManagedModelRequest) (ManagedModelExecution, error)

func (f ManagedModelRuntimeFunc) ResolveExecution(ctx context.Context, req ManagedModelRequest) (ManagedModelExecution, error) {
	return f(ctx, req)
}

// ManagedModelHost lets downstream products dynamically sync/remove account
// models (e.g. on login/logout) and register runtime credential resolvers.
type ManagedModelHost interface {
	SyncManagedProvider(ctx context.Context, spec ManagedProviderSpec) error
	RemoveManagedProvider(ctx context.Context, sourceID string) error
	RegisterManagedModelRuntime(sourceID string, rt ManagedModelRuntime)
}
