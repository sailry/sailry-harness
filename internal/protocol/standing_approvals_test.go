package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestStandingApprovalsWireAndActive(t *testing.T) {
	t.Parallel()
	proj := NewProjectID()
	grantID := NewStandingApprovalID()
	maxUses := uint64(10)
	expires := int64(2000)
	grant := StandingApproval{
		ID:          grantID,
		Revision:    3,
		Module:      "example-assistant",
		Operation:   ToolOperationStartProjectTask,
		Scope:       StandingApprovalScope{Project: &proj},
		MaxUses:     &maxUses,
		Uses:        4,
		ExpiresAtMs: &expires,
		CreatedAtMs: 1000,
		Note:        "allow lead dispatch",
	}
	if !grant.Active(1500) {
		t.Fatal("grant should be active before expiry and below max uses")
	}
	if grant.Active(2000) {
		t.Fatal("grant should not be active at expiry timestamp")
	}
	exhausted := grant
	exhausted.Uses = 10
	if exhausted.Active(1500) {
		t.Fatal("exhausted grant should not be active")
	}
	revoked := grant
	revokedAt := int64(1200)
	revoked.RevokedAtMs = &revokedAt
	if revoked.Active(1500) {
		t.Fatal("revoked grant should not be active")
	}

	raw, err := json.Marshal(grant)
	if err != nil {
		t.Fatal(err)
	}
	var decoded StandingApproval
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, grant) {
		t.Fatalf("StandingApproval roundtrip = %+v, want %+v", decoded, grant)
	}

	// Commands: list (read-only), create (durable), revoke (durable).
	listCmd := Command{Kind: "list_standing_approvals", Data: CommandListStandingApprovalsPayload{Module: "example-assistant", Project: &proj, IncludeHistory: true}}
	if listCmd.Durable() {
		t.Fatal("list_standing_approvals must be read-only (non-durable)")
	}
	createCmd := Command{Kind: "create_standing_approval", Data: StandingApprovalDraft{
		Module:      "example-assistant",
		Operation:   ToolOperationStartProjectTask,
		Scope:       StandingApprovalScope{Project: &proj},
		MaxUses:     &maxUses,
		ExpiresAtMs: &expires,
		Note:        "auto dispatch",
	}}
	if !createCmd.Durable() {
		t.Fatal("create_standing_approval must be durable")
	}
	revokeCmd := Command{Kind: "revoke_standing_approval", Data: CommandRevokeStandingApprovalPayload{ID: grantID, ExpectedRevision: 3}}
	if !revokeCmd.Durable() {
		t.Fatal("revoke_standing_approval must be durable")
	}

	for _, cmd := range []Command{listCmd, createCmd, revokeCmd} {
		data, err := json.Marshal(cmd)
		if err != nil {
			t.Fatalf("marshal %s: %v", cmd.Kind, err)
		}
		var out Command
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatalf("unmarshal %s: %v", cmd.Kind, err)
		}
		if out.Kind != cmd.Kind {
			t.Fatalf("decoded kind = %q, want %q", out.Kind, cmd.Kind)
		}
	}

	// Outputs and Event.
	for _, out := range []Output{
		{Kind: "standing_approvals", Data: []StandingApproval{grant}},
		{Kind: "standing_approval", Data: grant},
	} {
		data, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal output %s: %v", out.Kind, err)
		}
		var got Output
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("unmarshal output %s: %v", out.Kind, err)
		}
		if got.Kind != out.Kind {
			t.Fatalf("output kind = %q, want %q", got.Kind, out.Kind)
		}
	}

	ev := Event{Kind: "standing_approvals_changed", Data: EventStandingApprovalsChangedPayload{Revision: 7}}
	evBytes, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	var gotEv Event
	if err := json.Unmarshal(evBytes, &gotEv); err != nil {
		t.Fatal(err)
	}
	if gotEv.Kind != "standing_approvals_changed" || gotEv.Data.(*EventStandingApprovalsChangedPayload).Revision != 7 {
		t.Fatalf("event roundtrip = %#v", gotEv)
	}

	// ConversationApproval with standing_grant source and StandingGrant ID.
	approval := DefaultConversationApproval()
	approval.ID = NewApprovalID()
	approval.Session = NewSessionID()
	approval.Turn = NewTurnID()
	approval.Entry = "entry-1"
	approval.State = ConversationApprovalStateApproved
	approval.Source = ConversationApprovalSourceStandingGrant
	approval.StandingGrant = &grantID
	appBytes, err := json.Marshal(approval)
	if err != nil {
		t.Fatal(err)
	}
	var decodedApp ConversationApproval
	if err := json.Unmarshal(appBytes, &decodedApp); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodedApp, approval) {
		t.Fatalf("ConversationApproval roundtrip = %+v, want %+v", decodedApp, approval)
	}
}
