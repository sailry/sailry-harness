package botnode

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

type stubChannelAdapter struct {
	provider string
	events   []protocol.TaskFeedbackEvent
}

func (s *stubChannelAdapter) Provider() string { return s.provider }
func (s *stubChannelAdapter) EmitTaskFeedback(_ context.Context, ev protocol.TaskFeedbackEvent) error {
	s.events = append(s.events, ev)
	return nil
}

type stubToolContributor struct {
	metas  []moduleapi.ToolMeta
	called bool
}

func (s *stubToolContributor) Catalog() []moduleapi.ToolMeta { return s.metas }
func (s *stubToolContributor) ToolsForContact(_ context.Context, _ moduleapi.Host, _ *contract.AgentInvocation, _ ContactInfo) ([]toolapi.Tool, error) {
	s.called = true
	return nil, nil
}

type fakeHost struct {
	moduleapi.Host
	roles []protocol.RoleProfile
	teams []protocol.TeamProfile
	svc   moduleapi.ModuleService
}

func (f *fakeHost) ListRoles(context.Context) ([]protocol.RoleProfile, error) { return f.roles, nil }
func (f *fakeHost) ListTeams(context.Context) ([]protocol.TeamProfile, error) { return f.teams, nil }
func (f *fakeHost) ModuleService(id string) (moduleapi.ModuleService, bool) {
	if id == ModuleID && f.svc != nil {
		return f.svc, true
	}
	return nil, false
}

func TestModuleDirectoryDiscussionsAndHooks(t *testing.T) {
	roleID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()

	tc := &stubToolContributor{
		metas: []moduleapi.ToolMeta{{Name: "custom_product_tool"}},
	}
	mod := Module(
		WithAssociationNamespace("sailry-code"),
		WithPromptContributor(func(_ context.Context, _ moduleapi.Host, _ *contract.AgentInvocation, contact ContactInfo) ([]string, error) {
			return []string{"EXTRA:" + contact.Kind + ":" + contact.Key}, nil
		}),
		WithToolContributor(tc),
		WithChannelAdapter(&stubChannelAdapter{provider: "feishu"}),
	)

	if mod.ID() != ModuleID {
		t.Fatalf("ID = %q, want %q", mod.ID(), ModuleID)
	}
	if len(mod.Catalog()) != 1 || mod.Catalog()[0].Name != "custom_product_tool" {
		t.Fatalf("Catalog = %+v", mod.Catalog())
	}

	ddp := mod.(moduleapi.DirectoryDiscussionProvider)
	discussions := ddp.DirectoryDiscussions()
	if len(discussions) != 2 {
		t.Fatalf("DirectoryDiscussions len = %d, want 2", len(discussions))
	}
	for _, d := range discussions {
		if d.Namespace != "sailry-code" {
			t.Fatalf("discussion namespace = %q, want sailry-code", d.Namespace)
		}
		if !d.ReadOnlyHistory || d.ResumeHistoryOnSend != (d.Directory == contract.DirectoryRole) {
			t.Fatalf("unexpected history policy for %s", d.Kind)
		}
		if !d.FullConversationTools {
			t.Fatalf("discussion %q FullConversationTools = false, want true", d.Kind)
		}
	}

	host := &fakeHost{
		roles: []protocol.RoleProfile{{ID: roleID, Name: "Alpha"}},
		teams: []protocol.TeamProfile{{ID: teamID, Name: "Core Team", Members: []protocol.RoleID{roleID}, Lead: &roleID}},
	}

	inv := &contract.AgentInvocation{
		Session: protocol.Session{
			Association: &protocol.ConversationAssociation{
				Namespace: "sailry-code",
				Kind:      bot.BotDeskAssociation,
				ID:        roleID.String(),
			},
		},
	}
	inv.Turn.Roles.Profiles = []protocol.RoleProfile{{ID: roleID, Name: "Alpha"}}

	mcp := mod.(moduleapi.ModelContextProvider)
	parts, err := mcp.ModelContextForTurn(context.Background(), host, inv)
	if err != nil {
		t.Fatalf("ModelContextForTurn: %v", err)
	}
	if len(parts) != 2 {
		t.Fatalf("ModelContextForTurn len = %d, want 2: %v", len(parts), parts)
	}
	if !strings.Contains(parts[0], "spawn_agent") {
		t.Fatalf("base prompt missing spawn_agent delegation guidance: %q", parts[0])
	}
	if parts[1] != "EXTRA:bot:role:"+roleID.String() {
		t.Fatalf("contributed prompt = %q", parts[1])
	}

	if _, err := mod.ToolsForTurn(context.Background(), host, inv); err != nil {
		t.Fatalf("ToolsForTurn: %v", err)
	}
	if !tc.called {
		t.Fatal("expected ToolContributor.ToolsForContact to be invoked")
	}
}

func TestResolveLiveContactRejectsRemovedSpeakerAfterLeadCleared(t *testing.T) {
	lead, member := protocol.NewRoleID(), protocol.NewRoleID()
	team := protocol.TeamProfile{ID: protocol.NewTeamID(), Members: []protocol.RoleID{lead, member}, Lead: &lead}
	host := &fakeHost{teams: []protocol.TeamProfile{team}}
	inv := &contract.AgentInvocation{Session: protocol.Session{
		Association: &protocol.ConversationAssociation{Namespace: "sailry-code", Kind: bot.SquadDeskAssociation, ID: team.ID.String()},
	}}
	inv.Turn.Roles.Team = &protocol.TeamReference{ID: team.ID}
	inv.Turn.Roles.SelectedRole = lead
	check := func(want bool) {
		t.Helper()
		got, ok, err := ResolveLiveContact(t.Context(), host, inv, "sailry-code", nil)
		if err != nil || ok != want {
			t.Fatalf("live contact = %+v, %v, %v, want allowed=%v", got, ok, err, want)
		}
	}
	check(true)
	host.teams[0].Lead = nil
	host.teams[0].Members = []protocol.RoleID{member}
	check(false)
	inv.Turn.Roles.SelectedRole = member
	check(true)
	inv.Turn.Roles.SelectedRole = protocol.RoleID{}
	check(true)
}

func TestAdmitInboundIM(t *testing.T) {
	teamKey := "team:" + protocol.NewTeamID().String()

	openGroup := bot.ChannelConfig{
		Kind:            bot.ChannelKindBuiltin,
		Driver:          "feishu",
		TargetRecipient: teamKey,
	}
	if admitInboundIM(openGroup, imMessage{SenderID: "u1", Text: "hi", Mentioned: false, Direct: false}) {
		t.Fatal("open group should reject unmentioned non-DM message")
	}
	if !admitInboundIM(openGroup, imMessage{SenderID: "u1", Text: "hi", Mentioned: true}) {
		t.Fatal("open group should admit @mentioned message")
	}

	bound := bot.ChannelConfig{
		Kind:               bot.ChannelKindBuiltin,
		Driver:             "feishu",
		TargetRecipient:    teamKey,
		AllowOwnerCommands: false,
		ExternalMembers: []bot.ExternalMember{
			{ID: "owner_1", Role: bot.ExternalMemberOwner},
			{ID: "member_1", Role: bot.ExternalMemberMember},
		},
	}
	if admitInboundIM(bound, imMessage{SenderID: "stranger", Text: "hi", Mentioned: true, Direct: true}) {
		t.Fatal("bound channel must reject unknown sender")
	}
	if admitInboundIM(bound, imMessage{SenderID: "owner_1", Text: "hi", Mentioned: true, Direct: true}) {
		t.Fatal("bound channel with AllowOwnerCommands=false must reject owner command")
	}
	bound.AllowOwnerCommands = true
	if admitInboundIM(bound, imMessage{SenderID: "owner_1", Text: "hi", Mentioned: false, Direct: false}) {
		t.Fatal("owner command must require Mentioned or Direct")
	}
	if !admitInboundIM(bound, imMessage{SenderID: "owner_1", Text: "hi", Direct: true}) {
		t.Fatal("owner DM with AllowOwnerCommands=true should be admitted")
	}
	if !admitInboundIM(bound, imMessage{SenderID: "member_1", Text: "hi"}) {
		t.Fatal("known non-owner member should be admitted")
	}
}

func TestFormatIMPlainText(t *testing.T) {
	raw := "## Summary\n\n**Done** by [Alpha](sailry-bot://role/123) — see [Docs](https://example.com/docs)\n\n```card\n{\"title\":\"Status\",\"items\":[{\"status\":\"ok\",\"title\":\"Build green\"}]}\n```"
	got := FormatIMPlainText(raw)
	if strings.Contains(got, "sailry-bot://") || strings.Contains(got, "**") || strings.Contains(got, "## ") {
		t.Fatalf("FormatIMPlainText left desktop markdown: %q", got)
	}
	if !strings.Contains(got, "Alpha") || !strings.Contains(got, "Docs (https://example.com/docs)") || !strings.Contains(got, "• [ok] Build green") {
		t.Fatalf("unexpected formatted text: %q", got)
	}
}

func TestBotServiceActionsAndRedaction(t *testing.T) {
	mod := Module(WithChannelAdapter(&stubChannelAdapter{provider: "feishu"}))
	msp := mod.(moduleapi.ModuleServiceProvider)
	svcRaw, err := msp.OpenModuleService(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("OpenModuleService: %v", err)
	}
	defer svcRaw.Close()
	svc := svcRaw.(*BotService)

	if _, ok := svc.ChannelAdapter("feishu"); !ok {
		t.Fatal("expected registered feishu ChannelAdapter")
	}

	roleKey := "role:" + protocol.NewRoleID().String()
	permIn, _ := json.Marshal(map[string]any{"target": roleKey, "permission": protocol.PermissionFull})
	if _, err := svc.Call(context.Background(), protocol.NodeID{}, protocol.RequestID{}, protocol.NativeModuleCall{
		Action: "set_permission",
		Input:  permIn,
	}); err != nil {
		t.Fatalf("set_permission: %v", err)
	}

	host := &fakeHost{svc: svc}
	if got := ContactExecutionPermission(host, roleKey); got != protocol.PermissionFull {
		t.Fatalf("ContactExecutionPermission = %q, want %q", got, protocol.PermissionFull)
	}

	saveIn, _ := json.Marshal(map[string]any{
		"channel": bot.ChannelConfig{
			Kind:            bot.ChannelKindBuiltin,
			Driver:          "telegram",
			Name:            "TG Bot",
			TargetRecipient: roleKey,
			Enabled:         false,
			Config:          map[string]string{"bot_token": "123:secret"},
		},
	})
	out, err := svc.Call(context.Background(), protocol.NodeID{}, protocol.RequestID{}, protocol.NativeModuleCall{
		Action: "save_channel",
		Input:  saveIn,
	})
	if err != nil {
		t.Fatalf("save_channel: %v", err)
	}
	if strings.Contains(string(out), "123:secret") {
		t.Fatalf("save_channel leaked secret: %s", string(out))
	}

	stateOut, err := svc.Call(context.Background(), protocol.NodeID{}, protocol.RequestID{}, protocol.NativeModuleCall{
		Action: "get_state",
	})
	if err != nil {
		t.Fatalf("get_state: %v", err)
	}
	if strings.Contains(string(stateOut), "123:secret") {
		t.Fatalf("get_state leaked secret: %s", string(stateOut))
	}
	var snap StateSnapshot
	if err := json.Unmarshal(stateOut, &snap); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	if len(snap.Channels) != 1 || len(snap.BuiltinDrivers) != len(bot.ChannelDrivers) {
		t.Fatalf("unexpected state snapshot: %+v", snap)
	}
}

type approvalHost struct {
	fakeHost
	grant protocol.StandingApproval
}

func (*approvalHost) Now() time.Time { return time.UnixMilli(100) }
func (h *approvalHost) ListStandingApprovals(context.Context, *protocol.ProjectID) ([]protocol.StandingApproval, error) {
	return []protocol.StandingApproval{h.grant}, nil
}

func TestHasContactDispatchApproval(t *testing.T) {
	project, other := protocol.ProjectID{1}, protocol.ProjectID{2}
	expired, limit := int64(99), uint64(1)
	owner := &approvalHost{}
	caller := &fakeHost{svc: &BotService{host: owner}}
	for _, tc := range []struct {
		name    string
		modify  func(*protocol.StandingApproval)
		allowed bool
	}{
		{"project", func(*protocol.StandingApproval) {}, true},
		{"global", func(g *protocol.StandingApproval) { g.Scope.Project = nil }, true},
		{"other project", func(g *protocol.StandingApproval) { g.Scope.Project = &other }, false},
		{"other module", func(g *protocol.StandingApproval) { g.Module = "other" }, false},
		{"other operation", func(g *protocol.StandingApproval) { g.Operation = protocol.ToolOperationCreateProjectTodo }, false},
		{"expired", func(g *protocol.StandingApproval) { g.ExpiresAtMs = &expired }, false},
		{"revoked", func(g *protocol.StandingApproval) { g.RevokedAtMs = &expired }, false},
		{"exhausted", func(g *protocol.StandingApproval) { g.MaxUses, g.Uses = &limit, limit }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner.grant = protocol.StandingApproval{Module: ModuleID, Operation: protocol.ToolOperationStartProjectTask, Scope: protocol.StandingApprovalScope{Project: &project}}
			tc.modify(&owner.grant)
			if ok, err := HasContactDispatchApproval(t.Context(), caller, project); err != nil || ok != tc.allowed {
				t.Fatalf("allowed = %t, %v", ok, err)
			}
		})
	}
}
