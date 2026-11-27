package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestGroupChatAssociationMembersWireCompatibility(t *testing.T) {
	legacyJSON := `{"namespace":"sailry-code","kind":"group_chat","id":"sailry"}`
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
	if err := json.Unmarshal([]byte(`{"namespace":"sailry-code","kind":"named_group_chat","id":"private","members":{}}`), &empty); err != nil {
		t.Fatal(err)
	}
	if !empty.IsGroupChat() || empty.Members == nil || empty.Members.AllowsTeam(team) || empty.Members.AllowsRole(role) {
		t.Fatal("an explicit empty member list became an open group")
	}
	if encoded, err := json.Marshal(empty); err != nil || string(encoded) != `{"namespace":"sailry-code","kind":"named_group_chat","id":"private","members":{}}` {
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
