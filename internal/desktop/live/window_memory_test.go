package live

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	memorydesktop "github.com/sailry/sailry-harness/modules/memory/desktop"
)

// Publish a later Node snapshot on the Client's existing subscription. The
// transport's initial state also supplies its connection identity and stays fixed.
func publishMemoryTestSnapshot(t *testing.T, controller *client.Client, source *settingsPageTransport, snapshot protocol.Snapshot) {
	t.Helper()
	snapshot.Cursor++
	changed := make(chan struct{}, 1)
	unsubscribe := controller.OnChange(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer unsubscribe()
	source.report(snapshot)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for controller.Snapshot().Cursor < snapshot.Cursor {
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatal("the Client did not receive the memory fixture's snapshot")
		}
	}
}

func TestMemoryServicesReadAndOpenTheOwningNode(t *testing.T) {
	local, localSource, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	remote, source, snap := settingsPageFixture(t, protocol.NodeID{2}, false)
	role, otherRole := protocol.RoleID{1}, protocol.RoleID{3}
	projectID := protocol.ProjectID{2}
	bot, other, project := role.String(), otherRole.String(), projectID.String()
	snap.Roles = []protocol.RoleProfile{{ID: role, Name: "Remote Bot", Revision: 1}}
	snap.Projects = []protocol.Project{{ID: projectID, Name: "Atlas"}}
	rows := []protocol.MemorySummary{
		{ID: "shared", UpdatedAtMs: 99},
		{ID: "older", Bot: &bot, Project: &project, UpdatedAtMs: 2},
		{ID: "wrong-bot", Bot: &other, Project: &project, UpdatedAtMs: 20},
		{ID: "another-project", Bot: &bot, UpdatedAtMs: 17},
		{ID: "archived", Bot: &bot, Project: &project, UpdatedAtMs: 15, Archived: true},
		{ID: "newest", Title: "Build notes", Bot: &bot, Project: &project, UpdatedAtMs: 9, Revision: 2, Kind: "reference"},
	}
	source.mu.Lock()
	previous := source.handle
	source.handle = func(req protocol.Request) (link.Response, bool) {
		switch req.Command.Kind {
		case "read_memory_catalog":
			// Simulate an older host that returns entries outside the requested owners.
			return link.Response{Output: protocol.Output{Kind: "memory_catalog", Data: protocol.MemoryCatalog{Entries: slices.Clone(rows)}}}, true
		case "read_memory_entry":
			return link.Response{Output: protocol.Output{Kind: "memory_entry", Data: protocol.MemoryEntry{Summary: rows[5], Body: "Remote body"}}}, true
		}
		return previous(req)
	}
	source.mu.Unlock()
	publishMemoryTestSnapshot(t, remote, source, snap)
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(memorydesktop.Register))
	target := r.newBinding(remote)
	r.bindings = map[string]*Runtime{remote.Target().String(): target}
	h := &windowViewHost{runtime: r}
	api := h.services()
	f := view.MemoryFilter{Bot: &bot, Project: &project, Limit: 1}
	got, err := api.ReadMemories(t.Context(), remote.Target(), f)
	if err != nil || len(got) != 1 || got[0].ID != "newest" {
		t.Fatalf("bounded remote read %+v, %v", got, err)
	}
	f.Limit = 0
	got, err = api.ReadMemories(t.Context(), remote.Target(), f)
	if err != nil || len(got) != 2 || got[1].ID != "older" {
		t.Fatalf("complete count %+v, %v", got, err)
	}
	r.App.Navigate(shell.ConversationPage)
	if api.NewMemory(local.Target(), f) || r.App.Page != shell.ConversationPage {
		t.Fatal("a foreign Bot opened on the local Node")
	}
	if !api.NewMemory(remote.Target(), f) || r.App.Page != shell.SettingsPage ||
		r.App.Settings.Section != settings.Memory || r.App.Settings.ManagedNode != remote.Target().String() {
		t.Fatal("new entry opened on the wrong Node")
	}
	settle()
	if r.App.Settings.MemorySettings.Bot != bot || r.App.Settings.MemorySettings.Scope != project ||
		len(r.App.Settings.MemorySettings.Bots) != 1 || r.App.Settings.MemorySettings.Bots[0].Name != "Remote Bot" {
		t.Fatalf("wrong ownership choices %+v", r.App.Settings.MemorySettings)
	}
	f.Entry = "newest"
	if !api.OpenMemory(remote.Target(), f) {
		t.Fatal("could not open the remote memory")
	}
	settle()
	if localSource.count("read_memory_catalog") != 0 || localSource.count("read_memory_entry") != 0 || source.count("read_memory_entry") != 1 {
		t.Fatal("memory reads visited the wrong Node")
	}
	source.mu.Lock()
	defer source.mu.Unlock()
	var matched bool
	for _, req := range source.requests {
		switch req.Command.Kind {
		case "read_memory_catalog":
			p, _ := protocol.DataAs[protocol.CommandReadMemoryCatalogPayload](req.Command.Data)
			if p.Bot != nil && *p.Bot == bot && p.Project != nil && *p.Project == project {
				matched = true
			}
		case "read_memory_entry":
			p, _ := protocol.DataAs[protocol.CommandReadMemoryEntryPayload](req.Command.Data)
			if p.ID != f.Entry {
				t.Fatal("opened a different entry", p.ID)
			}
		}
	}
	if !matched {
		t.Fatal("catalog read did not carry both ownership filters")
	}
}

func TestMemorySettingsDiscardThePreviousUsersCatalogAndReceipts(t *testing.T) {
	local, source, snap := settingsPageFixture(t, protocol.NodeID{1}, true)
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(memorydesktop.Register))
	r.App.Navigate(shell.SettingsPage)
	r.App.Settings.Open(settings.Memory)
	r.syncSettingsPages()
	settle()
	st := r.memorySettings
	st.bot, st.query = "first-bot", "private"
	st.entries = []settings.MemoryEntryItem{{ID: "old-entry", Title: "First user's memory"}}
	st.pendingRequest = &protocol.Request{ID: protocol.NewRequestID()}
	first := snap.User.ID
	snap.User = &protocol.User{ID: protocol.UserID{99}}
	publishMemoryTestSnapshot(t, local, source, snap)
	r.syncSettingsPages()
	got := r.memorySettings
	if got == st || got.user == first || got.user != snap.User.ID || got.bot != "" || got.query != "" ||
		got.pendingRequest != nil || len(r.App.Settings.MemorySettings.Entries) != 0 {
		t.Fatal("switching user retained another user's catalog, filter or retry receipt")
	}
}

func TestMemoryBotFilterKeepsEveryMergeCandidate(t *testing.T) {
	local, source, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	mine, theirs := protocol.RoleID{1}.String(), protocol.RoleID{2}.String()
	rows := []protocol.MemorySummary{{ID: "mine", Bot: &mine}, {ID: "theirs", Bot: &theirs}, {ID: "shared"}}
	source.mu.Lock()
	previous := source.handle
	source.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "read_memory_catalog" {
			return previous(req)
		}
		// The Node filters by Bot as the request asks.
		p, _ := protocol.DataAs[protocol.CommandReadMemoryCatalogPayload](req.Command.Data)
		entries := slices.DeleteFunc(slices.Clone(rows), func(s protocol.MemorySummary) bool {
			return p.Bot != nil && (s.Bot == nil || *s.Bot != *p.Bot)
		})
		return link.Response{Output: protocol.Output{Kind: "memory_catalog", Data: protocol.MemoryCatalog{Entries: entries}}}, true
	}
	source.mu.Unlock()
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(memorydesktop.Register))
	r.App.Navigate(shell.SettingsPage)
	r.App.Settings.Open(settings.Memory)
	r.syncSettingsPages()
	settle()
	st := r.memorySettings
	st.bot = mine
	r.refreshMemoryCatalog()
	settle()
	if len(st.entries) != 1 || st.entries[0].ID != "mine" || len(st.allActive) != len(rows) {
		t.Fatalf("a Bot filter narrowed the merge candidates: list %+v, candidates %+v", st.entries, st.allActive)
	}
}
