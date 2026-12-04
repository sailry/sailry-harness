package botdesktop

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

func TestRegisterAndCatalog(t *testing.T) {
	var headerCalled, aboveCalled, decoratorCalled bool
	assembly := shell.Assemble(Register(
		WithAssociationNamespace("sailry-bot"),
		WithSidebarItemDecorator(func(_ *ui.Context, _ ContactView) SidebarBadge {
			decoratorCalled = true
			return SidebarBadge{WaitingCount: 1}
		}),
		WithHeaderActions(func(_ *ui.Context, _ SlotContext) {
			headerCalled = true
		}),
		WithAboveChatSlot(func(_ *ui.Context, _ SlotContext) {
			aboveCalled = true
		}),
	))

	if len(assembly.WorkspacePages) != 1 || assembly.WorkspacePages[0].Page != PageID {
		t.Fatalf("WorkspacePages = %+v, want [%s]", assembly.WorkspacePages, PageID)
	}
	if assembly.EnableProjects {
		t.Fatal("Bot module must not enable Projects")
	}

	catalog := i18n.New(assembly.Locales...)
	if got := catalog.In("en", "bot_page_title"); got != "Bots" {
		t.Fatalf("en bot_page_title = %q", got)
	}
	if got := catalog.In("zh-CN", "bot_page_title"); got != "Bot" {
		t.Fatalf("zh-CN bot_page_title = %q", got)
	}

	nodeID := protocol.NodeID{1}
	roleID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	snap := &protocol.Snapshot{
		Node: nodeID,
		Roles: []protocol.RoleProfile{
			{ID: roleID, Name: "Alpha", Description: "Helper bot"},
		},
		Teams: []protocol.TeamProfile{
			{ID: teamID, Name: "Ops Group", Members: []protocol.RoleID{roleID}, Lead: &roleID},
		},
	}

	var mountedSpec viewapi.ConversationSpec
	services := viewapi.Services{
		Node:      nodeID,
		Connected: func() bool { return true },
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
		MountConversation: func(spec viewapi.ConversationSpec) viewapi.Conversation {
			mountedSpec = spec
			return viewapi.Conversation{
				Render: func(*ui.Context) {},
				Close:  func() {},
			}
		},
	}

	ctx := viewapi.WithServices(context.Background(), services)
	binding := assembly.WorkspacePages[0].BindWindow(shell.WindowContext{
		Context: ctx,
		Visible: func() bool { return true },
	})
	defer binding.Close()

	binding.Sync()
	slots := binding.Slots()
	if slots.Navigation == nil || slots.Header == nil {
		t.Fatal("expected Navigation and Header slots")
	}

	// Verify mounting a Bot conversation wires the right association & permission.
	ctrl := newController(ctx, services, func() bool { return true }, defaultConfig(), nil)
	defer ctrl.close()
	ctrl.sync()
	if len(ctrl.contacts) != 2 {
		t.Fatalf("contacts len = %d, want 2", len(ctrl.contacts))
	}
	ct, ok := ctrl.selectedContact()
	if !ok {
		t.Fatal("expected first contact selected by default")
	}
	ctrl.mountConversation(ct)
	if mountedSpec.Association == nil || mountedSpec.Association.Namespace != bot.DefaultAssociationNamespace {
		t.Fatalf("mounted association = %+v", mountedSpec.Association)
	}
	if mountedSpec.ProjectMentions {
		t.Fatal("ProjectMentions should default to false for Sailry Work")
	}
	if mountedSpec.Permission == nil || mountedSpec.Permission() != protocol.PermissionSmart {
		t.Fatal("expected default smart permission on mounted conversation")
	}
	_ = headerCalled
	_ = aboveCalled
	_ = decoratorCalled
}

func TestRegisterReplacesPriorRegistration(t *testing.T) {
	assembly := shell.Assemble(
		Register(),
		Register(WithProjectMentions(true), WithAssociationNamespace("sailry-code")),
	)
	if len(assembly.WorkspacePages) != 1 || assembly.WorkspacePages[0].Page != PageID {
		t.Fatalf("WorkspacePages len = %d, want 1", len(assembly.WorkspacePages))
	}
	if len(assembly.Locales) != 1 {
		t.Fatalf("Locales len = %d, want 1", len(assembly.Locales))
	}
	catalog := i18n.New(assembly.Locales...)
	if got := catalog.In("en", "bot_page_title"); got != "Bots" {
		t.Fatalf("en bot_page_title = %q", got)
	}
}
