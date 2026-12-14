//go:build sailry_no_remote

package link

import (
	"errors"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNoRemoteTransport(t *testing.T) {
	ctx := t.Context()
	for _, op := range []func() error{
		func() error { _, err := Bind(ctx, EndpointOptions{}); return err },
		func() error { _, err := new(Link).Share(ctx, DefaultPairingService); return err },
		func() error {
			_, err := new(Link).PairPIN(ctx, DefaultPairingService, "123456", &PairingClaim{})
			return err
		},
		func() error { _, err := new(Link).Invite(ctx); return err },
	} {
		var fault *protocol.Fault
		if err := op(); !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeNotConfigured {
			t.Fatalf("operation did not fail closed: %v", err)
		}
	}
}
