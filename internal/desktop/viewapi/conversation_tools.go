package viewapi

import (
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ConversationToolObserver projects only the named calls of the mounted
// conversation, never calls from another session. Names also apply to the
// aliases of LegacyPackage when a saved conversation predates the module.
type ConversationToolObserver struct {
	Names         []string
	LegacyPackage string
	Publish       func(ConversationToolHistory)
	// Present maps a retained, completed tool call into native result blocks
	// below its own turn in the mounted transcript. Nil omits the card.
	Present func(ConversationToolCall) *ActionCard
	// PresentRunning optionally supplies an inline card while a tool is
	// executing. The result replaces it at the same call key. Never used
	// for approvals, disconnected sessions or read-only history.
	PresentRunning func(ConversationToolCall) *ActionCard
	// PresentApproval may replace a pending tool result with actions for its
	// original one-time approval. A decision never applies to another session.
	PresentApproval func(call ConversationToolCall, confirm, cancel func()) *ActionCard
	// PresentReadOnly opts into completed result cards in authorized history.
	// Supply navigation-only actions for these historical cards.
	PresentReadOnly func(ConversationToolCall) *ActionCard
}

type ConversationToolHistory struct {
	Connected bool                   `json:"connected"`
	Session   *protocol.SessionID    `json:"session,omitempty"`
	Revision  string                 `json:"revision,omitempty"`
	Latest    *string                `json:"latest,omitempty"`
	Calls     []ConversationToolCall `json:"calls"`
}

type ConversationToolCall struct {
	Approval    string          `json:"-"` // the pending one-time decision on this exact call, if any
	Turn        string          `json:"turn,omitempty"`
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	Arguments   json.RawMessage `json:"arguments"`
	State       string          `json:"state"`
	TimestampMs int64           `json:"timestamp_ms"`
	Result      json.RawMessage `json:"result"`
	Sequence    *string         `json:"sequence"`
}

// IsLegacyPackage recognizes a captured official package by its immutable content.
func IsLegacyPackage(name, digest string) bool { return plugins.IsLegacyDesktopPackage(name, digest) }
