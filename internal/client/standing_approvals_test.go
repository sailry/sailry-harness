package client

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectionStandingApprovalsChanged(t *testing.T) {
	t.Parallel()
	snapshot := projectionSnapshot(1)
	p := NewProjection(snapshot.Node, 1)
	mustApply(t, p, 1, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)

	mustApply(t, p, 1, projectionEvent(2, "standing_approvals_changed", protocol.EventStandingApprovalsChangedPayload{Revision: 4}), Applied)
	if got := p.Snapshot().StandingApprovalsRevision; got != 4 {
		t.Fatalf("StandingApprovalsRevision = %d, want 4", got)
	}
	// Monotonic even if an older/equal revision arrives.
	mustApply(t, p, 1, projectionEvent(3, "standing_approvals_changed", protocol.EventStandingApprovalsChangedPayload{Revision: 4}), Applied)
	if got := p.Snapshot().StandingApprovalsRevision; got != 5 {
		t.Fatalf("StandingApprovalsRevision = %d, want 5", got)
	}
}

func TestCheckApprovalTransitionStandingGrantImmutable(t *testing.T) {
	t.Parallel()
	grantA := protocol.NewStandingApprovalID()
	grantB := protocol.NewStandingApprovalID()
	base := protocol.DefaultConversationApproval()
	base.ID = protocol.NewApprovalID()
	base.Session = protocol.NewSessionID()
	base.Turn = protocol.NewTurnID()
	base.Entry = "entry-1"
	base.State = protocol.ConversationApprovalStateApproved
	base.Source = protocol.ConversationApprovalSourceStandingGrant
	base.StandingGrant = &grantA

	// Identical approval transition succeeds.
	same := base
	copyA := grantA
	same.StandingGrant = &copyA
	if err := checkApprovalTransition(base, same, false); err != nil {
		t.Fatalf("identical standing grant rejected: %v", err)
	}
	// Changing StandingGrant fails.
	changed := base
	changed.StandingGrant = &grantB
	if err := checkApprovalTransition(base, changed, false); err == nil {
		t.Fatal("mutated StandingGrant was accepted")
	}
	// Stripping StandingGrant fails.
	stripped := base
	stripped.StandingGrant = nil
	if err := checkApprovalTransition(base, stripped, false); err == nil {
		t.Fatal("stripped StandingGrant was accepted")
	}
}
