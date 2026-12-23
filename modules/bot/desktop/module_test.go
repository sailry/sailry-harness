package botdesktop

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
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
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		outZero = formatBotTimestamp(c, 0)
		outTiny = formatBotTimestamp(c, 42) // e.g. CreationOrder must not format as 01/01
		outSec = formatBotTimestamp(c, now.Unix())
		outMs = formatBotTimestamp(c, now.UnixMilli())
	}, 400, 200)
	t.Cleanup(tt.Close)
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
	if got := kit.ConversationPreview("[#T-6](sailry-task://6) **Fix** `worktree`"); got != "#T-6 Fix worktree" {
		t.Fatalf("kit.ConversationPreview = %q, want %q", got, "#T-6 Fix worktree")
	}
}

func TestContactActionsOnlyInInspector(t *testing.T) {
	node, role, team := protocol.NodeID{2}, protocol.NewRoleID(), protocol.NewTeamID()
	snapshot := &protocol.Snapshot{
		Node: node, Roles: []protocol.RoleProfile{{ID: role, Name: strings.Repeat("Long bot name ", 20)}},
		Teams: []protocol.TeamProfile{{ID: team, Name: "Core", Members: []protocol.RoleID{role}, Lead: &role}},
	}
	connected := true
	var edited string
	services := viewapi.Services{
		Node: node, Connected: func() bool { return connected },
		Snapshot: func(protocol.NodeID) (*protocol.Snapshot, bool) { return snapshot, true },
		OpenRosterEditor: func(n protocol.NodeID, kind, id string) bool {
			if n != node {
				t.Fatalf("editor opened on wrong node %s", n)
			}
			edited = kind + ":" + id
			return true
		},
	}
	cfg := defaultConfig()
	WithInspectorChannels(true)(&cfg)
	ctrl := newController(t.Context(), services, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ctrl.sync()
	cat := i18n.New(Locales)
	var dialog *channelDialogState
	showInspector := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		ui.Dynamic(func() {
			ctrl.observe()
			if showInspector.Get() {
				contact, _ := ctrl.selectedContact()
				ctrl.contactOverview(c, contact).Render(c, nil)
			} else {
				ui.Row().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					slots := ctrl.slots()
					slots.Title(c)
					slots.Header(c)
				})
			}
		})
		dialog = &ctrl.channel
	}, 1024, 500)
	t.Cleanup(tt.Close)
	for _, item := range []struct{ key, label, editor string }{
		{"role:" + role.String(), "Bot settings", "bot:" + role.String()},
		{"team:" + team.String(), "Group settings", "group:" + team.String()},
	} {
		ctrl.selectContact(node, item.key)
		showInspector.Set(false)
		tt.Frame()
		for _, label := range []string{item.label, "External channel"} {
			if _, ok := tt.AccessByRole(ui.RoleButton, label); ok {
				t.Fatalf("duplicate header action %s", label)
			}
		}
		showInspector.Set(true)
		tt.Frame()
		if err := tt.Click(item.label); err != nil || edited != item.editor {
			t.Fatalf("edit %s: opened %s, err %v", item.key, edited, err)
		}
		action, ok := tt.AccessByRole(ui.RoleButton, "External channel")
		if !ok {
			t.Fatal("missing inspector channel button")
		}
		tt.ClickAt(ui.Point{X: action.Bounds.X + action.Bounds.W/2, Y: action.Bounds.Y + action.Bounds.H/2})
		if !dialog.open || dialog.targetRecipient != item.key {
			t.Fatalf("add channel for %s: target %q", item.key, dialog.targetRecipient)
		}
		dialog.close()
	}
	ctrl.selectContact(node, bot.DefaultGroupContactKey)
	connected = false
	ctrl.publish()
	tt.Resize(740, 480)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Group settings"); ok {
		t.Fatal("the built-in group offered editing")
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "External channel"); !ok || !b.Disabled {
		t.Fatalf("narrow offline channel action: %+v", b)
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
					ui.Text("Tasks Tab Body").Key("tasks-body")
				},
			},
			{
				ID:        "projects",
				Title:     "Projects",
				Tab:       true,
				Order:     30,
				GroupOnly: true,
				Render: func(c *ui.Context, _ func()) {
					ui.Text("Projects Tab Body").Key("proj-body")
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

	// A draft keeps its model and permission visible even with no task data.
	botContact := ctrl.contactByKey["role:"+roleID.String()]
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, botContact) })
	}, 600, 500)
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("暂无任务") || !tt.HasText(i18n.In("en", "composer_permission_smart")) {
		t.Fatalf("missing draft settings or task status: %v", tt.Texts())
	}
	if !tt.HasText("GPT-6.2 Astra") {
		t.Fatalf("Bot inspector missing model display name: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "more")); ok {
		t.Fatal("the inspector still duplicates header actions in an overflow menu")
	}
	checkHistory := func(session viewapi.Session) {
		t.Helper()
		writable := session.Association.Kind == bot.BotDeskAssociation
		history := mountedSpec.ReadOnlyHistory
		if writable {
			history = mountedSpec.WritableHistory
		}
		if mountedSpec.HideHistory || mountedSpec.HideNewSession || history == nil || (mountedSpec.WritableHistory != nil) != writable ||
			(mountedSpec.ReadOnlyHistory != nil) == writable || !mountedSpec.Match(session) || history(session) {
			t.Fatal("unexpected contact history policy")
		}
		session.Archived = true
		if mountedSpec.Match(session) || !history(session) {
			t.Fatal("archived conversation must only match explicit history")
		}
		assoc := *session.Association
		session.Association = &assoc
		assoc.Channel = &protocol.ExternalRef{}
		if history(session) {
			t.Fatal("external channel leaked into history")
		}
		assoc.Channel, assoc.ID = nil, "other"
		if history(session) {
			t.Fatal("another contact leaked into history")
		}
	}
	botSession := viewapi.Session{ID: protocol.NewSessionID(), Association: &protocol.ConversationAssociation{Namespace: bot.DefaultAssociationNamespace, Kind: bot.BotDeskAssociation, ID: roleID.String()}, Roles: protocol.RoleSnapshot{Profiles: snap.Roles}}
	ctrl.mountConversation(botContact)
	checkHistory(botSession)
	ctrl.mountPaneConversation("split", botContact, botSession.ID)
	checkHistory(botSession)
	if mountedSpec.HideModelControls {
		t.Fatal("Bot conversation should expose model controls (HideModelControls=false)")
	}
	if mountedSpec.HideNewSession || mountedSpec.HideHistory {
		t.Fatalf("Bot conversation should expose New Session and History header icon buttons: HideNewSession=%v HideHistory=%v", mountedSpec.HideNewSession, mountedSpec.HideHistory)
	}
	if tt.HasText("Projects Tab Body") {
		t.Fatal("1-on-1 Bot empty card should not show group-only Projects or empty External IM section")
	}

	// 2. Each section can collapse without replacing its siblings.
	groupContact := ctrl.contactByKey["team:"+teamID.String()]
	ctrl.mountConversation(groupContact)
	checkHistory(viewapi.Session{ID: protocol.NewSessionID(), Association: &protocol.ConversationAssociation{Namespace: bot.DefaultAssociationNamespace, Kind: bot.SquadDeskAssociation, ID: teamID.String()}, Roles: protocol.RoleSnapshot{Team: &protocol.TeamReference{ID: teamID}}})
	if !mountedSpec.HideModelControls {
		t.Fatal("Group conversation should keep HideModelControls=true")
	}
	ttGroup := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, groupContact) })
	}, 600, 500)
	t.Cleanup(ttGroup.Close)
	ttGroup.Frame()
	for _, want := range []string{"Tasks", "Members", "Projects", "Alpha", "Coordinator", "Projects Tab Body", "暂无任务"} {
		if !ttGroup.HasText(want) {
			t.Fatalf("missing %q in flat overview: %v", want, ttGroup.Texts())
		}
	}
	ttGroup.Click("Projects")
	ttGroup.Frame()
	ttGroup.Advance(time.Second)
	ttGroup.Frame()
	if ttGroup.HasText("Projects Tab Body") || !ttGroup.HasText("Alpha") {
		t.Fatalf("collapse affected another section: %v", ttGroup.Texts())
	}
	ttGroup.Click("Projects")
	ttGroup.Frame()
	ttGroup.Advance(time.Second)
	ttGroup.Frame()
	if !ttGroup.HasText("Projects Tab Body") {
		t.Fatal("project disclosure did not reopen")
	}

	// 3. IM Channel Dialog renders visible field labels AND visible Save button text.
	opened := false
	ttDlg := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		if !opened {
			opened = true
			ctrl.channel.openNew(botContact.Key)
		}
		ctrl.renderChannelDialog(c)
	}, 900, 700)
	t.Cleanup(ttDlg.Close)
	ttDlg.Frame()
	for _, want := range []string{"External channel", "Platform", "Name *", "App ID *", "App Secret *", "Save", "Cancel"} {
		if !ttDlg.HasText(want) {
			t.Fatalf("Channel dialog missing visible text %q", want)
		}
	}
}

func TestContactSpeakerAvatarIdentity(t *testing.T) {
	contact := ContactView{Key: "team:1", ID: "1", Kind: "group", MemberAvatars: []string{"A", "B", "C"}}
	p := &controller{contactByKey: map[string]ContactView{}}
	initial := p.contactSpeaker(nil, contact).AvatarKey
	updated := contact
	updated.SessionTitle = "Renamed"
	updated.MemberAvatars = []string{"A", "B", "C", "D"}
	p.contactByKey[updated.Key] = updated
	if initial == "" || p.contactSpeaker(nil, contact).AvatarKey != initial {
		t.Fatal("unchanged visible members invalidated the group avatar")
	}
	updated.MemberAvatars[1] = "E"
	if p.contactSpeaker(nil, contact).AvatarKey == initial {
		t.Fatal("the changed member kept the old avatar key")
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
	count := 1
	cfg := defaultConfig()
	WithSidebarItemDecorator(func(_ *ui.Context, _ ContactView) SidebarBadge {
		return SidebarBadge{WaitingCount: count}
	})(&cfg)
	ctx := viewapi.WithServices(context.Background(), services)
	ctrl := newController(ctx, services, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ctrl.sync()
	var description string
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		ctrl.renderSidebar(c)
		ui.Dynamic(func() {
			row := ctrl.sidebarSections(c)[0].Rows[0]
			description = row.Description
			if row.Trailing != nil {
				ui.Row().Key("workspace").Children(func() { row.Trailing(c) })
			}
		})
	}, 300, 400)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-CN")
	for _, n := range []int{1, 2, 123, 0} {
		count = n
		ctrl.publish()
		tt.Frame()
		if texts := tt.Texts(); !slices.Contains(texts, "Design Group") || slices.Contains(texts, "1") || slices.Contains(texts, "2") || slices.Contains(texts, "99+") || slices.Contains(texts, "等你") {
			t.Fatalf("unexpected sidebar text: %v", tt.Texts())
		}
		want := ""
		if n > 0 {
			want = "待处理 " + strconv.Itoa(n)
		}
		row, ok := tt.AccessByRole(ui.RoleButton, "Design Group")
		if !ok || row.Description != want || description != want {
			t.Fatalf("status descriptions %q and %q, want %q", row.Description, description, want)
		}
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
		if got := kit.ConversationPreview(tc.in); got != tc.want {
			t.Errorf("kit.ConversationPreview(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	askPreview := "```sailry-task-ask\n{\"item\":6,\"question\":\"选择方案？\",\"options\":[\"A\",\"B\"]}\n```"
	if got := kit.ConversationPreview(askPreview); got != "选择方案？" {
		t.Errorf("kit.ConversationPreview(askBlock) = %q, want %q", got, "选择方案？")
	}
}

func TestBotAskMarkdownBlockImmediateSend(t *testing.T) {
	cat := i18n.New(Locales)
	nodeID := protocol.NodeID{9}
	roleID := protocol.NewRoleID()
	roleKey := "role:" + roleID.String()
	sid := protocol.NewSessionID()
	role := protocol.RoleProfile{ID: roleID, Name: "Coordinator", Model: &protocol.RoleModel{Model: "provider/model"}}
	snap := &protocol.Snapshot{
		Node:  nodeID,
		Roles: []protocol.RoleProfile{role},
		Sessions: []protocol.Session{{
			ID: sid, Association: &protocol.ConversationAssociation{Namespace: bot.DefaultAssociationNamespace, Kind: bot.BotDeskAssociation, ID: roleID.String()},
			Roles: protocol.RoleSnapshot{Profiles: []protocol.RoleProfile{role}},
		}},
	}
	var render func(*ui.Context, string, string) bool
	var sent []string
	services := viewapi.Services{
		Node:      nodeID,
		Connected: func() bool { return true },
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
		MountConversation: func(spec viewapi.ConversationSpec) viewapi.Conversation {
			render = spec.MarkdownBlocks["sailry-ask"]
			return viewapi.Conversation{
				Render: func(*ui.Context) {}, Close: func() {},
				SelectedSession: func() protocol.SessionID { return sid },
				SendMessage: func(req viewapi.SendMessageRequest) bool {
					sent = append(sent, req.Text)
					if req.OnSettled == nil {
						t.Fatal("missing send settlement callback")
					}
					req.OnSettled(true)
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
	ctrl.mountConversation(ctrl.contactByKey[roleKey])

	code := `{"question":"Choose deployment strategy?","options":["Canary (Recommended)","Blue/Green"]}`
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		if render == nil || !render(c, sid.String(), code) {
			t.Fatal("renderBotAskMarkdownBlock returned false")
		}
	}, 520, 420)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()

	// Selecting Other reveals inline reply input.
	otherBtn, ok := tt.AccessByRole(ui.RoleButton, "Other")
	if !ok {
		t.Fatalf("missing Other option row in sailry-ask card: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: otherBtn.Bounds.X + otherBtn.Bounds.W/2, Y: otherBtn.Bounds.Y + otherBtn.Bounds.H/2})
	tt.Frame()
	if _, hasInput := tt.AccessNamed("Enter your reply"); !hasInput {
		t.Fatalf("selecting Other should reveal inline reply input: %v", tt.Texts())
	}

	field, found := tt.AccessByRole(ui.RoleTextField, "Enter your reply")
	if !found || field.Disabled {
		t.Fatalf("missing enabled input: %+v", field)
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + 10, Y: field.Bounds.Y + 10})
	tt.Type("Custom ")
	ctrl.publish()
	tt.Frame()
	tt.Type("reply")
	tt.Frame()
	field, found = tt.AccessByRole(ui.RoleTextField, "Enter your reply")
	if !found || !field.Focused || field.Value != "Custom reply" {
		t.Fatalf("refresh interrupted editing: %+v", field)
	}
	// Selecting an option row does not send until Confirm is clicked.
	btn, ok := tt.AccessByRole(ui.RoleButton, "Canary (Recommended)")
	if !ok {
		t.Fatalf("missing primary option row in sailry-ask card: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: btn.Bounds.X + btn.Bounds.W/2, Y: btn.Bounds.Y + btn.Bounds.H/2})
	tt.Frame()
	if len(sent) != 0 {
		t.Fatalf("selecting option row should not send before Confirm, got %q", sent)
	}
	confirmBtn, ok := tt.AccessByRole(ui.RoleButton, "Confirm")
	if !ok {
		t.Fatalf("missing Confirm button in sailry-ask card: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: confirmBtn.Bounds.X + confirmBtn.Bounds.W/2, Y: confirmBtn.Bounds.Y + confirmBtn.Bounds.H/2})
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

func TestBotSubviewDispatchesOnlyHandledLinks(t *testing.T) {
	node := protocol.NodeID{1}
	role := protocol.RoleProfile{ID: protocol.NewRoleID(), Name: "Architect"}
	snapshot := &protocol.Snapshot{Node: node, Roles: []protocol.RoleProfile{role}}
	ctx := viewapi.WithServices(t.Context(), viewapi.Services{
		Node:      node,
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snapshot, true },
		Connected: func() bool { return true },
	})
	const custom = "custom://example"
	asm := shell.Assemble(Register(), Register(WithDeepLinkHandler(func(_ SlotContext, url string) bool {
		return url == custom
	})))
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, asm)
	app.BindWindow(ctx)
	defer app.CloseWindowBindings()
	if !app.OpenPage(string(PageID)+"#"+custom) || app.Page != PageID {
		t.Fatal("custom handler did not receive the Bot subview")
	}
	app.SyncNativePages()
	if !app.OpenPage(string(PageID) + "#sailry-bot://role/" + role.ID.String()) {
		t.Fatal("known contact not handled")
	}
	for _, link := range []string{"custom://unknown", "sailry-bot://role/invalid", "sailry-bot://role/" + protocol.NewRoleID().String()} {
		if app.OpenPage(string(PageID) + "#" + link) {
			t.Errorf("unexpectedly handled %q", link)
		}
	}
}

func TestWithSidebarEmbedDefaultsAndSlotProjection(t *testing.T) {
	// Default standalone registration keeps HideRail false and no SidebarSections.
	standalone := shell.Assemble(Register())
	if len(standalone.WorkspacePages) != 1 {
		t.Fatalf("standalone WorkspacePages = %d, want 1", len(standalone.WorkspacePages))
	}
	if standalone.WorkspacePages[0].HideRail {
		t.Fatal("default Register() must keep HideRail == false")
	}

	nodeID := protocol.NodeID{0x09}
	roleID := protocol.NewRoleID()
	snap := &protocol.Snapshot{
		Roles: []protocol.RoleProfile{{ID: roleID, Name: "Architect"}},
	}
	var openedPages []string
	var extraCreated bool
	services := viewapi.Services{
		Node:      nodeID,
		Connected: func() bool { return true },
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
		OpenPage:  func(page string) { openedPages = append(openedPages, page) },
		OpenRosterEditor: func(protocol.NodeID, string, string) bool {
			return true
		},
	}
	winCtx := viewapi.WithServices(t.Context(), services)

	standaloneBinding := standalone.WorkspacePages[0].BindWindow(shell.WindowContext{
		Context: winCtx,
		Visible: func() bool { return true },
	})
	defer standaloneBinding.Close()
	if standaloneBinding.SidebarSections != nil {
		t.Fatal("default Register() must not contribute SidebarSections")
	}

	// Embedded mode hides the rail icon and contributes a collapsible Bots section with limit 5.
	embedded := shell.Assemble(Register(
		WithSidebarEmbed(5),
		WithCreateMenuItems(func(_ *ui.Context, _ SlotContext) []CreateMenuItem {
			return []CreateMenuItem{{
				Label:   "New Task",
				OnClick: func(SlotContext) { extraCreated = true },
			}}
		}),
	))
	page := embedded.WorkspacePages[0]
	if !page.HideRail {
		t.Fatal("WithSidebarEmbed(5) must set HideRail == true")
	}
	binding := page.BindWindow(shell.WindowContext{
		Context: winCtx,
		Visible: func() bool { return false },
	})
	defer binding.Close()
	if binding.SidebarSections == nil {
		t.Fatal("WithSidebarEmbed(5) must wire WindowBinding.SidebarSections")
	}
	binding.Sync()

	cat := i18n.New(Locales)
	var sections []shell.SidebarSection
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		ui.Dynamic(func() { sections = binding.SidebarSections(c) })
	}, 400, 300)
	t.Cleanup(tt.Close)
	tt.Frame()

	if len(sections) != 1 {
		t.Fatalf("len(sections) = %d, want 1", len(sections))
	}
	sec := sections[0]
	if sec.Key != "bots" || sec.Limit != 5 || !sec.AddInPlace {
		t.Fatalf("section = {Key:%q Limit:%d AddInPlace:%v}, want bots/5/true", sec.Key, sec.Limit, sec.AddInPlace)
	}
	if len(sec.AddMenu) != 4 {
		t.Fatalf("len(AddMenu) = %d, want 4 (new bot, new group, market, extra)", len(sec.AddMenu))
	}
	sec.AddMenu[3].Run()
	if !extraCreated {
		t.Fatal("extra create menu item did not run")
	}
	if len(sec.Rows) != 2 {
		t.Fatalf("len(Rows) = %d, want 2 (bot + default group)", len(sec.Rows))
	}
	if sec.Rows[0].Title != "Architect" {
		t.Fatalf("Rows[0].Title = %q, want Architect", sec.Rows[0].Title)
	}
	for _, row := range sec.Rows {
		if row.Collapsible || row.Add != nil || len(row.Children) != 0 {
			t.Fatalf("unexpected contact tree: %+v", row)
		}
	}
	// Clicking Open selects the contact.
	sec.Rows[1].Open()
	// Opening "Add external channel" from context menu navigates to page:bot.
	if len(sec.Rows[0].Menu) < 2 {
		t.Fatalf("Rows[0].Menu = %d items, want >= 2", len(sec.Rows[0].Menu))
	}
	openedPages = nil
	sec.Rows[0].Menu[1].Run()
	if len(openedPages) != 1 || openedPages[0] != string(PageID) {
		t.Fatalf("openedPages = %v, want [%s]", openedPages, PageID)
	}

	// Navigating to an embedded HideRail page inside shell.App keeps the shared sidebar active.
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, shell.Assemble(
		func(a *shell.Assembly) { a.EnableProjects = true },
		Register(WithSidebarEmbed(5)),
	))
	app.Navigate(PageID)
	if app.Page != PageID {
		t.Fatalf("app.Page = %q, want %q", app.Page, PageID)
	}
	// Trigger layout frame so nav updates SectionShown.
	ttShell := ui.NewTester(func() {
		c := ui.Current()
		app.View(c)
	}, 1280, 820)
	t.Cleanup(ttShell.Close)
	ttShell.Frame()
	if !app.Sidebar.SectionShown {
		t.Fatal("navigating to HideRail page:bot must keep shared conversation sidebar shown")
	}
}

func TestBotWorkspacePaneRegistrationAndMultiSessionSplit(t *testing.T) {
	nodeID := protocol.NodeID{0x04}
	roleID := protocol.NewRoleID()
	sess1 := protocol.NewSessionID()
	sess2 := protocol.NewSessionID()
	snap := &protocol.Snapshot{
		Node: nodeID,
		Roles: []protocol.RoleProfile{
			{ID: roleID, Name: "Coder Bot"},
		},
		Sessions: []protocol.Session{
			{ID: sess1, Activity: protocol.ActivitySummary{Title: "First Bot Thread"}, Association: &protocol.ConversationAssociation{Namespace: "sailry-bot", Kind: bot.BotDeskAssociation, ID: roleID.String()}},
			{ID: sess2, Activity: protocol.ActivitySummary{Title: "Second Bot Thread"}, Association: &protocol.ConversationAssociation{Namespace: "sailry-bot", Kind: bot.BotDeskAssociation, ID: roleID.String()}},
		},
	}

	var mentioned protocol.SessionID
	var mention func(string, string)
	var mountedScopes []string
	var closedCount int
	services := viewapi.Services{
		Node:      nodeID,
		Connected: func() bool { return true },
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
		MountConversation: func(spec viewapi.ConversationSpec) viewapi.Conversation {
			if spec.ResourcePanelScope != nil {
				mountedScopes = append(mountedScopes, spec.ResourcePanelScope())
			}
			var focused protocol.SessionID
			return viewapi.Conversation{
				Header: func(c *ui.Context, _ string) {
					spec.Overview(c)
					ui.Text("Overview " + focused.String())
				},
				InsertMention: func(kind, id string) bool {
					mentioned = focused
					return true
				},
				Render: func(c *ui.Context) {
					ui.Text("Bot Pane " + focused.String())
				},
				FocusSession: func(id protocol.SessionID) bool {
					focused = id
					return true
				},
				SelectedSession: func() protocol.SessionID { return focused },
				Close: func() {
					closedCount++
				},
			}
		},
	}

	asm := shell.Assemble(Register(WithAssociationNamespace("sailry-bot"), WithSidebarEmbed(5),
		WithInspectorSections(func(_ *ui.Context, ctx SlotContext) []InspectorSection {
			mention = ctx.Mention
			return nil
		})))
	asm.EnableProjects = true
	if !asm.HasWorkspacePane(PaneKind) {
		t.Fatal("expected botdesktop.Register to register WorkspacePane")
	}

	app := shell.NewWithAssembly(preview.Load(), asm)
	app.Preview = false
	app.BindWindow(viewapi.WithServices(context.Background(), services))
	defer app.CloseWindowBindings()

	contactKey := "role:" + roleID.String()
	paneID1 := encodeBotPaneID(nodeID, contactKey, sess1)
	paneID2 := encodeBotPaneID(nodeID, contactKey, sess2)
	pNode, pKey, pSess, ok := parseBotPaneID(paneID1)
	if !ok || pNode != nodeID || pKey != contactKey || pSess != sess1 {
		t.Fatalf("parseBotPaneID(%q) = (%v, %q, %v, %v)", paneID1, pNode, pKey, pSess, ok)
	}

	// Open two sessions of the SAME bot as workspace panes.
	app.OpenWorkspacePane(PaneKind, paneID1)
	tt := ui.NewTester(func() { c := ui.Current(); app.View(c) }, 1280, 800)
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if !tt.HasText("Overview " + sess1.String()) {
		t.Fatalf("first pane has no overview: %v", tt.Texts())
	}
	mentionFirst := mention
	app.OpenWorkspacePane(PaneKind, paneID2)
	app.Notify()
	tt.Frame()
	if !tt.HasText("Overview "+sess2.String()) || tt.HasText("Overview "+sess1.String()) {
		t.Fatalf("overview did not follow the displayed pane: %v", tt.Texts())
	}
	if mentionFirst == nil || mention == nil {
		t.Fatal("missing pane mention handler")
	}
	mentionFirst("role", roleID.String())
	if mentioned != sess1 {
		t.Fatal("first pane mention targeted the wrong session")
	}
	mention("role", roleID.String())
	if mentioned != sess2 {
		t.Fatal("second pane mention targeted the wrong session")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "External channel"); ok {
		t.Fatal("duplicate channel action in the split header")
	}

	app.CloseWorkspacePane(PaneKind, paneID1)
	if closedCount != 1 {
		t.Fatalf("CloseWorkspacePane closedCount = %d, want 1", closedCount)
	}
	if len(mountedScopes) != 2 || !strings.HasPrefix(mountedScopes[0], "bot-pane/") || !strings.HasPrefix(mountedScopes[1], "bot-pane/") {
		t.Fatalf("unexpected mountedScopes = %v", mountedScopes)
	}
}

func TestEmbeddedSidebarNavigatesOncePerContact(t *testing.T) {
	node := protocol.NodeID{1}
	alpha, bravo := protocol.NewRoleID(), protocol.NewRoleID()
	snap := &protocol.Snapshot{Node: node, Roles: []protocol.RoleProfile{{ID: alpha, Name: "Alpha"}, {ID: bravo, Name: "Bravo"}}}
	var wakes, opens, mounts int
	services := viewapi.Services{
		Node: node, Connected: func() bool { return true },
		Snapshot: func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
		Wake:     func() { wakes++ },
		OpenPage: func(string) { opens++ },
		MountConversation: func(spec viewapi.ConversationSpec) viewapi.Conversation {
			mounts++
			return viewapi.Conversation{
				Render: func(*ui.Context) { ui.Text("Chat " + spec.Association.ID) },
				Close:  func() {},
			}
		},
	}
	assembly := shell.Assemble(func(a *shell.Assembly) { a.EnableProjects = true }, Register(WithSidebarEmbed(5), WithOpenInspectorOnSelect(true)))
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
	app.BindWindow(viewapi.WithServices(t.Context(), services))
	defer app.CloseWindowBindings()
	app.Navigate(shell.ConversationPage)
	tt := uitest.Fast(app.View, 1280, 820, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for _, step := range []struct {
		name string
		id   protocol.RoleID
	}{
		{"Alpha", alpha}, {"Bravo", bravo}, {"Bravo", bravo}, {"Alpha", alpha},
	} {
		if err := tt.Click(step.name); err != nil {
			t.Fatalf("click %s: %v, texts %v", step.name, err, tt.Texts())
		}
		tt.Frame()
		tt.Frame()
		if app.Page != PageID || !tt.HasText("Chat "+step.id.String()) {
			t.Fatalf("wrong conversation after clicking %s: page %q, texts %v", step.name, app.Page, tt.Texts())
		}
	}
	if opens != 0 || wakes != 0 || mounts != 2 {
		t.Fatalf("extra navigation requests=%d, wakes=%d, mounts=%d", opens, wakes, mounts)
	}
}

func TestSidebarReselectKeepsConversationMounted(t *testing.T) {
	var wakes, opens, mounts, renders, resumes int
	services := viewapi.Services{
		Node:     protocol.NodeID{1},
		Wake:     func() { wakes++ },
		OpenPage: func(string) { opens++ },
		MountConversation: func(viewapi.ConversationSpec) viewapi.Conversation {
			mounts++
			return viewapi.Conversation{
				Render:             func(*ui.Context) { renders++; ui.Text("Conversation") },
				ResumeConversation: func() { resumes++ },
				Close:              func() {},
			}
		},
	}
	cfg := defaultConfig()
	WithSidebarEmbed(5)(&cfg)
	WithOpenInspectorOnSelect(true)(&cfg)
	ctrl := newController(t.Context(), services, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	id := protocol.NewRoleID().String()
	ct := ContactView{Key: "role:" + id, ID: id, Kind: "bot", Name: "Alpha", Node: services.Node}
	ctrl.contacts = []ContactView{ct}
	ctrl.contactByKey[ct.Key] = ct
	ctrl.selectedKey = ct.Key
	cat := i18n.New(Locales)
	var open func()
	draws := 0
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		ui.Dynamic(func() {
			open = ctrl.sidebarSections(c)[0].Rows[0].Open
			draws++
		})
		ctrl.render(c)
	}, 1100, 800)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	before := draws
	for range 4 {
		open()
		tt.Frame()
		if ctrl.pendingInspector.Peek() != "" {
			t.Fatal("inspector request was not consumed")
		}
	}
	if wakes != 0 || opens != 0 || draws != before || renders != 1 || mounts != 1 || resumes != 4 {
		t.Fatalf("wakes=%d opens=%d sidebar redraws=%d renders=%d mounts=%d resumes=%d", wakes, opens, draws-before, renders, mounts, resumes)
	}
}

func TestSidebarInspectorOptIn(t *testing.T) {
	ct := ContactView{Key: "role:alpha", Kind: "bot", Name: "Alpha", Node: protocol.NodeID{2}}
	for _, enabled := range []bool{false, true} {
		cfg := defaultConfig()
		if enabled {
			WithOpenInspectorOnSelect(true)(&cfg)
		}
		ctrl := newController(t.Context(), viewapi.Services{}, func() bool { return true }, cfg, nil)
		ctrl.contactByKey = map[string]ContactView{ct.Key: ct}
		ctrl.selectSidebarContact(ct)
		if key := ctrl.pendingInspector.Peek(); (key != "") != enabled || enabled && key != ctrl.panelScope() {
			t.Fatalf("unexpected overview for opt-in %t: %q", enabled, key)
		}
		ctrl.close()
	}
}

func TestContactInspectorUsesMountedSession(t *testing.T) {
	first, second := protocol.NewSessionID(), protocol.NewSessionID()
	model := "Current session model"
	ct := ContactView{
		Kind: "bot", Key: "role:a", Name: "Alpha", ModelName: "Bot default",
		Description: strings.Repeat("A longer bot description. ", 4),
		SessionID:   second,
		Sessions: []viewapi.Session{
			{ID: second, Activity: protocol.ActivitySummary{Title: "Most recent"}},
			{ID: first, Activity: protocol.ActivitySummary{Title: "Selected session"},
				Config: protocol.SessionConfig{Model: "session-model"},
				Roles: protocol.RoleSnapshot{Providers: []protocol.ConversationProvider{
					{Models: []protocol.ConversationModel{{ID: "session-model", DisplayName: &model}}},
				}},
			},
		},
	}
	ctrl := newController(t.Context(), viewapi.Services{}, func() bool { return true }, defaultConfig(), nil)
	defer ctrl.close()
	current := ui.NewSignal(first)
	mount := viewapi.Conversation{SelectedSession: current.Get}
	cat := i18n.New(Locales)
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, cat)
		mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverviewFor(c, ctrl.slotContext(ct), mount) })
	}, 320, 480)
	t.Cleanup(tt.Close)
	tt.Frame()
	if tt.HasText("Selected session") || !tt.HasText(model) || tt.HasText("Most recent") || tt.HasText("Bot default") {
		t.Fatalf("incorrect session model or title: %v", tt.Texts())
	}
	if tt.HasText(ct.Description) || tt.HasText("External channel") || tt.HasText(cat.In("en", "settings_skills")) {
		t.Fatalf("unexpected contact metadata or optional channel section: %v", tt.Texts())
	}
	current.Set(protocol.SessionID{})
	tt.Frame()
	if !tt.HasText("Bot default") || tt.HasText("Selected session") || tt.HasText(model) || tt.HasText("Most recent") {
		t.Fatalf("draft leaked the previous session: %v", tt.Texts())
	}
}

func TestContactHeaderKeepsPressWhenDisplayNameChanges(t *testing.T) {
	p := newController(t.Context(), viewapi.Services{}, func() bool { return true }, defaultConfig(), nil)
	defer p.close()
	ct := ContactView{Node: protocol.NodeID{2}, Key: "role:a", Kind: "bot", ID: "a", Name: "Alpha"}
	p.selectedKey = ct.Key
	p.contactByKey = map[string]ContactView{ct.Key: ct}
	mounts, clicks := 0, 0
	p.conversations[convKey{ct.Node, ct.Key}] = viewapi.Conversation{Header: func(*ui.Context, string) {
		mounts++
		ui.Button("History").OnClick(func() { clicks++ })
	}}
	slots := p.slots()
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Column().Children(func() { slots.Title(c); slots.Header(c) })
	}, 420, 240, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, "History")
	if !ok {
		t.Fatal("missing header")
	}
	at := b.Bounds.Center()
	tt.Press(at, 0)
	for range 8 {
		p.publish()
		tt.Frame()
	}
	ct.Name = "Renamed"
	p.contactByKey[ct.Key] = ct
	p.publish()
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if mounts != 1 || clicks != 1 || !tt.HasText("Renamed") {
		t.Fatalf("mounted %d, clicks %d, %v", mounts, clicks, tt.Texts())
	}
}

func TestStandaloneContactSidebarBindings(t *testing.T) {
	node := protocol.NodeID{1}
	ctrl := newController(t.Context(), viewapi.Services{Node: node, Connected: func() bool { return true }}, func() bool { return true }, defaultConfig(), nil)
	defer ctrl.close()
	for i := range 24 {
		name := "Bot " + strconv.Itoa(i)
		ctrl.contacts = append(ctrl.contacts, ContactView{Node: node, Key: name, Name: name, Kind: "bot", Description: "Ready"})
	}
	cat := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) { i18n.Bind(c, cat); ctrl.renderSidebar(c) }, 360, 600, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	before := len(tt.Remakes())
	for i := range 5 {
		ctrl.contacts[0].SessionFP = strconv.Itoa(i)
		ctrl.publish()
		tt.Frame()
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && strings.Contains(r.At, "sidebar.go:") {
			t.Fatalf("rebuilt sidebar for history: %+v", r)
		}
	}
	ctrl.contacts[0].Description = "Changed"
	ctrl.publish()
	tt.Frame()
	if !tt.HasText("Changed") || !tt.HasText("Bot 1") {
		t.Fatalf("stale rows: %q", tt.Texts())
	}
	if err := tt.Click(cat.In("en", "bot_search_placeholder")); err != nil {
		t.Fatal(err)
	}
	tt.Type("Changed")
	tt.Frame()
	if tt.HasText("Bot 1") || !tt.HasText("Bot 0") {
		t.Fatal("filter did not update rows")
	}
	tt.SetLocale("zh-CN")
	tt.Frame()
	if err := tt.Click(cat.In("zh-CN", "bot_filter_clear")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Bot 1") {
		t.Fatal("clear did not restore rows")
	}
}
