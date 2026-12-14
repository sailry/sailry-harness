package store

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// WithUser carries the Node-verified principal through admitted work.
func WithUser(ctx context.Context, user protocol.User) context.Context {
	return admission.WithPrincipal(ctx, user)
}

// CurrentUser defaults only trusted internal maintenance to the local user.
// Public Node entry points resolve CallerUser before they call a service.
func CurrentUser(ctx context.Context, db *sql.Conn) (protocol.User, error) {
	if user, ok := UserFromContext(ctx); ok {
		return ResolveUser(ctx, db, user.ID)
	}
	return LocalUser(ctx, db)
}

// UserFromContext returns only the principal already verified by Node.
func UserFromContext(ctx context.Context) (protocol.User, bool) {
	return admission.UserFromContext(ctx)
}
