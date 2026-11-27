package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestConversationInputTeamReferenceRoundTrip(t *testing.T) {
	t.Parallel()
	const teamID = "11318a1b-01f5-4fda-9512-034490868e0c"
	const roleID = "3509be59-22f2-46e3-af10-65faf1e55158"
	wire := []byte(`{"text":"@Team @Role @Host","attachments":[],"references":[
		{"target":{"kind":"team","data":{"id":"` + teamID + `","revision":9007199254740993}},"label":"Team"},
		{"target":{"kind":"agent","data":{"id":"` + roleID + `","revision":7}},"label":"Role"},
		{"target":{"kind":"host"},"label":"Host"}
	]}`)
	var input ConversationInput
	if err := json.Unmarshal(wire, &input); err != nil {
		t.Fatal(err)
	}
	if len(input.References) != 3 {
		t.Fatalf("decoded references = %+v", input.References)
	}
	teamTarget, roleTarget, hostTarget := input.References[0].Target, input.References[1].Target, input.References[2].Target
	team, ok := teamTarget.Data.(*TeamReference)
	if teamTarget.Kind != "team" || !ok || team.ID.String() != teamID || team.Revision != 9_007_199_254_740_993 {
		t.Fatalf("decoded team reference = %+v", teamTarget)
	}
	role, ok := roleTarget.Data.(*RoleReference)
	if roleTarget.Kind != "agent" || !ok || role.ID.String() != roleID || role.Revision != 7 {
		t.Fatalf("decoded agent reference = %+v", roleTarget)
	}
	if hostTarget.Kind != "host" || hostTarget.Data != nil {
		t.Fatalf("decoded host reference = %+v", hostTarget)
	}
	for _, payload := range []any{team, *team} {
		input.References[0].Target.Data = payload
		encoded, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(fixtureJSON(t, encoded), fixtureJSON(t, wire)) {
			t.Fatalf("message wire shape changed for %T: got %s, want %s", payload, encoded, wire)
		}
	}
}

func TestConversationInputProjectReferencesRoundTrip(t *testing.T) {
	t.Parallel()
	const projectID = "11318a1b-01f5-4fda-9512-034490868e0c"
	wire := []byte(`{"text":"Compare these projects","attachments":[],"references":[
		{"target":{"kind":"project"},"label":"Current project"},
		{"target":{"kind":"project_ref","data":"` + projectID + `"},"label":"Another project"}
	]}`)
	var input ConversationInput
	if err := json.Unmarshal(wire, &input); err != nil {
		t.Fatal(err)
	}
	if len(input.References) != 2 {
		t.Fatalf("decoded references = %+v", input.References)
	}
	current, selected := input.References[0].Target, input.References[1].Target
	if current.Kind != "project" || current.Data != nil {
		t.Fatalf("decoded legacy project reference = %+v", current)
	}
	id, ok := selected.Data.(*ProjectID)
	if selected.Kind != "project_ref" || !ok || id.String() != projectID {
		t.Fatalf("decoded project reference = %+v", selected)
	}
	for _, payload := range []any{id, *id} {
		input.References[1].Target.Data = payload
		encoded, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(fixtureJSON(t, encoded), fixtureJSON(t, wire)) {
			t.Fatalf("project references changed for %T: got %s, want %s", payload, encoded, wire)
		}
	}
}

func TestConversationReferenceTargetRejectsInvalidProjectPayload(t *testing.T) {
	t.Parallel()
	for _, wire := range []string{
		`{"kind":"project_ref"}`,
		`{"kind":"project_ref","data":null}`,
		`{"kind":"project_ref","data":"/some/path"}`,
		`{"kind":"project_ref","data":"00000000-0000-0000-0000-000000000000"}`,
		`{"kind":"project_ref","data":{"id":"11318a1b-01f5-4fda-9512-034490868e0c"}}`,
	} {
		var target ConversationReferenceTarget
		if err := json.Unmarshal([]byte(wire), &target); err == nil {
			t.Errorf("accepted invalid project reference %s", wire)
		}
	}
	if _, err := json.Marshal(ConversationReferenceTarget{Kind: "project_ref", Data: "/some/path"}); err == nil {
		t.Error("encoded a path as a project reference")
	}
}

func TestConversationReferenceTargetRejectsInvalidTeamPayload(t *testing.T) {
	t.Parallel()
	for _, wire := range []string{
		`{"kind":"team"}`,
		`{"kind":"team","data":null}`,
		`{"kind":"team","data":{"revision":1}}`,
		`{"kind":"team","data":{"id":"11318a1b-01f5-4fda-9512-034490868e0c"}}`,
	} {
		var target ConversationReferenceTarget
		if err := json.Unmarshal([]byte(wire), &target); err == nil {
			t.Errorf("accepted invalid team reference %s", wire)
		}
	}
	if _, err := json.Marshal(ConversationReferenceTarget{Kind: "team", Data: RoleReference{}}); err == nil {
		t.Error("encoded a role reference as a team reference")
	}
}
