package node

import (
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectOutputRouteCapture(t *testing.T) {
	project := protocol.NewProjectID()
	msg := protocol.DefaultConversationInput()
	msg.Text = "Create a cover"
	msg.OutputRoute = &protocol.ProjectOutputRoute{Module: "example", Project: project.String(), ID: "board", Revision: 3}
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	var saved protocol.ConversationInput
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	got := outputRoute(saved.OutputRoute, "example", project)
	if got == nil || got == saved.OutputRoute || *got != *msg.OutputRoute || len(saved.References) != 0 || saved.Context != "" || saved.Text != msg.Text {
		t.Fatal("routing was not isolated from input")
	}
	if outputRoute(saved.OutputRoute, "other", project) != nil || outputRoute(saved.OutputRoute, "example", protocol.NewProjectID()) != nil {
		t.Fatal("route escaped captured scope")
	}
}
