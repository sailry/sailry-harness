package botdesktop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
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
	if len(ctrl.contacts) != 3 {
		t.Fatalf("contacts len = %d, want 3 (1 bot + 1 custom group + built-in default group)", len(ctrl.contacts))
	}
	// Default group must NOT be pinned ahead of bots when timestamps are equal.
	if ctrl.contacts[0].Kind != "bot" {
		t.Fatalf("contacts[0].Kind = %q, want bot (default group must not be pinned)", ctrl.contacts[0].Kind)
	}
	defGroup, ok := ctrl.contactByKey[bot.DefaultGroupContactKey]
	if !ok {
		t.Fatalf("expected built-in default group %q in catalog", bot.DefaultGroupContactKey)
	}
	if !defGroup.Builtin || defGroup.Kind != "group" || len(defGroup.Members) != len(snap.Roles) {
		t.Fatalf("default group = %+v, want Builtin=true Kind=group Members=%d", defGroup, len(snap.Roles))
	}
	if ready, _, _, _ := ctrl.contactReadiness(defGroup); !ready {
		t.Fatal("default group should be ready whenever roles exist")
	}
	if assoc, draft := ctrl.deskAssociation(defGroup); assoc == nil || assoc.ID != bot.DefaultGroupID || !draft.DefaultTeam {
		t.Fatalf("default group association=%+v draft=%+v", assoc, draft)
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
		Register(WithProjectMentions(true), WithAssociationNamespace("custom-product")),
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

func TestLocalePlaceholdersHaveNoBraces(t *testing.T) {
	cat := i18n.New(Locales)
	for _, lang := range []string{"en", "zh-CN"} {
		for _, tc := range []struct {
			key  string
			args []any
		}{
			{"bot_composer_placeholder_bot", []any{"name", "后端与数据工程师"}},
			{"bot_composer_placeholder_group", []any{"name", "研发群"}},
			{"bot_profile_kind_group", []any{"count", 3}},
			{"bot_contact_memory_updated", []any{"when", "2026-04-01 12:00"}},
			{"bot_channel_required_field", []any{"field", "App ID"}},
			{"bot_channel_delete_message", []any{"source", "Feishu"}},
		} {
			got := cat.In(lang, tc.key, tc.args...)
			if strings.ContainsAny(got, "{}") {
				t.Fatalf("locale %s key %s left literal braces: %q", lang, tc.key, got)
			}
		}
	}
}

func TestFormatBotTimestampNeverShowsEpoch0101(t *testing.T) {
	cat := i18n.New(Locales)
	var outZero, outTiny, outSec, outMs string
	now := time.Now()
	tt := ui.NewTester(func(c *ui.Context) {
		i18n.Bind(c, cat)
		outZero = formatBotTimestamp(c, 0)
		outTiny = formatBotTimestamp(c, 42) // e.g. CreationOrder must not format as 01/01
		outSec = formatBotTimestamp(c, now.Unix())
		outMs = formatBotTimestamp(c, now.UnixMilli())
	}, 400, 200)
	tt.Frame()
	if outZero != "" {
		t.Fatalf("zero timestamp = %q, want empty", outZero)
	}
	if outTiny != "" {
		t.Fatalf("tiny timestamp = %q, want empty (never 01/01)", outTiny)
	}
	want24 := now.Local().Format("15:04")
	if outSec != want24 {
		t.Fatalf("seconds timestamp = %q, want 24h %q", outSec, want24)
	}
	if outMs != want24 || strings.Contains(outMs, "AM") || strings.Contains(outMs, "PM") {
		t.Fatalf("ms timestamp = %q, want 24h %q without AM/PM", outMs, want24)
	}
	if got := normalizePreviewText("[#T-6](sailry-task://6) **Fix** `worktree`"); got != "#T-6 Fix worktree" {
		t.Fatalf("normalizePreviewText = %q, want %q", got, "#T-6 Fix worktree")
	}
}

func TestHeadlessBotEmptyCardAndGroupTabsAndChannelDialog(t *testing.T) {
	cat := i18n.New(Locales)
	nodeID := protocol.NodeID{1}
	roleID := protocol.NewRoleID()
	teamID := protocol.NewTeamID()
	providerID := protocol.NewProviderID()
	modelDisplay := "GPT-6.2 Astra"
	var mountedSpec viewapi.ConversationSpec
	snap := &protocol.Snapshot{
		Node: nodeID,
		Providers: []protocol.ConversationProvider{
			{
				ID:   providerID,
				Name: "OpenAI",
				Models: []protocol.ConversationModel{
					{ID: "gpt-6.2-astra", DisplayName: &modelDisplay},
				},
			},
		},
		Roles: []protocol.RoleProfile{
			{
				ID:          roleID,
				Name:        "Alpha",
				Description: "Helper bot",
				Model:       &protocol.RoleModel{Provider: providerID, Model: "gpt-6.2-astra"},
			},
		},
		Teams: []protocol.TeamProfile{
			{ID: teamID, Name: "Core Group", Members: []protocol.RoleID{roleID}, Lead: &roleID},
		},
	}
	services := viewapi.Services{
		Node:             nodeID,
		Connected:        func() bool { return true },
		Snapshot:         func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
		OpenRosterEditor: func(protocol.NodeID, string, string) bool { return true },
		MountConversation: func(spec viewapi.ConversationSpec) viewapi.Conversation {
			mountedSpec = spec
			return viewapi.Conversation{}
		},
	}
	cfg := defaultConfig()
	WithInspectorSections(func(_ *ui.Context, _ SlotContext) []InspectorSection {
		return []InspectorSection{
			{
				ID:    "tasks",
				Title: "Tasks",
				Tab:   true,
				Order: 10,
				Empty: true,
				Render: func(c *ui.Context, _ func()) {
					ui.Text(c.Key("tasks-body"), "Tasks Tab Body")
				},
			},
			{
				ID:        "projects",
				Title:     "Projects",
				Tab:       true,
				Order:     30,
				GroupOnly: true,
				Render: func(c *ui.Context, _ func()) {
					ui.Text(c.Key("proj-body"), "Projects Tab Body")
				},
			},
		}
	})(&cfg)
	WithOverviewMeta(func(_ *ui.Context, _ SlotContext) *OverviewMeta {
		return &OverviewMeta{EmptyLabel: "暂无任务"}
	})(&cfg)

	ctx := viewapi.WithServices(context.Background(), services)
	ctrl := newController(ctx, services, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ctrl.sync()

	// 1. 1-on-1 Bot empty card renders single centered empty state (no empty projects/IM clutter).
	botContact := ctrl.contactByKey["role:"+roleID.String()]
	tt := ui.NewTester(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ov := ctrl.contactOverview(c, botContact)
		ov.Render(c, nil)
	}, 600, 500)
	tt.Frame()
	if !tt.HasText("暂无任务") {
		t.Fatal("1-on-1 Bot empty card missing centered empty state text")
	}
	if !tt.HasText("GPT-6.2 Astra") {
		t.Fatalf("1-on-1 Bot card missing model display name beside title: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "External channel"); ok {
		t.Fatal("1-on-1 Bot card should consolidate flat add-IM button into overflow menu")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Bot settings"); ok {
		t.Fatal("1-on-1 Bot card should consolidate flat settings button into overflow menu")
	}
	if err := tt.Click(i18n.In("en", "more")); err != nil {
		t.Fatalf("click overflow menu button: %v (texts=%v)", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("External channel") {
		t.Fatalf("overflow menu missing Add IM channel: %v", tt.Texts())
	}
	if !tt.HasText("Bot settings") {
		t.Fatalf("overflow menu missing Bot settings: %v", tt.Texts())
	}
	ctrl.mountConversation(botContact)
	if !mountedSpec.HideModelControls {
		t.Fatal("Bot conversation should set HideModelControls=true")
	}
	if mountedSpec.HideNewSession || mountedSpec.HideHistory {
		t.Fatalf("Bot conversation should expose New Session and History header icon buttons: HideNewSession=%v HideHistory=%v", mountedSpec.HideNewSession, mountedSpec.HideHistory)
	}
	if tt.HasText("Projects Tab Body") || tt.HasText("External IM") {
		t.Fatal("1-on-1 Bot empty card should not show group-only Projects or empty External IM section")
	}

	// 2. Group card renders segmented tabs (Tasks | Members | Projects) and switches cleanly.
	groupContact := ctrl.contactByKey["team:"+teamID.String()]
	ttGroup := ui.NewTester(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ov := ctrl.contactOverview(c, groupContact)
		ov.Render(c, nil)
	}, 600, 500)
	ttGroup.Frame()
	if !ttGroup.HasText("Tasks") || !ttGroup.HasText("Members") || !ttGroup.HasText("Projects") {
		t.Fatal("Group card missing expected segmented tabs")
	}
	if !ttGroup.HasText("Tasks Tab Body") {
		t.Fatal("Group card should default to first ordered tab (Tasks)")
	}
	ttGroup.Click("Projects")
	ttGroup.Frame()
	if !ttGroup.HasText("Projects Tab Body") {
		t.Fatal("Group card failed to switch to Projects tab")
	}

	// 3. IM Channel Dialog renders visible field labels AND visible Save button text.
	opened := false
	ttDlg := ui.NewTester(func(c *ui.Context) {
		i18n.Bind(c, cat)
		if !opened {
			opened = true
			channelDialogOf(c).openNew(botContact.Key)
		}
		ctrl.renderChannelDialog(c)
	}, 900, 700)
	ttDlg.Frame()
	for _, want := range []string{"External channel", "Platform", "Name *", "App ID *", "App Secret *", "Save", "Cancel"} {
		if !ttDlg.HasText(want) {
			t.Fatalf("Channel dialog missing visible text %q", want)
		}
	}
}

func TestBotLinkSchemeNonInteractiveAvatarAndLayeredRegistration(t *testing.T) {
	var assembly shell.Assembly
	Register()(&assembly)
	Register(WithAssociationNamespace("custom-product"))(&assembly)

	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
	if handled, err := app.DispatchLink(nil, shell.LinkTarget{
		Route: shell.LinkRoute{Kind: shell.LinkScheme, Name: "sailry-bot"},
		URL:   "sailry-bot://role/fc399817-a0c9-41e5-8c84-4b95630c9159",
	}, shell.LinkActions{}); handled || err != nil {
		t.Fatalf("sailry-bot link should be non-clickable: handled=%v err=%v", handled, err)
	}

	decFn := app.LinkDecorationFor("sailry-bot")
	if decFn == nil {
		t.Fatal("sailry-bot link decoration not registered")
	}
	dec, ok := decFn(nil, protocol.NodeID{}, "sailry-bot://role/fc399817-a0c9-41e5-8c84-4b95630c9159")
	if !ok {
		t.Fatal("sailry-bot link decoration returned ok=false")
	}
	if !dec.NonInteractive {
		t.Fatal("sailry-bot link decoration must set NonInteractive=true")
	}
	if dec.Draw == nil {
		t.Fatal("sailry-bot link decoration must provide custom Bot avatar Draw")
	}
	if dec.Tooltip != "" || !dec.HideTooltip {
		t.Fatalf("unknown bot without description should hide tooltip, got Tooltip=%q HideTooltip=%v", dec.Tooltip, dec.HideTooltip)
	}

	// Verify router lookup attaches real Bot description when controller is active.
	roleID := protocol.NewRoleID()
	router := &botLinkRouter{}
	ctrl := &controller{
		contactByKey: map[string]ContactView{
			"role:" + roleID.String(): {
				Key:         "role:" + roleID.String(),
				Kind:        "bot",
				ID:          roleID.String(),
				Name:        "后端与数据工程师",
				Description: "设计稳健 API 与安全数据库迁移",
				Icon:        "bot-clover-emerald",
			},
		},
	}
	router.attach(ctrl)
	var a2 shell.Assembly
	router.register(&a2, 0)
	app2 := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, a2)
	dec2, ok := app2.LinkDecorationFor("sailry-bot")(nil, protocol.NodeID{}, "sailry-bot://role/"+roleID.String())
	if !ok || !dec2.NonInteractive || dec2.Draw == nil || dec2.HideTooltip || dec2.Tooltip != "设计稳健 API 与安全数据库迁移" {
		t.Fatalf("active bot decoration = %+v (ok=%v)", dec2, ok)
	}
}

func TestSidebarWaitingUsesDotOnly(t *testing.T) {
	cat := i18n.New(Locales)
	nodeID := protocol.NodeID{1}
	roleID := protocol.NewRoleID()
	snap := &protocol.Snapshot{
		Node: nodeID,
		Roles: []protocol.RoleProfile{
			{ID: roleID, Name: "Design Group", Description: "UI polish"},
		},
	}
	services := viewapi.Services{
		Node:      nodeID,
		Connected: func() bool { return true },
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
	}
	cfg := defaultConfig()
	WithSidebarItemDecorator(func(_ *ui.Context, _ ContactView) SidebarBadge {
		return SidebarBadge{WaitingCount: 2}
	})(&cfg)
	ctx := viewapi.WithServices(context.Background(), services)
	ctrl := newController(ctx, services, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ctrl.sync()

	tt := ui.NewTester(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ctrl.renderSidebar(c)
	}, 300, 400)
	tt.Frame()
	if !tt.HasText("Design Group") {
		t.Fatalf("sidebar missing contact name: %v", tt.Texts())
	}
	if !tt.HasText("2") {
		t.Fatalf("sidebar should render avatar corner badge '2' for WaitingCount=2: %v", tt.Texts())
	}

	// Single waiting item renders the localized waiting pill ("Wait" / "等你").
	cfgOne := defaultConfig()
	WithSidebarItemDecorator(func(_ *ui.Context, _ ContactView) SidebarBadge {
		return SidebarBadge{WaitingCount: 1}
	})(&cfgOne)
	ctrlOne := newController(ctx, services, func() bool { return true }, cfgOne, nil)
	defer ctrlOne.close()
	ctrlOne.sync()
	ttOne := ui.NewTester(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ctrlOne.renderSidebar(c)
	}, 300, 400)
	ttOne.SetLocale("zh-CN")
	ttOne.Frame()
	if !ttOne.HasText("等你") {
		t.Fatalf("sidebar should render localized waiting pill '等你' for WaitingCount=1: %v", ttOne.Texts())
	}
}

func TestStripInlineMarkdownHardened(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"[#T-6](sailry-task://6) **已完成**", "#T-6 已完成"},
		{"[[#T-6]](sailry-task://6) 处理完成", "[#T-6] 处理完成"},
		{"查看 [文档](https://example.com/a_(b)_c) 与 ![图](https://x/y.png)", "查看 文档 与 图"},
		{"# 标题\n保留 `a**b` 与 ~~删除线~~", "标题 保留 a**b 与 删除线"},
	}
	for _, tc := range cases {
		if got := normalizePreviewText(tc.in); got != tc.want {
			t.Errorf("normalizePreviewText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	askPreview := "```sailry-task-ask\n{\"item\":6,\"question\":\"选择方案？\",\"options\":[\"A\",\"B\"]}\n```"
	if got := normalizePreviewText(askPreview); got != "选择方案？" {
		t.Errorf("normalizePreviewText(askBlock) = %q, want %q", got, "选择方案？")
	}
}

func TestBotAskMarkdownBlockImmediateSend(t *testing.T) {
	cat := i18n.New(Locales)
	nodeID := protocol.NodeID{9}
	roleID := protocol.NewRoleID()
	roleKey := "role:" + roleID.String()
	snap := &protocol.Snapshot{
		Node:  nodeID,
		Roles: []protocol.RoleProfile{{ID: roleID, Name: "Coordinator"}},
	}
	var sent []string
	services := viewapi.Services{
		Node:      nodeID,
		Connected: func() bool { return true },
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
		MountConversation: func(spec viewapi.ConversationSpec) viewapi.Conversation {
			return viewapi.Conversation{
				SendMessage: func(req viewapi.SendMessageRequest) bool {
					sent = append(sent, req.Text)
					return true
				},
			}
		},
	}
	ctx := viewapi.WithServices(context.Background(), services)
	ctrl := newController(ctx, services, func() bool { return true }, defaultConfig(), nil)
	defer ctrl.close()
	ctrl.sync()
	ctrl.selectedKey = roleKey

	code := `{"question":"Choose deployment strategy?","options":["Canary (Recommended)","Blue/Green"]}`
	tt := ui.NewTester(func(c *ui.Context) {
		i18n.Bind(c, cat)
		if !renderBotAskMarkdownBlock(c, nodeID, code) {
			t.Fatal("renderBotAskMarkdownBlock returned false")
		}
	}, 520, 420)
	tt.SetLocale("en")
	tt.Frame()

	// Selecting Other reveals inline reply input.
	otherBtn, ok := tt.AccessByRole(ui.RoleButton, "Other")
	if !ok {
		t.Fatalf("missing Other option row in sailry-ask card: %v", tt.Texts())
	}
	tt.ClickAt(otherBtn.Bounds.X+otherBtn.Bounds.W/2, otherBtn.Bounds.Y+otherBtn.Bounds.H/2)
	tt.Frame()
	if _, hasInput := tt.Access("Enter your reply…"); !hasInput {
		t.Fatalf("selecting Other should reveal inline reply input: %v", tt.Texts())
	}

	// Selecting an option row does not send until Confirm is clicked.
	btn, ok := tt.AccessByRole(ui.RoleButton, "Canary (Recommended)")
	if !ok {
		t.Fatalf("missing primary option row in sailry-ask card: %v", tt.Texts())
	}
	tt.ClickAt(btn.Bounds.X+btn.Bounds.W/2, btn.Bounds.Y+btn.Bounds.H/2)
	tt.Frame()
	if len(sent) != 0 {
		t.Fatalf("selecting option row should not send before Confirm, got %q", sent)
	}
	confirmBtn, ok := tt.AccessByRole(ui.RoleButton, "Confirm")
	if !ok {
		t.Fatalf("missing Confirm button in sailry-ask card: %v", tt.Texts())
	}
	tt.ClickAt(confirmBtn.Bounds.X+confirmBtn.Bounds.W/2, confirmBtn.Bounds.Y+confirmBtn.Bounds.H/2)
	tt.Frame()
	if len(sent) != 1 || sent[0] != "Canary (Recommended)" {
		t.Fatalf("expected Confirm to send Canary (Recommended), got %q", sent)
	}
	// After confirmation, card switches to read-only resolved state with no option rows.
	if _, stillOpen := tt.AccessByRole(ui.RoleButton, "Blue/Green"); stillOpen {
		t.Fatal("expected sailry-ask card to hide option rows after confirmation")
	}
}

func TestOpenSessionClaimsBotAndGroupDesksOnly(t *testing.T) {
	nodeID := protocol.NodeID{7}
	botRole := protocol.RoleProfile{ID: protocol.NewRoleID(), Key: "assistant", Name: "General Assistant"}
	groupTeam := protocol.TeamProfile{ID: protocol.NewTeamID(), Key: "dev", Name: "Dev Group", Members: []protocol.RoleID{botRole.ID}}
	botSessionID := protocol.NewSessionID()
	groupSessionID := protocol.NewSessionID()
	projectID := protocol.NewProjectID()
	projectSessionID := protocol.NewSessionID()

	snap := &protocol.Snapshot{
		Roles: []protocol.RoleProfile{botRole},
		Teams: []protocol.TeamProfile{groupTeam},
		Sessions: []protocol.Session{
			{
				ID: botSessionID,
				Association: &protocol.ConversationAssociation{
					Namespace: bot.DefaultAssociationNamespace,
					Kind:      bot.BotDeskAssociation,
					ID:        botRole.ID.String(),
				},
				Roles: protocol.RoleSnapshot{Profiles: []protocol.RoleProfile{botRole}},
			},
			{
				ID: groupSessionID,
				Association: &protocol.ConversationAssociation{
					Namespace: bot.DefaultAssociationNamespace,
					Kind:      bot.SquadDeskAssociation,
					ID:        groupTeam.ID.String(),
				},
				Roles: protocol.RoleSnapshot{Team: &protocol.TeamReference{ID: groupTeam.ID}},
			},
			{
				ID:      projectSessionID,
				Project: &projectID,
			},
		},
	}

	var openedPages []string
	visible := false
	services := viewapi.Services{
		Node: nodeID,
		Snapshot: func(id protocol.NodeID) (*protocol.Snapshot, bool) {
			if id == nodeID {
				return snap, true
			}
			return nil, false
		},
		OpenPage: func(page string) {
			openedPages = append(openedPages, page)
		},
	}
	ctrl := newController(t.Context(), services, func() bool { return visible }, defaultConfig(), nil)
	defer ctrl.close()

	// 1. Bot DM session is claimed, switches to page:bot, and selects the Bot contact.
	if !ctrl.openSession(nodeID.String(), botSessionID.String()) {
		t.Fatal("openSession did not claim Bot desk session")
	}
	if ctrl.selectedKey != "role:"+botRole.ID.String() {
		t.Fatalf("selectedKey = %q, want %q", ctrl.selectedKey, "role:"+botRole.ID.String())
	}
	if len(openedPages) != 1 || openedPages[0] != string(PageID) {
		t.Fatalf("openedPages = %v, want [%s]", openedPages, PageID)
	}

	// 2. Group chat session (with empty node = local node) is claimed and selects the Group contact.
	if !ctrl.openSession("", groupSessionID.String()) {
		t.Fatal("openSession did not claim Group desk session")
	}
	if ctrl.selectedKey != "team:"+groupTeam.ID.String() {
		t.Fatalf("selectedKey = %q, want %q", ctrl.selectedKey, "team:"+groupTeam.ID.String())
	}

	// 3. Regular project session is NOT claimed, so it falls through to ConversationPage.
	if ctrl.openSession(nodeID.String(), projectSessionID.String()) {
		t.Fatal("openSession unexpectedly claimed a project session")
	}
}

func TestToggleContactPinnedSortsFirst(t *testing.T) {
	nodeID := protocol.NodeID{0x02}
	roleID := protocol.NewRoleID()
	snap := &protocol.Snapshot{
		Roles: []protocol.RoleProfile{
			{ID: roleID, Name: "Coder"},
		},
	}
	services := viewapi.Services{
		Node:      nodeID,
		Connected: func() bool { return true },
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
	}
	ctrl := newController(t.Context(), services, func() bool { return true }, defaultConfig(), nil)
	defer ctrl.close()
	ctrl.sync()
	if len(ctrl.contacts) != 2 || ctrl.contacts[0].Kind != "bot" {
		t.Fatalf("initial order = %+v, want bot before default group", ctrl.contacts)
	}

	// Pinning the default group moves it to the top.
	ctrl.toggleContactPinned(bot.DefaultGroupContactKey)
	if !ctrl.contacts[0].Pinned || ctrl.contacts[0].Key != bot.DefaultGroupContactKey {
		t.Fatalf("after pin contacts[0] = %+v, want pinned default group", ctrl.contacts[0])
	}

	// Unpinning restores normal sort order (bot before default group).
	ctrl.toggleContactPinned(bot.DefaultGroupContactKey)
	if ctrl.contacts[0].Pinned || ctrl.contacts[0].Kind != "bot" {
		t.Fatalf("after unpin contacts[0] = %+v, want unpinned bot first", ctrl.contacts[0])
	}
}
