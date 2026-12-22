package botdesktop

import (
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A product can update its own data without another window sync. Conversely,
// publishing a new catalog must update even an already open inspector/profile.
func TestProductSlotProjections(t *testing.T) {
	node := protocol.NodeID{1}
	contact := ContactView{Node: node, Key: "role:a", Name: "Alpha", Kind: "bot"}
	connected := true
	snapshot := ui.NewSignal("initial")
	services := viewapi.Services{Node: node, Connected: func() bool { return connected }, Snapshot: func(id protocol.NodeID) (*protocol.Snapshot, bool) {
		return &protocol.Snapshot{Node: id, Roles: []protocol.RoleProfile{{Name: snapshot.Get()}}}, true
	}}
	data := ui.NewSignal(1)
	cfg := defaultConfig()
	var sidebar, overview, section, profile string
	read := func(ctx SlotContext) string {
		snap, _ := ctx.Services.Snapshot(ctx.Node)
		return ctx.Contact.Name + ":" + strconv.FormatBool(ctx.CanWrite) + ":" + strconv.Itoa(data.Get()) + ":" + snap.Roles[0].Name
	}
	WithSidebarItemDecorator(func(_ *ui.Context, ct ContactView) SidebarBadge {
		sidebar = ct.Name + ":" + strconv.Itoa(data.Get())
		return SidebarBadge{WaitingCount: data.Get()}
	})(&cfg)
	WithOverviewMeta(func(_ *ui.Context, ctx SlotContext) *OverviewMeta {
		overview = read(ctx)
		return &OverviewMeta{Badge: data.Get(), Active: ctx.CanWrite}
	})(&cfg)
	WithInspectorSections(func(_ *ui.Context, ctx SlotContext) []InspectorSection {
		label := read(ctx)
		return []InspectorSection{{ID: "tasks", Title: "Tasks", Order: 10, Render: func(*ui.Context, func()) {
			section = label
			ui.Text(label)
		}}}
	})(&cfg)
	WithProfileStats(func(_ *ui.Context, ctx SlotContext) []ProfileStat {
		profile = read(ctx)
		return []ProfileStat{{Key: "tasks", Label: "Tasks", Value: profile}}
	})(&cfg)
	ctrl := newController(t.Context(), services, func() bool { return true }, cfg, nil)
	t.Cleanup(ctrl.close)
	ctrl.contacts = []ContactView{contact}
	ctrl.contactByKey[contact.Key] = contact
	ctrl.showContactProfile(contact.Key)
	var badge int
	var active bool
	mounts := 0
	tt := uitest.Fast(func(c *ui.Context) {
		mounts++
		i18n.Bind(c, i18n.New(Locales))
		ui.Dynamic(func() { ctrl.sidebarSections(c) })
		ui.Dynamic(func() {
			o := ctrl.contactOverview(c, contact)
			badge, active = o.Badge, o.Active
		})
		mountOverviewBody(c, func() *viewapi.ConversationOverview { return ctrl.contactOverview(c, contact) })
		ctrl.renderContactProfile(c)
	}, 680, 720, "en")
	t.Cleanup(tt.Close)
	check := func(name string, count int, writable bool) {
		t.Helper()
		tt.Frame()
		want := name + ":" + strconv.FormatBool(writable) + ":" + strconv.Itoa(count) + ":" + snapshot.Peek()
		if mounts != 1 || sidebar != name+":"+strconv.Itoa(count) || overview != want || section != want || profile != want || badge != count || active != writable {
			t.Fatalf("want %q; sidebar=%q overview=%q section=%q profile=%q badge=%d active=%v mounts=%d", want, sidebar, overview, section, profile, badge, active, mounts)
		}
	}
	check("Alpha", 1, true)
	data.Set(3)
	check("Alpha", 3, true)
	snapshot.Set("updated")
	check("Alpha", 3, true)
	connected = false
	ctrl.contacts[0].Name = "Beta"
	ctrl.contactByKey[contact.Key] = ctrl.contacts[0]
	ctrl.publish()
	check("Beta", 3, false)
}
