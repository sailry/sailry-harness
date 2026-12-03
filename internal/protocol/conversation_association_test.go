package protocol

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSailryBotDiscussionScope(t *testing.T) {
	t.Parallel()
	const namespace = "example-product"
	const groupKey = "group:00112233445566778899aabbccddeeff"
	const id = "00112233-4455-6677-8899-aabbccddeeff"
	for _, test := range []struct {
		name        string
		association ConversationAssociation
		want        bool
	}{
		{"default group", ConversationAssociation{Namespace: namespace, Kind: GroupChatAssociationKind, ID: "sailry"}, true},
		{"named group", ConversationAssociation{Namespace: namespace, Kind: NamedGroupChatAssociationKind, ID: groupKey, Members: &GroupChatMembers{}}, true},
		{"legacy default", ConversationAssociation{Namespace: namespace, Kind: "assistant", ID: "sailry"}, true},
		{"team", ConversationAssociation{Namespace: namespace, Kind: "assistant", ID: "team:" + id}, true},
		{"role", ConversationAssociation{Namespace: namespace, Kind: "assistant", ID: "role:" + id}, true},
		{"project lead", ConversationAssociation{Namespace: namespace, Kind: ProjectLeadAssociationKind, ID: "project:" + id}, true},
		{"project lead with members", ConversationAssociation{Namespace: namespace, Kind: ProjectLeadAssociationKind, ID: "project:" + id, Members: &GroupChatMembers{}}, false},
		{"project lead wrong prefix", ConversationAssociation{Namespace: namespace, Kind: ProjectLeadAssociationKind, ID: "team:" + id}, false},
		{"project lead bad uuid", ConversationAssociation{Namespace: namespace, Kind: ProjectLeadAssociationKind, ID: "project:not-a-uuid"}, false},
		{"project lead wrong namespace", ConversationAssociation{Namespace: "plugin", Kind: ProjectLeadAssociationKind, ID: "project:" + id}, false},
		{"wrong namespace", ConversationAssociation{Namespace: "plugin", Kind: "assistant", ID: "sailry"}, false},
		{"wrong kind", ConversationAssociation{Namespace: namespace, Kind: "execution", ID: "sailry"}, false},
		{"wrong default recipient", ConversationAssociation{Namespace: namespace, Kind: GroupChatAssociationKind, ID: "other"}, false},
		{"unbound named group", ConversationAssociation{Namespace: namespace, Kind: NamedGroupChatAssociationKind, ID: groupKey}, false},
		{"malformed named group", ConversationAssociation{Namespace: namespace, Kind: NamedGroupChatAssociationKind, ID: "group:fake", Members: &GroupChatMembers{}}, false},
		{"suffix is not a role ID", ConversationAssociation{Namespace: namespace, Kind: "assistant", ID: "role:reviewer"}, false},
		{"owner bot", ConversationAssociation{Namespace: namespace, Kind: BotAssociationKind, ID: "bot:00112233445566778899aabbccddeeff"}, true},
		{"owner bot with members", ConversationAssociation{Namespace: namespace, Kind: BotAssociationKind, ID: "bot:00112233445566778899aabbccddeeff", Members: &GroupChatMembers{}}, false},
		{"owner bot bad id", ConversationAssociation{Namespace: namespace, Kind: BotAssociationKind, ID: "bot:default"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := Session{Association: &test.association}
			if got := base.IsSailryBotDiscussion(); got != test.want {
				t.Fatalf("IsSailryBotDiscussion() = %v, want %v", got, test.want)
			}
			if gotID, gotOK := test.association.ProjectLeadID(); gotOK != (test.name == "project lead") || (gotOK && gotID.String() != id) {
				t.Fatalf("ProjectLeadID() = (%s, %v)", gotID, gotOK)
			}
			project, origin := ProjectID{1}, &Delegation{}
			for _, scoped := range []Session{
				{Association: base.Association, Project: &project},
				{Association: base.Association, ProjectTask: &ProjectTaskOrigin{}},
				{Association: base.Association, Delegation: &origin},
				{Association: base.Association, Config: SessionConfig{Assistant: &PluginConversationBinding{}}},
			} {
				if scoped.IsSailryBotDiscussion() {
					t.Fatalf("execution or plugin captured as Bot discussion: %+v", scoped)
				}
			}
		})
	}
	if (Session{}).IsSailryBotDiscussion() {
		t.Fatal("ordinary unassociated conversation was classified as a Bot")
	}
}

func TestSilentNativeModuleDiscussionScope(t *testing.T) {
	t.Parallel()
	const id = "00112233-4455-6677-8899-aabbccddeeff"
	assoc := ConversationAssociation{
		Namespace: "example-product",
		Kind:      "module_hidden",
		ID:        "team:" + id,
	}
	if assoc.IsSailryBotDiscussion() {
		t.Fatal("non-silent custom module association must not be classified as Bot discussion")
	}
	if (Session{Association: &assoc}).IsSailryBotDiscussion() {
		t.Fatal("session without Silent=true must not be classified as Bot discussion")
	}
	silent := Session{Association: &assoc, Config: SessionConfig{Silent: true}}
	if !silent.IsSailryBotDiscussion() {
		t.Fatal("silent native module discussion should be classified as Bot discussion")
	}
	project, origin := ProjectID{1}, &Delegation{}
	for _, scoped := range []Session{
		{Association: &assoc, Config: SessionConfig{Silent: true}, Project: &project},
		{Association: &assoc, Config: SessionConfig{Silent: true}, ProjectTask: &ProjectTaskOrigin{}},
		{Association: &assoc, Config: SessionConfig{Silent: true}, Delegation: &origin},
		{Association: &assoc, Config: SessionConfig{Silent: true, Assistant: &PluginConversationBinding{}}},
		{Association: &ConversationAssociation{Namespace: "plugin", Kind: "module_hidden", ID: "team:" + id}, Config: SessionConfig{Silent: true}},
		{Association: &ConversationAssociation{Namespace: "example-product", Kind: "module_hidden", ID: "team:" + id, Members: &GroupChatMembers{}}, Config: SessionConfig{Silent: true}},
		{Association: &ConversationAssociation{Namespace: "example-product", Kind: "module_hidden", ID: "team:" + id, Channel: &ExternalRef{Provider: "feishu", Kind: "chat", ID: "c1"}}, Config: SessionConfig{Silent: true}},
		{Association: &ConversationAssociation{Namespace: "example-product", Kind: "", ID: "team:" + id}, Config: SessionConfig{Silent: true}},
		{Association: &ConversationAssociation{Namespace: "example-product", Kind: "module_hidden", ID: "   "}, Config: SessionConfig{Silent: true}},
	} {
		if scoped.IsSailryBotDiscussion() {
			t.Fatalf("scoped/invalid silent association should not be classified as Bot discussion: %+v", scoped)
		}
	}
}

func TestGroupChatAssociationMembersWireCompatibility(t *testing.T) {
	legacyJSON := `{"namespace":"example-product","kind":"group_chat","id":"sailry"}`
	var legacy ConversationAssociation
	if err := json.Unmarshal([]byte(legacyJSON), &legacy); err != nil {
		t.Fatal(err)
	}
	if encoded, err := json.Marshal(legacy); err != nil || string(encoded) != legacyJSON || legacy.Members != nil {
		t.Fatalf("legacy association changed: %s (%v)", encoded, err)
	}
	team, role := NewTeamID(), NewRoleID()
	if !legacy.IsGroupChat() || !legacy.Members.AllowsTeam(team) || !legacy.Members.AllowsRole(role) {
		t.Fatal("legacy group is not open")
	}

	var empty ConversationAssociation
	if err := json.Unmarshal([]byte(`{"namespace":"example-product","kind":"named_group_chat","id":"private","members":{}}`), &empty); err != nil {
		t.Fatal(err)
	}
	if !empty.IsGroupChat() || empty.Members == nil || empty.Members.AllowsTeam(team) || empty.Members.AllowsRole(role) {
		t.Fatal("an explicit empty member list became an open group")
	}
	if encoded, err := json.Marshal(empty); err != nil || string(encoded) != `{"namespace":"example-product","kind":"named_group_chat","id":"private","members":{}}` {
		t.Fatalf("empty member list was not retained: %s (%v)", encoded, err)
	}

	named := empty
	named.Members = &GroupChatMembers{Teams: []TeamID{team}, Roles: []RoleID{role}}
	open := named
	open.Kind, open.Members = GroupChatAssociationKind, nil
	if !named.SameIdentity(empty) || named.SameIdentity(open) {
		t.Fatal("member list changed the association identity")
	}
	start := DefaultConversationStart()
	start.Association = &named
	start.Message.Text = "Discuss"
	body, err := json.Marshal(start)
	if err != nil {
		t.Fatal(err)
	}
	var loadedStart ConversationStart
	if err := json.Unmarshal(body, &loadedStart); err != nil || !reflect.DeepEqual(loadedStart.Association, &named) {
		t.Fatalf("start_session lost the mixed member list: %s (%v)", body, err)
	}

	session := DefaultSession()
	session.Config = DefaultSessionConfig()
	session.Config.Provider, session.Config.Mode, session.Config.Permission = NewProviderID(), WorkModeCode, PermissionAsk
	session.ID, session.Worktree, session.Association = NewSessionID(), NewWorktreeID(), &named
	body, err = json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	var loadedSession Session
	if err := json.Unmarshal(body, &loadedSession); err != nil || !reflect.DeepEqual(loadedSession.Association, &named) {
		t.Fatalf("session lost the mixed member list: %s (%v)", body, err)
	}
}

func TestDirectoryStartRequiresACapablePeer(t *testing.T) {
	draft := DefaultConversationStart()
	draft.Message.Text = "Talk"
	draft.Association = &ConversationAssociation{Namespace: "studio", Kind: "member", ID: NewRoleID().String(), RequestedDirectory: "role"}
	older := map[string]func() any{
		"start_session":          commandVariants["start_session"],
		startSessionWithRoleKind: commandVariants[startSessionWithRoleKind],
	}
	for _, role := range []*RoleReference{nil, {ID: NewRoleID(), Revision: 1}} {
		draft.Role = role
		for _, input := range []any{draft, &draft} {
			body, err := json.Marshal(Command{Kind: "start_session", Data: input})
			if err != nil {
				t.Fatal(err)
			}
			decoder := newDecoder(body)
			decoder.tolerance = PeerCommand
			_, _, err = decoder.Union("kind", "data", older, false)
			decoder.release()
			if err == nil || !strings.Contains(err.Error(), `unknown variant "start_directory_session"`) {
				t.Fatalf("legacy peer accepted a directory start: %s, %v", body, err)
			}
		}
	}
	if err := DecodeAs(PeerCommand, []byte(`{"kind":"start_directory_session","data":{"message":{"text":"Talk","attachments":[]}}}`), new(Command)); err == nil || !strings.Contains(err.Error(), "directory selection is required") {
		t.Fatalf("a directory-aware command did not require its directory: %v", err)
	}
}
