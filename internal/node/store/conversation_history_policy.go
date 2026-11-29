package store

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type conversationHistoryKey struct{}

// WithConversationHistory attaches the native product's history-only associations
// to Node admission. Existing request receipts and admitted runs remain valid.
func WithConversationHistory(ctx context.Context, history func(protocol.ConversationAssociation) bool) context.Context {
	return context.WithValue(ctx, conversationHistoryKey{}, history)
}

func checkConversationWritable(ctx context.Context, association *protocol.ConversationAssociation) error {
	if association != nil {
		history, _ := ctx.Value(conversationHistoryKey{}).(func(protocol.ConversationAssociation) bool)
		if history != nil && history(*association) {
			return fault(protocol.ErrorCodePermissionDenied, "this conversation is read-only history")
		}
	}
	return nil
}
