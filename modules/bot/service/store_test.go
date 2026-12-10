package bot

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStorePermissionsAndChannels(t *testing.T) {
	store := NewStore(t.TempDir())

	roleID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	roleKey := "role:" + roleID.String()
	teamKey := "team:" + teamID.String()

	if got := store.ContactPermission(roleKey); got != protocol.PermissionSmart {
		t.Fatalf("default permission = %q, want %q", got, protocol.PermissionSmart)
	}
	if err := store.SetContactPermission(roleKey, protocol.PermissionFull); err != nil {
		t.Fatalf("SetContactPermission: %v", err)
	}
	if got := store.ContactPermission(roleKey); got != protocol.PermissionFull {
		t.Fatalf("saved permission = %q, want %q", got, protocol.PermissionFull)
	}
	if err := store.SetContactPermission("invalid", protocol.PermissionAsk); err == nil {
		t.Fatal("expected error for invalid contact key")
	}

	// Save a built-in Feishu IM channel and verify PublicChannel() redacts secrets.
	saved, err := store.SaveChannel(ChannelConfig{
		Kind:               ChannelKindBuiltin,
		Driver:             "feishu",
		Name:               "Ops Bot",
		TargetRecipient:    teamKey,
		Enabled:            true,
		AllowOwnerCommands: true,
		ExternalMembers: []ExternalMember{
			{ID: "ou_owner", Name: "Owner", Role: ExternalMemberOwner},
			{ID: "ou_member", Name: "Member", Role: ExternalMemberMember},
		},
		Config: map[string]string{
			"app_id":     "cli_123",
			"app_secret": "sec_secret_value",
		},
	}, 0)
	if err != nil {
		t.Fatalf("SaveChannel: %v", err)
	}
	if saved.Revision != 1 {
		t.Fatalf("Revision = %d, want 1", saved.Revision)
	}
	if _, leaked := saved.Config["app_secret"]; leaked {
		t.Fatal("PublicChannel leaked app_secret")
	}
	if !slices.Contains(saved.ConfiguredSecrets, "app_secret") {
		t.Fatalf("ConfiguredSecrets = %v, want app_secret", saved.ConfiguredSecrets)
	}

	// Edit with blank secret retains existing secret.
	updated, err := store.SaveChannel(ChannelConfig{
		ID:                 saved.ID,
		Kind:               ChannelKindBuiltin,
		Driver:             "feishu",
		Name:               "Ops Bot Renamed",
		TargetRecipient:    teamKey,
		Enabled:            true,
		AllowOwnerCommands: true,
		ExternalMembers:    saved.ExternalMembers,
		Config: map[string]string{
			"app_id": "cli_123",
		},
	}, saved.Revision)
	if err != nil {
		t.Fatalf("SaveChannel update: %v", err)
	}
	if updated.Revision != 2 {
		t.Fatalf("updated Revision = %d, want 2", updated.Revision)
	}
	rawChannels, err := store.ListChannels()
	if err != nil || len(rawChannels) != 1 {
		t.Fatalf("ListChannels = %v, %v", rawChannels, err)
	}
	if rawChannels[0].Config["app_secret"] != "sec_secret_value" {
		t.Fatalf("retained secret = %q, want sec_secret_value", rawChannels[0].Config["app_secret"])
	}

	// Verify ExternalMemberByID lookup.
	if m, ok := rawChannels[0].ExternalMemberByID("ou_owner"); !ok || m.Role != ExternalMemberOwner {
		t.Fatalf("ExternalMemberByID(ou_owner) = %+v, %v", m, ok)
	}
	if _, ok := rawChannels[0].ExternalMemberByID("ou_unknown"); ok {
		t.Fatal("expected unknown external member to be rejected")
	}

	// Verify receipt dedup + turn reply effect queue.
	turnID := protocol.NewTurnID()
	fresh, err := store.RecordReceipt(ChannelReceipt{
		ChannelID: saved.ID,
		EventID:   "evt_1",
		Target:    "oc_chat_1",
		SenderID:  "ou_owner",
	})
	if err != nil || !fresh {
		t.Fatalf("RecordReceipt first = %v, %v", fresh, err)
	}
	dup, err := store.RecordReceipt(ChannelReceipt{
		ChannelID: saved.ID,
		EventID:   "evt_1",
	})
	if err != nil || dup {
		t.Fatalf("RecordReceipt dup = %v, %v", dup, err)
	}
	if err := store.BindReceiptTurn(saved.ID, "evt_1", turnID); err != nil {
		t.Fatalf("BindReceiptTurn: %v", err)
	}
	ch, rec, found, err := store.FindReceiptByTurn(turnID)
	if err != nil || !found || ch.ID != saved.ID || rec.Target != "oc_chat_1" {
		t.Fatalf("FindReceiptByTurn = %+v, %+v, %v, %v", ch, rec, found, err)
	}
	eff, queued, err := store.QueueTurnReplyEffect(ch, rec, turnID, "Hello from Bot")
	if err != nil || !queued || eff.Summary != "Hello from Bot" {
		t.Fatalf("QueueTurnReplyEffect = %+v, %v, %v", eff, queued, err)
	}
	if err := store.MarkEffectDelivered(eff.ID); err != nil {
		t.Fatalf("MarkEffectDelivered: %v", err)
	}
	pending, err := store.PendingEffects(saved.ID)
	if err != nil || len(pending) != 0 {
		t.Fatalf("PendingEffects = %v, %v", pending, err)
	}
}

func TestStorePinnedContacts(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.SetContactPinned(DefaultGroupContactKey, true); err != nil {
		t.Fatalf("SetContactPinned default group: %v", err)
	}
	pinned, err := store.PinnedContacts()
	if err != nil {
		t.Fatalf("PinnedContacts: %v", err)
	}
	if pinned[DefaultGroupContactKey] <= 0 {
		t.Fatalf("expected %q pinned timestamp > 0, got %v", DefaultGroupContactKey, pinned)
	}
	if err := store.SetContactPinned(DefaultGroupContactKey, false); err != nil {
		t.Fatalf("SetContactPinned unpin: %v", err)
	}
	pinned, err = store.PinnedContacts()
	if err != nil {
		t.Fatalf("PinnedContacts after unpin: %v", err)
	}
	if _, exists := pinned[DefaultGroupContactKey]; exists {
		t.Fatalf("expected %q removed after unpin, got %v", DefaultGroupContactKey, pinned)
	}
}
