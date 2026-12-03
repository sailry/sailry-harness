package node

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLocalProcessOwnerUsesAdmittedPrincipal(t *testing.T) {
	ctx := t.Context()
	local := protocol.User{ID: protocol.NewUserID(), Local: true, State: "active"}
	other := protocol.User{ID: protocol.NewUserID(), State: "active", Administrator: true}
	if IsLocalProcessOwner(ctx) || IsLocalProcessOwner(store.WithUser(ctx, other)) || IsLocalProcessOwner(store.WithCapturedUser(store.WithUser(ctx, local), other.ID)) {
		t.Fatal("an unverified or non-local principal inherited the machine account")
	}
	if !IsLocalProcessOwner(store.WithCapturedUser(store.WithUser(ctx, local), local.ID)) {
		t.Fatal("local owner was not recognized")
	}
}
