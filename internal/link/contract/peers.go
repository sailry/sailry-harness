// Package contract defines local transport and persistent peer data without
// importing discovery, relay, or network implementations.
package contract

import (
	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type EndpointAddress = peertransport.Address

// InvitationScope is captured by the endpoint sharing the invitation. User is
// meaningful only on a Node; it is never accepted from a pairing claimant.
type InvitationScope struct {
	Kind              protocol.InvitationKind
	ConfigurationSync bool
	User              *protocol.UserID
}

type PeerRelationship struct {
	ID                protocol.NodeID   `json:"id"`
	Name              string            `json:"name,omitempty"`
	Direct            bool              `json:"direct"`
	DirectDirection   PeerDirection     `json:"direct_direction,omitempty"`
	MyDevice          bool              `json:"my_device"`
	Removed           bool              `json:"removed"`
	Sources           []protocol.NodeID `json:"sources"`
	DirectoryRevision uint64            `json:"directory_revision"`
}

// PeerDirection describes which endpoint may call the other's execution service.
type PeerDirection string

const (
	DirectionController PeerDirection = "controller"
	DirectionHost       PeerDirection = "host"
	DirectionBoth       PeerDirection = "both"
)

func (direction PeerDirection) Valid() bool {
	return direction == DirectionController || direction == DirectionHost || direction == DirectionBoth
}

func (direction PeerDirection) AllowsInbound() bool {
	return direction == DirectionController || direction == DirectionBoth
}

func (direction PeerDirection) AllowsOutbound() bool {
	return direction == DirectionHost || direction == DirectionBoth
}

// PeerTrust is one persisted relationship. Both is retained for legacy pairings
// or two independently accepted invitations in opposite directions.
type PeerTrust struct {
	ID        protocol.NodeID `json:"id"`
	Direction PeerDirection   `json:"direction"`
	Legacy    bool            `json:"legacy,omitempty"`
	HasNode   *bool           `json:"has_node,omitempty"`
}

// HostRemovalAttempt retains the exact remote self-revocation request even
// after local trust is removed. It is diagnostic history, never a retry worker.
type HostRemovalAttempt struct {
	Request protocol.Request `json:"request"`
	State   string           `json:"state"`
	Fault   *protocol.Fault  `json:"fault,omitempty"`
	Active  bool             `json:"active"`
}

func ValidHostRemovalState(state string) bool {
	return state == "pending" || state == "unknown" || state == "completed" || state == "failed"
}
