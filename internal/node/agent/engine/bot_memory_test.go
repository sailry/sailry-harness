package engine

import (
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOnlyExecutingBotReceivesNotebook(t *testing.T) {
	t.Parallel()
	lead, worker := protocol.NewRoleID(), protocol.NewRoleID()
	inv := &store.AgentInvocation{}
	inv.Turn.Roles = protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam, Profiles: []protocol.RoleProfile{{ID: lead}, {ID: worker}}}
	x := &execution{inv: inv}
	if id := executingBot(x); id != (protocol.RoleID{}) {
		t.Fatal("catalog-only Bot received a notebook", id)
	}
	inv.Turn.Roles.Profiles = inv.Turn.Roles.Profiles[:1]
	if id := executingBot(x); id != (protocol.RoleID{}) {
		t.Fatal("a one-Bot catalog disclosed its notebook", id)
	}
	inv.Turn.Roles.SelectedRole = lead
	if id := executingBot(x); id != lead {
		t.Fatal("missing explicitly selected Bot's notebook", id)
	}
	inv.Turn.Roles.SelectedRole = protocol.RoleID{}
	inv.Turn.Roles.Team = &protocol.TeamReference{ID: protocol.NewTeamID(), Revision: 1}
	inv.Turn.Roles.Lead = lead
	if id := executingBot(x); id != (protocol.RoleID{}) {
		t.Fatal("ordinary roster selection disclosed its captain's notebook", id)
	}
	inv.Turn.Roles.FlowStep = &protocol.TeamFlowStep{Role: lead}
	if id := executingBot(x); id != lead {
		t.Fatal("wrong squad captain", id)
	}
	inv.Turn.Roles.FlowStep = &protocol.TeamFlowStep{Kind: protocol.TeamFlowReview, Role: worker}
	if id := executingBot(x); id != worker {
		t.Fatal("wrong step notebook", id)
	}
	inv.Turn.Roles.FlowStep = nil
	x.childRole = &protocol.RoleProfile{ID: worker}
	if id := executingBot(x); id != worker {
		t.Fatal("delegated Bot received its parent's notebook", id)
	}
	call := fantasy.Call{Prompt: []fantasy.Message{{Role: fantasy.MessageRoleSystem}, {Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: "Perform the review."}}}}}
	attachBotMemory(&call, "Quoted note")
	if len(call.Prompt[0].Content) != 0 || len(call.Prompt[1].Content) != 2 || call.Prompt[1].Content[0].(fantasy.TextPart).Text != "Quoted note" || call.Prompt[1].Content[1].(fantasy.TextPart).Text != "Perform the review." {
		t.Fatalf("note changed the system instruction or request: %+v", call.Prompt)
	}
}
