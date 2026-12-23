package botdesktop

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// These tests mount a single overview body, independently of the host's
// header. Read the initial metadata once. Render owns the live bindings and
// must retain its disclosures as the underlying contributions change.
func mountOverviewBody(c *ui.Context, overview func() *viewapi.ConversationOverview) {
	ui.Untrack(overview).Render(c, nil)
}

func TestGroupOverviewHeader(t *testing.T) {
	ctrl := newController(t.Context(), viewapi.Services{}, func() bool { return true }, defaultConfig(), nil)
	defer ctrl.close()
	ct := ContactView{Key: "team:core", Name: "Core", Kind: "group", Node: protocol.NodeID{2}, Members: []MemberView{
		{Key: "a", Name: "Alpha"}, {Key: "b", Name: "Beta"}, {Key: "c", Name: "Gamma"},
	}}
	cat := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.BindAssembly(c, cat)
		ui.Dynamic(func() { ctrl.contactOverview(c, ct).Render(c, nil) })
	}, 280, 520, "zh-CN")
	t.Cleanup(tt.Close)
	find := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q: %q", label, tt.Texts())
		}
		return r
	}
	find("群组上下文")
	title, members, count, permission := find(ct.Name), find("群组成员"), find("3"), find(i18n.In("zh-CN", "composer_permission_smart"))
	if members.Y < title.Y+title.H+8 || members.Y != permission.Y || count.X <= members.X || count.X+count.W > permission.X || permission.X+permission.W > 280 {
		t.Fatalf("header title=%v members=%v count=%v permission=%v", title, members, count, permission)
	}
	ctrl.contactPermissions = map[string]protocol.Permission{ct.Key: protocol.PermissionAsk}
	ctrl.publish()
	tt.Frame()
	find(i18n.In("zh-CN", "composer_permission_ask"))
	defer uitest.CheckSignals(t, tt)
	find("Alpha")
	membersLabel := cat.In("zh-CN", "bot_card_tab_members") + " 3"
	if err := tt.Click(membersLabel); err != nil || tt.HasText("Alpha") {
		t.Fatalf("collapse members: %v, %v", err, tt.Texts())
	}
	tt.SetDark(true)
	if err := tt.Click(membersLabel); err != nil {
		t.Fatal(err)
	}
	find("Alpha")
}

func TestBotOverviewDisclosureScope(t *testing.T) {
	cfg := defaultConfig()
	WithInspectorChannels(true)(&cfg)
	ctrl := newController(t.Context(), viewapi.Services{}, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	cat := i18n.New(Locales)
	ct := ContactView{Key: "role:a", Name: "Alpha", Kind: "bot", Node: protocol.NodeID{1}, ModelName: "Model A"}
	contactKey := ui.NewSignal(ct.Key)
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.DynamicOn(contactKey.Get, func(key string) {
			ct.Key = key
			mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, ct) })
		})
	}, 280, 480, "en")
	if !tt.HasText("Bot context") || !tt.HasText("Model A") || tt.HasText("Session context") || tt.HasText("Members") {
		t.Fatalf("incorrect direct contact header: %v", tt.Texts())
	}
	empty := cat.In("en", "bot_channel_connect")
	if tt.HasText(empty) {
		t.Fatal("empty channels opened by default")
	}
	if err := tt.Click(cat.In("en", "bot_channel_add")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(empty) {
		t.Fatalf("channels did not open: %v", tt.Texts())
	}
	contactKey.Set("role:b")
	tt.Frame()
	if tt.HasText(empty) {
		t.Fatal("another contact inherited open channels")
	}
}

func TestGroupOverviewActionsAndPinnedSettings(t *testing.T) {
	node, team, lead := protocol.NodeID{1}, protocol.TeamID{2}, protocol.RoleID{3}
	ct := ContactView{Key: "team:" + team.String(), ID: team.String(), Name: "Core", Kind: "group", Node: node}
	for _, id := range []protocol.RoleID{lead, {4}, {5}} {
		ct.Members = append(ct.Members, MemberView{ID: id.String(), Key: "role:" + id.String(), Name: "Member " + id.String()})
	}
	var edits int
	services := viewapi.Services{Node: node, Connected: func() bool { return true }, OpenRosterEditor: func(n protocol.NodeID, kind, id string) bool {
		if n != node || kind != "group" || id != ct.ID {
			t.Fatalf("unexpected settings target %s %s %s", n, kind, id)
		}
		edits++
		return true
	}}
	cfg := defaultConfig()
	WithInspectorChannels(true)(&cfg)
	ctrl := newController(t.Context(), services, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ctrl.teamDetails = map[string]teamMeta{ct.Key: {Lead: &lead}}
	sctx := ctrl.slotContext(ct)
	var mention, profile string
	sctx.Mention = func(kind, id string) { mention = kind + ":" + id }
	sctx.OpenProfile = func(key string) { profile = key }
	cat := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverviewFor(c, sctx, viewapi.Conversation{}) })
	}, 310, 520, "en")
	t.Cleanup(tt.Close)
	var actions []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "Group settings" {
			actions = append(actions, a.Bounds)
		}
	}
	if len(actions) != 2 || actions[0].Y > 60 || actions[1].Y+actions[1].H != 520 || actions[1].X != 21 || actions[1].W != 268 {
		t.Fatalf("settings placements: %+v", actions)
	}
	for _, a := range actions {
		tt.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
		tt.Frame()
	}
	if edits != 2 {
		t.Fatalf("settings editor opened %d times", edits)
	}
	member, ok := tt.AccessByRole(ui.RoleButton, ct.Members[0].Name)
	role, found := tt.Find("Coordinator")
	if !ok || !found || member.Bounds.H != 44 || role.Y < member.Bounds.Y || role.X+role.W > 289.5 || !tt.HasText("Member") {
		t.Fatalf("member row=%v role=%v texts=%v", member.Bounds, role, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: member.Bounds.X + 18, Y: member.Bounds.Y + 20})
	if mention != ct.Members[0].Key || profile != "" {
		t.Fatalf("click: mention=%s profile=%s", mention, profile)
	}
	tt.RightClickAt(ui.Point{X: member.Bounds.X + 18, Y: member.Bounds.Y + 20})
	tt.Frame()
	if err := tt.ChooseMenuItem(cat.In("en", "bot_card_member_profile")); err != nil || profile != ct.Members[0].Key {
		t.Fatalf("profile=%q, err=%v", profile, err)
	}
	for _, size := range []struct{ window, footer float32 }{{930, 65}, {929, 54}} {
		tt.Resize(310, size.window)
		tt.Frame()
		found := false
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == "Group settings" && a.Bounds.Y+a.Bounds.H == size.window {
				found = a.Bounds.H == size.footer
			}
		}
		if !found {
			t.Fatalf("footer height did not update to %g at %g", size.footer, size.window)
		}
	}
	tt.Resize(310, 270)
	tt.Scroll(ui.Point{X: 140, Y: 140}, 0, 540)
	tt.Frame()
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "Group settings" && a.Bounds.Y+a.Bounds.H == 270 && a.Bounds.W == 268 {
			return
		}
	}
	t.Fatal("settings footer scrolled out of view")
}

func TestOverviewAppliesDefaultsToFirstSnapshot(t *testing.T) {
	cfg := defaultConfig()
	loaded := ui.NewSignal(false)
	WithInspectorSections(func(*ui.Context, SlotContext) []InspectorSection {
		return []InspectorSection{
			{ID: "projects", Title: "Projects", Empty: !loaded.Get(), Order: 30, Render: func(c *ui.Context, _ func()) { ui.Text("Project details") }},
			{ID: "feedback", Title: "Feedback", Empty: !loaded.Get(), Order: 60, Render: func(c *ui.Context, _ func()) { ui.Text("Feedback details") }},
		}
	})(&cfg)
	ctrl := newController(t.Context(), viewapi.Services{}, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ct := ContactView{Key: "role:reviewer", Kind: "bot", Name: "Reviewer"}
	tt := uitest.Fast(func(c *ui.Context) {
		mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, ct) })
	}, 310, 620, "en")
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	if tt.HasText("Project details") || tt.HasText("Feedback details") {
		t.Fatalf("empty groups expanded: %v", tt.Texts())
	}
	loaded.Set(true)
	tt.Frame()
	if !tt.HasText("Project details") || tt.HasText("Feedback details") {
		t.Fatalf("wrong defaults after loading data: %v", tt.Texts())
	}
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	loaded.Set(false)
	tt.Frame()
	loaded.Set(true)
	tt.Frame()
	if tt.HasText("Project details") {
		t.Fatal("new data overrode the user's fold")
	}
}

func TestInspectorRetainsIndependentSlots(t *testing.T) {
	cfg := defaultConfig()
	label, action := ui.NewSignal("First task"), ui.NewSignal("Open timeline")
	rowMounts, actionMounts, selected := 0, 0, ""
	WithInspectorSections(func(c *ui.Context, ctx SlotContext) []InspectorSection {
		task, title := label.Get(), action.Get()
		return []InspectorSection{{ID: "tasks", Title: "Tasks", Order: 10, BodyKey: task, ActionsKey: title,
			Actions: func(*ui.Context, func()) {
				actionMounts++
				ui.ButtonBase().Label(title).OnClick(func() { selected = title }).Children(func() { ui.Text(title) })
			}, Render: func(*ui.Context, func()) {
				rowMounts++
				ui.ButtonBase().Label(task).OnClick(func() { selected = task }).Children(func() { ui.Text(task) })
			},
		}}
	})(&cfg)
	ctrl := newController(t.Context(), viewapi.Services{}, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ct := ContactView{Kind: "bot", Key: "role:a", ID: "a", Name: "Ada", ModelName: "Primary"}
	ctrl.contactByKey[ct.Key] = ct
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, i18n.New(Locales))
		mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, ct) })
	}, 360, 790, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	press := func(name string) ui.Point {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("missing %s: %v", name, tt.Texts())
		}
		at := b.Bounds.Center()
		tt.Press(at, 0)
		tt.Frame()
		return at
	}
	at := press("Open timeline")
	before := len(tt.Remakes())
	for range 3 {
		ctrl.publish()
		tt.Frame()
	}
	for _, remake := range tt.Remakes()[before:] {
		if remake.Remade() {
			t.Errorf("equivalent delivery rebuilt an inspector slot: %+v", remake)
		}
	}
	if actionMounts != 1 || rowMounts != 1 {
		t.Errorf("identical notifications mounted action %d and row %d times", actionMounts, rowMounts)
	}
	label.Set("Second task")
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if selected != "Open timeline" || actionMounts != 1 || rowMounts != 2 || !tt.HasText("Second task") {
		t.Fatalf("row change interrupted action: %q mounts %d/%d texts %v", selected, actionMounts, rowMounts, tt.Texts())
	}
	at = press("Second task")
	action.Set("More actions")
	ct.ModelName = "Updated"
	ctrl.contactByKey[ct.Key] = ct
	ctrl.contactPermissions = map[string]protocol.Permission{ct.Key: protocol.PermissionAsk}
	ctrl.publish()
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if selected != "Second task" || rowMounts != 2 || !tt.HasText("Updated") || !tt.HasText("More actions") || !tt.HasText(i18n.In("en", "composer_permission_ask")) {
		t.Fatalf("metadata or action change interrupted row: %q mounts %d/%d texts %v", selected, actionMounts, rowMounts, tt.Texts())
	}
}

func TestInspectorUpdatesMemberWithoutInterruptingPeer(t *testing.T) {
	cfg := defaultConfig()
	ctrl := newController(t.Context(), viewapi.Services{}, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ct := ContactView{Node: protocol.NodeID{3}, Kind: "group", Key: "team:one", Name: "Core"}
	for _, name := range []string{"Alpha", "Bravo", "Charlie", "Delta"} {
		ct.Members = append(ct.Members, MemberView{ID: name, Name: name, Key: "role:" + name})
	}
	ctrl.contactByKey[ct.Key] = ct
	selected := ""
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, i18n.New(Locales))
		mountOverviewBody(c, func() *viewapi.ConversationOverview {
			ctx := ctrl.slotContext(ct)
			ctx.Mention = func(kind, id string) { selected = kind + ":" + id }
			return ctrl.contactOverviewFor(c, ctx, viewapi.Conversation{})
		})
	}, 380, 790, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	if err := tt.Click(i18n.In("en", "sidebar_sessions_more")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, "Alpha")
	if !ok || !tt.HasText("Delta") {
		t.Fatalf("missing group: %q", tt.Texts())
	}
	at := b.Bounds.Center()
	tt.Press(at, 0)
	ct.Members[3].Name = "Delta revised"
	ctrl.publish()
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if selected != "role:Alpha" || !tt.HasText("Delta revised") {
		t.Fatalf("lost expansion or mention: %q %q", selected, tt.Texts())
	}
}

func TestInspectorRegistersNewMemoryAndKeepsChannelAction(t *testing.T) {
	node := protocol.NodeID{1}
	cfg := defaultConfig()
	WithInspectorChannels(true)(&cfg)
	ctrl := newController(t.Context(), viewapi.Services{Node: node, Connected: func() bool { return true }}, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ct := ContactView{Node: node, Kind: "bot", Key: "role:one", Name: "Ada"}
	ctrl.contactByKey[ct.Key] = ct
	ctrl.channels = []bot.ChannelConfig{{ID: "one", Name: "Inbox", Driver: "feishu", TargetRecipient: ct.Key, Revision: 2, Enabled: true}}
	cat := i18n.New(Locales)
	state := &composer.OverviewState{}
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		o := ui.Untrack(func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, ct) })
		state.GroupButton(c)
		composer.OverviewPanel(c, state, &composer.Overview{BodyKey: o.BodyKey, CustomBody: o.Render})
	}, 380, 790, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v %v", label, err, tt.Texts())
		}
		tt.Frame()
	}
	click(i18n.In("en", "chat_assets_unfold_all"))
	ctrl.contactMemories = &contactMemoryRead{node: node, target: ct.Key, done: true, entries: []viewapi.MemorySummary{{ID: "m", Title: "Original"}}}
	ctrl.publish()
	tt.Frame()
	if !tt.HasText("Inbox") || !tt.HasText("Original") {
		t.Fatalf("new memory lost an expanded group: %v", tt.Texts())
	}
	click(i18n.In("en", "chat_assets_fold_all"))
	if tt.HasText("Inbox") || tt.HasText("Original") {
		t.Fatalf("new disclosures did not register: %v", tt.Texts())
	}
	click(i18n.In("en", "chat_assets_unfold_all"))
	row, ok := tt.AccessByRole(ui.RoleButton, "Inbox")
	if !ok {
		t.Fatalf("missing channel row: %v", tt.Texts())
	}
	at := row.Bounds.Center()
	tt.Press(at, 0)
	ctrl.contactMemories.entries[0].Title = "Revised"
	ctrl.channels[0].Revision = 3
	ctrl.publish()
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if !tt.HasText("Revised") || tt.HasText("Original") || !ctrl.channel.open || ctrl.channel.expectedRevision != 3 {
		t.Fatalf("stale memory or channel revision %d: %v", ctrl.channel.expectedRevision, tt.Texts())
	}
	ctrl.contactMemories = nil
	ctrl.publish()
	tt.Frame()
	if tt.HasText("Revised") || !tt.HasText("Inbox") {
		t.Fatalf("removing memory changed remaining groups: %v", tt.Texts())
	}
}

func TestInspectorBodyKeyUsesMountedOwner(t *testing.T) {
	ct := ContactView{Node: protocol.NodeID{1}, Key: "role:first", SessionID: protocol.SessionID{2}}
	current := protocol.SessionID{3}
	mounted := viewapi.Conversation{SelectedSession: func() protocol.SessionID { return current }}
	first := inspectorBodyKey(ct, mounted)
	ct.Name = "Renamed"
	ct.SessionID = protocol.SessionID{4}
	if first == "" || first != inspectorBodyKey(ct, mounted) {
		t.Fatal("catalog activity replaced a mounted inspector")
	}
	current = protocol.SessionID{}
	draft := inspectorBodyKey(ct, mounted)
	ct.Key = "role:second"
	second := inspectorBodyKey(ct, mounted)
	ct.Node = protocol.NodeID{2}
	if first == draft || draft == second || second == inspectorBodyKey(ct, mounted) {
		t.Fatal("the inspector shared state across sessions, contacts or nodes")
	}
}

func TestInspectorUnkeyedActionsAndManualFold(t *testing.T) {
	cfg := defaultConfig()
	status := ui.NewSignal("Pending")
	var clicked string
	WithOverviewMeta(func(*ui.Context, SlotContext) *OverviewMeta { return &OverviewMeta{EmptyLabel: "Waiting"} })(&cfg)
	WithInspectorSections(func(*ui.Context, SlotContext) []InspectorSection {
		name := status.Get()
		s := InspectorSection{ID: "manual", Title: "Jobs", Empty: name == "Pending", Render: func(*ui.Context, func()) { ui.Text(name) }}
		if !s.Empty {
			s.Actions = func(*ui.Context, func()) {
				ui.ButtonBase().Label("Current job").OnClick(func() { clicked = name }).Children(func() { ui.Text("Job") })
			}
		}
		return []InspectorSection{s}
	})(&cfg)
	ctrl := newController(t.Context(), viewapi.Services{}, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	tt := uitest.Fast(func(c *ui.Context) {
		mountOverviewBody(c, func() *viewapi.ConversationOverview {
			return ctrl.contactOverview(c, ContactView{Key: "role:x", Kind: "bot", Name: "Helper"})
		})
	}, 360, 640, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	if !tt.HasText("Waiting") {
		t.Fatal("empty label not visible")
	}
	for range 2 {
		if err := tt.Click("Jobs"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	status.Set("First")
	tt.Frame()
	status.Set("Second")
	tt.Frame()
	if tt.HasText("Second") || tt.HasText("Waiting") {
		t.Fatalf("new data reset the user fold or left an empty hint: %v", tt.Texts())
	}
	if err := tt.Click("Current job"); err != nil || clicked != "Second" {
		t.Fatalf("stale action %q: %v", clicked, err)
	}
	if err := tt.Click("Jobs"); err != nil || !tt.HasText("Second") {
		t.Fatalf("stale body %v: %v", tt.Texts(), err)
	}
}

func TestGroupOverviewConnectChannelDialog(t *testing.T) {
	node, team := protocol.NodeID{1}, protocol.TeamID{2}
	cfg := defaultConfig()
	WithInspectorChannels(true)(&cfg)
	ctrl := newController(t.Context(), viewapi.Services{Node: node, Connected: func() bool { return true }}, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ct := ContactView{Node: node, Key: "team:" + team.String(), ID: team.String(), Name: "Core", Kind: "group"}
	ctrl.contactByKey[ct.Key] = ct
	cat := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, ct) })
		ctrl.renderChannelDialog(c)
	}, 900, 820, "zh-CN")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for _, key := range []string{"bot_channel_add", "bot_channel_connect"} {
		if err := tt.Click(cat.In("zh-CN", key)); err != nil {
			t.Fatalf("%s: %v %q", key, err, tt.Texts())
		}
		tt.Frame()
	}
	if !ctrl.channel.open || ctrl.channel.targetRecipient != ct.Key || !tt.HasText(cat.In("zh-CN", "bot_channel_save")) {
		t.Fatalf("missing group channel editor: %q", tt.Texts())
	}
	if err := tt.Click(cat.In("zh-CN", "bot_channel_name") + " *"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Core")
	tt.Frame()
	before := len(tt.Remakes())
	for range 4 {
		ctrl.publish()
		ctrl.channel.changed()
		tt.Frame()
	}
	tt.SetDark(true)
	tt.Frame()
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && strings.Contains(r.At, "channel_dialog.go:") {
			t.Fatalf("channel form replaced: %+v", r)
		}
	}
	tt.Type(" team")
	tt.Frame()
	if ctrl.channel.name != "Core team" {
		t.Fatalf("channel draft lost focus or text: %q", ctrl.channel.name)
	}
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText(cat.In("en", "bot_channel_save")) || ctrl.channel.name != "Core team" {
		t.Fatal("locale change lost the draft or retained the old label")
	}
}

func TestInspectorKeepsPressedSlotAcrossLateSections(t *testing.T) {
	cfg := defaultConfig()
	node := protocol.NodeID{3}
	late := ui.NewSignal(false)
	mounts, selected := 0, 0
	WithInspectorSections(func(c *ui.Context, ctx SlotContext) []InspectorSection {
		sections := []InspectorSection{{ID: "tasks", Title: "Tasks", Order: 10, BodyKey: "tasks", Render: func(*ui.Context, func()) {
			mounts++
			ui.ButtonBase().Label("Check task").OnClick(func() { selected++ }).Children(func() { ui.Text("Check task") })
			for range 32 {
				ui.Row().Children(func() { ui.Text("Task"); ui.Text("Today"); ui.Text("Ready") })
			}
		}}}
		if late.Get() {
			sections = append(sections, InspectorSection{ID: "plugin", Title: "Plugin", Order: 15, BodyKey: "plugin", Render: func(*ui.Context, func()) { ui.Text("Plugin data") }})
		}
		return sections
	})(&cfg)
	ctrl := newController(t.Context(), viewapi.Services{Node: node}, func() bool { return true }, cfg, nil)
	defer ctrl.close()
	ct := ContactView{Key: "role:one", Kind: "bot", Name: "Ada", Node: node}
	ctrl.contactByKey[ct.Key] = ct
	state := &composer.OverviewState{}
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, i18n.New(Locales))
		o := ui.Untrack(func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, ct) })
		state.GroupButton(c)
		composer.OverviewPanel(c, state, &composer.Overview{BodyKey: o.BodyKey, CustomBody: o.Render})
	}, 410, 1600, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for i := range 8 {
		b, ok := tt.AccessByRole(ui.RoleButton, "Check task")
		if !ok {
			t.Fatal("missing task")
		}
		at := b.Bounds.Center()
		tt.Press(at, 0)
		if i%4 == 0 {
			ctrl.contactMemories = &contactMemoryRead{node: node, target: ct.Key, cancel: func() {}, done: true, entries: []viewapi.MemorySummary{{ID: "memo", Title: "Memo"}}}
		} else if i%4 == 2 {
			ctrl.contactMemories = nil
		}
		late.Set(i%4 == 1 || i%4 == 2)
		ctrl.publish()
		tt.Frame()
		tt.Release(at)
		tt.Frame()
		if mounts != 1 || selected != i+1 {
			t.Fatalf("step %d replaced sibling: %d mounts, %d presses", i, mounts, selected)
		}
		if tt.HasText("Memo") != (ctrl.contactMemories != nil) || tt.HasText("Plugin data") != late.Peek() {
			t.Fatalf("step %d missing section update", i)
		}
	}
}
