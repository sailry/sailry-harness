package botdesktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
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
