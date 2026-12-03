package live

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNamedProjectMentionRoundTripDoesNotReplaceRecipient(t *testing.T) {
	p := protocol.Project{ID: protocol.NewProjectID(), Name: "Example", Path: "/not-a-worktree-grant"}
	page := projectMentionPage([]protocol.Project{p})
	team := protocol.TeamProfile{ID: protocol.NewTeamID(), Revision: 1, Name: p.Name}
	refs := append(groupTeamReferences([]protocol.TeamProfile{team}, nil, nil), page.Children[0])
	input := conversationInput(composer.Message{References: refs})
	if len(input.References) != 2 || input.References[0].Target.Kind != "team" {
		t.Fatalf("lost recipient: %#v", input.References)
	}
	project := input.References[1]
	if project.Label != p.Name || project.Target.Kind != "project_ref" || project.Target.Data != p.ID {
		t.Fatalf("unexpected project: %#v", project)
	}
	restored, ok := composerReference(project)
	if !ok || restored.Kind != composer.ProjectReference || restored.ID != p.ID.String() || restored.Label != p.Name {
		t.Fatalf("lost saved project: %#v", restored)
	}
	if staleReference(&composer.Context{References: []composer.Reference{page}}, restored) || !staleReference(&composer.Context{}, restored) {
		t.Fatal("removed project is indistinguishable from a live one")
	}
}

func TestGroupRecipientScopeAndTeamRoundTrip(t *testing.T) {
	group := &protocol.ConversationAssociation{Namespace: "example-product", Kind: protocol.GroupChatAssociationKind, ID: "sailry"}
	draft := &viewapi.ConversationDraft{Association: group}
	if !mentionScope(protocol.Session{}, false, "", draft).group {
		t.Fatal("new group draft has no team recipients")
	}
	project := protocol.NewProjectID()
	draft.Project = project
	if mentionScope(protocol.Session{}, false, "", draft).group {
		t.Fatal("project draft offered group recipients")
	}
	draft.Project = protocol.ProjectID{}
	if mentionScope(protocol.Session{}, true, "", draft).group {
		t.Fatal("a mounted draft upgraded an existing ordinary session")
	}
	s := protocol.Session{Association: group}
	if !mentionScope(s, true, "", nil).group {
		t.Fatal("saved group did not retain team recipients")
	}
	s.Project = &project
	if mentionScope(s, true, "", nil).group {
		t.Fatal("project session offered group recipients")
	}
	team := protocol.TeamProfile{ID: protocol.NewTeamID(), Revision: 12, Name: "Research"}
	offers := groupTeamReferences([]protocol.TeamProfile{team}, nil, nil)
	input := conversationInput(composer.Message{Text: "Discuss", References: offers})
	if len(input.References) != 1 {
		t.Fatal("selected team disappeared on send")
	}
	ref := input.References[0]
	if ref.Target.Kind != "team" || ref.Target.Data != (protocol.TeamReference{ID: team.ID, Revision: 12}) {
		t.Fatalf("wrong target: %#v", ref.Target)
	}
	recovered, ok := composerReference(ref)
	if !ok || recovered.Kind != composer.TeamReference || recovered.ID != offers[0].ID || recovered.Insert != offers[0].Insert {
		t.Fatalf("changed when restored: %#v", recovered)
	}
}

func TestProjectMentionRetainsAuthorizedExecutorThroughDraftRecovery(t *testing.T) {
	local, remote := protocol.NodeID{1}, protocol.NodeID{2}
	project := protocol.Project{ID: protocol.NewProjectID(), Name: "Example"}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Projects = local, []protocol.Project{project}
	source := &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot, updates: make(chan protocol.Update, 1)}}
	r, _, _ := newWindowServicesFixture(t, source, nil)
	cv, comp := &viewmodel.Conversation{ID: protocol.NewSessionID().String()}, composer.New("")
	mentions := func() []composer.Reference {
		refs, _ := r.scopedCatalogReferences(cv, comp, nil, true)
		for _, page := range refs {
			if page.ID == "projects" {
				return page.Children
			}
		}
		return nil
	}
	if len(mentions()) != 1 {
		t.Fatal("expected the local project")
	}
	sourceEntry := protocol.ResourceSource{Node: remote, Name: "Build Box", Projects: []protocol.Project{project}}
	r.resourceCatalog = &protocol.ResourceCatalog{Entry: local, Sources: []protocol.ResourceSource{sourceEntry}}
	rows := mentions()
	if len(rows) != 2 || rows[0].ID == rows[1].ID || rows[1].Description != "Build Box" {
		t.Fatalf("ambiguous project directory: %+v", rows)
	}
	input := conversationInput(composer.Message{References: rows})
	if len(input.References) != 2 || input.References[0].Node != nil || input.References[1].Node == nil || *input.References[1].Node != remote {
		t.Fatalf("unexpected destinations: %+v", input.References)
	}
	recovered, ok := composerReference(input.References[1])
	if !ok || recovered.ID != rows[1].ID || recovered.Label != project.Name {
		t.Fatalf("project lost during recovery: %+v", recovered)
	}
	sourceEntry.Fault = &protocol.Fault{Code: protocol.ErrorCodePermissionDenied}
	r.resourceCatalog = &protocol.ResourceCatalog{Entry: local, Sources: []protocol.ResourceSource{sourceEntry}}
	if len(mentions()) != 1 {
		t.Fatal("project still offered after revocation")
	}
}

func TestGroupMentionCatalogReflectsLiveMembersAndExcludesOutsiders(t *testing.T) {
	roleA := protocol.RoleProfile{ID: protocol.NewRoleID(), Revision: 1, Name: "Alice", Key: "alice"}
	roleB := protocol.RoleProfile{ID: protocol.NewRoleID(), Revision: 1, Name: "Bob", Key: "bob"}
	outsider := protocol.RoleProfile{ID: protocol.NewRoleID(), Revision: 1, Name: "Outsider", Key: "outsider"}
	teamID := protocol.NewTeamID()
	teamRev := uint64(1)
	team := protocol.TeamProfile{ID: teamID, Revision: teamRev, Name: "Dev Group", Key: "dev", Members: []protocol.RoleID{roleA.ID}}
	otherTeam := protocol.TeamProfile{ID: protocol.NewTeamID(), Revision: 1, Name: "Other Group", Key: "other", Members: []protocol.RoleID{outsider.ID}}
	sessID := protocol.NewSessionID()
	sess := protocol.DefaultSession()
	sess.ID = sessID
	sess.Revision = 1
	sess.Association = &protocol.ConversationAssociation{Namespace: "example-product", Kind: protocol.GroupChatAssociationKind, ID: teamID.String()}
	sess.Roles = protocol.RoleSnapshot{
		Execution: protocol.ConversationExecutionTeam,
		Team:      &protocol.TeamReference{ID: teamID, Revision: teamRev},
		Profiles:  []protocol.RoleProfile{roleA}, // Frozen initial session snapshot has only Alice.
	}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	snapshot.Roles = []protocol.RoleProfile{roleA, roleB, outsider}
	snapshot.Teams = []protocol.TeamProfile{team, otherTeam}
	snapshot.Sessions = []protocol.Session{sess}

	transport := &liveRecipientTestTransport{
		conversationTestTransport: conversationTestTransport{snapshot: snapshot},
		nodeUpdates:               make(chan protocol.Update, 4),
	}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = controller.Close() }()
	r := &Runtime{controller: controller, Preferences: &preferences.Store{}, teams: &teamState{composers: map[string]*teamComposer{}}}
	cv := &viewmodel.Conversation{ID: sessID.String()}
	comp := composer.New("")
	draft := &viewapi.ConversationDraft{Team: teamID, Association: &protocol.ConversationAssociation{ID: teamID.String(), RequestedDirectory: "team"}}
	if r.groupMemberMentions(sess, nil) || r.groupMemberMentions(protocol.Session{}, draft) {
		t.Fatal("a team without a coordinator offered multiple recipients")
	}

	refs, _ := r.scopedCatalogReferences(cv, comp, draft, false)
	if catalog := r.composerCatalog(cv.ID); len(catalog.groupTeams) != 0 {
		t.Fatalf("coordinator-led group offered other teams in @ catalog: %+v", catalog.groupTeams)
	}
	var names []string
	for _, page := range refs {
		if page.ID == "agents" {
			for _, child := range page.Children {
				names = append(names, child.Label)
			}
		}
	}
	if len(names) != 0 {
		t.Fatalf("group without a lead offered individual speakers: %v", names)
	}

	// Add Bob to the team and remove Alice in a newer snapshot revision.
	team.Revision = 2
	team.Members = []protocol.RoleID{roleB.ID}
	team.Lead = &roleB.ID
	transport.nodeUpdates <- protocol.Update{
		Kind: "event",
		Data: protocol.EventEnvelope{
			Node:   snapshot.Node,
			Cursor: snapshot.Cursor + 1,
			Event:  protocol.Event{Kind: "team_changed", Data: team},
		},
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := r.snapshot().Teams; len(got) > 0 && got[0].Revision == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if !r.groupMemberMentions(sess, nil) || !r.groupMemberMentions(protocol.Session{}, draft) {
		t.Fatal("directory group did not enable multiple member mentions for existing and new sessions")
	}
	refs, _ = r.scopedCatalogReferences(cv, comp, draft, false)
	names = nil
	for _, page := range refs {
		if page.ID == "agents" {
			for _, child := range page.Children {
				names = append(names, child.Label)
			}
		}
	}
	if !slices.Equal(names, []string{"Bob"}) {
		t.Fatalf("updated live members = %v, want [Bob] without Outsider", names)
	}
}

type liveRecipientTestTransport struct {
	conversationTestTransport
	nodeUpdates chan protocol.Update
}

func (t *liveRecipientTestTransport) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	if topic.Kind != "node" {
		return t.conversationTestTransport.Subscribe(ctx, topic)
	}
	sub := &conversationTestSubscription{updates: make(chan protocol.Update, 4), closed: make(chan struct{})}
	sub.updates <- protocol.Update{Kind: "snapshot", Data: t.snapshot}
	go func() {
		for {
			select {
			case <-sub.closed:
				return
			case u := <-t.nodeUpdates:
				sub.updates <- u
			}
		}
	}()
	return sub, nil
}
