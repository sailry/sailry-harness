package admission

import (
	"context"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type userContextKey struct{}

// WithPrincipal carries a Node-verified principal through admitted asynchronous work.
// A peer never supplies this value in its request body.
func WithPrincipal(ctx context.Context, user protocol.User) context.Context {
	return context.WithValue(WithUser(ctx, user.ID), userContextKey{}, user)
}

// UserFromContext returns only the principal already verified by Node.
func UserFromContext(ctx context.Context) (protocol.User, bool) {
	user, ok := ctx.Value(userContextKey{}).(protocol.User)
	return user, ok
}

type capturedUserKey struct{}

// WithCapturedUser retains the immutable storage principal of admitted work.
// CurrentUser remains the canonical actor for authorization after a user merge.
func WithCapturedUser(ctx context.Context, user protocol.UserID) context.Context {
	return context.WithValue(ctx, capturedUserKey{}, user)
}

func CapturedUserFromContext(ctx context.Context) (protocol.UserID, bool) {
	user, ok := ctx.Value(capturedUserKey{}).(protocol.UserID)
	return user, ok
}
