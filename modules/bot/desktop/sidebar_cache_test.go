package botdesktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSidebarRowCacheLiveChanges(t *testing.T) {
	node := protocol.NodeID{1}
	contact := ContactView{Kind: "bot", Key: "role:one", Name: "One", Node: node}
	connected := true
	p := &controller{revision: ui.NewSignal(uint64(0)), cfg: defaultConfig(), contacts: []ContactView{contact}, selectedKey: contact.Key,
		services: viewapi.Services{Node: node, Connected: func() bool { return connected }}}
	var row shell.SidebarSectionRow
	cat := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.Dynamic(func() { row = p.sidebarSections(c)[0].Rows[0] })
	}, 320, 520, "en")
	t.Cleanup(tt.Close)
	before := row
	p.publish()
	tt.Frame()
	if !row.Selected || row.Collapsible || len(row.Children) != 0 || len(row.Menu) == 0 || &row.Menu[0] != &before.Menu[0] {
		t.Fatalf("expected a cached flat contact: %+v", row)
	}
	if row.LeadingKey == "" || row.LeadingKey != before.LeadingKey {
		t.Fatal("unchanged avatar lacks a stable key")
	}
	for _, update := range []func(*ContactView){
		func(ct *ContactView) { ct.Icon = "new-icon" },
		func(ct *ContactView) { ct.Unread = true },
		func(ct *ContactView) { ct.Replying = true },
		func(ct *ContactView) { ct.Kind, ct.MemberAvatars = "group", []string{"first", "second"} },
		func(ct *ContactView) { ct.MemberAvatars = []string{"second", "first"} },
	} {
		key := row.LeadingKey
		update(&p.contacts[0])
		p.publish()
		tt.Frame()
		if key == row.LeadingKey {
			t.Fatalf("avatar did not follow contact change: %+v", p.contacts[0])
		}
	}
	p.contacts[0] = contact
	p.contacts[0].Name = "Renamed"
	p.selectedKey = ""
	p.publish()
	tt.Frame()
	if row.Selected || row.Title != "Renamed" || before.Title != "One" {
		t.Fatal("name or selection was stale")
	}
	p.contacts[0].Pinned = true
	p.publish()
	tt.Frame()
	if row.Menu[0].Label != cat.In("en", "bot_contact_unpin") {
		t.Fatal("pin state lost")
	}
	tt.SetLocale("zh-CN")
	p.publish()
	tt.Frame()
	if row.Menu[0].Label != cat.In("zh-CN", "bot_contact_unpin") {
		t.Fatal("old locale menu")
	}
	p.contacts[0].Node = protocol.NodeID{2}
	p.publish()
	tt.Frame()
	if row.Key == before.Key {
		t.Fatal("row kept previous node identity")
	}
	connected = false
	p.publish()
	tt.Frame()
	if len(row.Menu) != 0 {
		t.Fatal("offline contact kept its menu")
	}
	p.resetCatalog()
	if len(p.sidebarCache) != 0 {
		t.Fatal("cache outlived catalog")
	}
}

func TestContactStatusKeys(t *testing.T) {
	var badge SidebarBadge
	cfg := defaultConfig()
	WithSidebarItemDecorator(func(*ui.Context, ContactView) SidebarBadge { return badge })(&cfg)
	p := &controller{revision: ui.NewSignal(uint64(0)), cfg: cfg, contacts: []ContactView{{Kind: "group", Key: "team", Name: "Team", Pinned: true}}}
	var section shell.SidebarSection
	cat := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.Dynamic(func() { section = p.sidebarSections(c)[0] })
	}, 320, 520, "en")
	defer tt.Close()
	refresh := func() string {
		p.publish()
		tt.Frame()
		return section.Rows[0].TrailingKey
	}
	pin, sort := section.Rows[0].TrailingKey, section.HeaderActionsKey
	empty := section.EmptyKey
	if pin == "" || sort == "" || empty == "" || refresh() != pin || section.HeaderActionsKey != sort || section.EmptyKey != empty {
		t.Fatal("pin, sort and empty state need stable keys")
	}
	badge.WaitingCount = 1
	waiting := refresh()
	badge.WaitingCount++
	more := refresh()
	if waiting == "" || waiting == pin || more == waiting {
		t.Fatal("status key missed a change in the waiting count")
	}
	badge.Failed = true
	failed := refresh()
	badge.WaitingCount++
	if failed == "" || failed == more || refresh() != failed {
		t.Fatal("failure status should hide the waiting count")
	}
	p.contacts[0].Pinned = false
	if refresh() == failed {
		t.Fatal("pin change ignored")
	}
	badge.Trailing = func(*ui.Context) { ui.Text("custom") }
	if refresh() != "" {
		t.Fatal("custom decoration must refresh with the provider")
	}
	uitest.CheckSignals(t, tt)
}
