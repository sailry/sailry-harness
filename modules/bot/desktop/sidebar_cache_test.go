package botdesktop

import (
	"context"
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
	first, second := protocol.SessionID{1}, protocol.SessionID{2}
	start := int64(100)
	contact := ContactView{Key: "role:one", Name: "One", Node: node, SessionID: first, Sessions: []viewapi.Session{
		{ID: first, CreationOrder: 1, Revision: 1, Activity: protocol.ActivitySummary{Title: "One", Run: &protocol.ConversationRun{StartedMs: &start}}},
		{ID: second, CreationOrder: 2, Activity: protocol.ActivitySummary{Title: "Beta", Run: &protocol.ConversationRun{StartedMs: new(int64(50))}}},
	}, ArchivedSessions: []viewapi.Session{{ID: protocol.SessionID{3}, Archived: true, Activity: protocol.ActivitySummary{Title: "Archived"}}}}
	connected := true
	var renamed protocol.CommandRenameSessionPayload
	var target protocol.NodeID
	p := &controller{cfg: defaultConfig(), contacts: []ContactView{contact}, selectedKey: contact.Key,
		sessionPreviews: map[protocol.SessionID]sessionPreviewEntry{first: {text: "Zulu"}},
		services: viewapi.Services{Node: node, Connected: func() bool { return connected },
			Async: func(fn func()) bool { fn(); return true },
			PrepareOn: func(id protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
				target = id
				renamed = cmd.Data.(protocol.CommandRenameSessionPayload)
				return protocol.Request{}, nil
			},
			ExecuteOn: func(context.Context, protocol.NodeID, protocol.Request) (protocol.Output, error) {
				return protocol.Output{}, nil
			},
		},
	}
	var row shell.SidebarSectionRow
	cat := i18n.New(Locales)
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		row = p.sidebarSections(c)[0].Rows[0]
	}, 320, 520, "en")
	before := row
	tt.Frame()
	if &row.Children[0] != &before.Children[0] || &row.Menu[0] != &before.Menu[0] || row.Children[0].Title != "Zulu" || !row.Children[0].Selected {
		t.Fatalf("unchanged contact did not reuse its selected preview and menu: %+v", row)
	}
	start = 10
	tt.Frame()
	if row.Children[0].Title != "Beta" {
		t.Fatal("updated sort missed in-place timestamp change")
	}
	start = 100
	p.sidebarSort = 1
	tt.Frame()
	if row.Children[0].Title != "Beta" {
		t.Fatal("creation sort lost")
	}
	p.sidebarSort = 2
	p.sessionPreviews[first] = sessionPreviewEntry{text: "Alpha"}
	contact.Sessions[0].Activity.Run.Status = protocol.ConversationStatusRunning
	p.contacts[0].SessionID = second
	tt.Frame()
	if row.Children[0].Title != "Alpha" || !row.Children[0].Running || !row.Children[1].Selected || before.Children[0].Title != "Zulu" || before.Children[0].Running {
		t.Fatalf("preview, status, selection or old row changed incorrectly: %+v", row.Children)
	}
	contact.Sessions[0].Revision = 6
	tt.Frame()
	row.Children[0].OnRename("Updated")
	if target != node || renamed.Session != first || renamed.ExpectedRevision != 6 {
		t.Fatalf("rename target %v %+v", target, renamed)
	}
	p.contacts[0].Pinned = true
	tt.Frame()
	if row.Menu[0].Label != cat.In("en", "bot_contact_unpin") {
		t.Fatal("pin state lost")
	}
	tt.SetLocale("zh-CN")
	tt.Frame()
	if row.Menu[0].Label != cat.In("zh-CN", "bot_contact_unpin") {
		t.Fatal("old locale menu")
	}
	p.contacts[0].Node = protocol.NodeID{2}
	tt.Frame()
	row.Children[0].OnRename("Remote")
	if target != p.contacts[0].Node || row.Children[1].Selected || row.Key == before.Key {
		t.Fatal("row kept previous node identity")
	}
	connected = false
	p.sidebarArchived = true
	tt.Frame()
	if len(row.Menu) != 0 || len(row.Children) != 1 || row.Children[0].Title != "Archived" {
		t.Fatal("offline archive kept active rows or menu")
	}
	p.resetCatalog()
	if len(p.sidebarCache) != 0 {
		t.Fatal("cache outlived catalog")
	}
}
