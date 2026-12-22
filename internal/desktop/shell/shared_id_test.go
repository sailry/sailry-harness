package shell

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestSidebarClickKeepsTheMountedHostUntilAnotherHostIsChosen(t *testing.T) {
	d := preview.Load()
	d.Projects, d.Unassigned = d.Projects[:2], nil
	local, remote := d.Projects[0].Conversations[0], d.Projects[1].Conversations[0]
	local.Node, remote.Node, remote.ID = "local", "remote", local.ID
	for _, p := range d.Projects {
		p.Conversations = p.Conversations[:1]
		p.Host = p.Conversations[0].Node
	}
	preview.LoadAll(local)
	a := NewLive(d)
	a.Sidebar.Selected = local.ID
	tt := uitest.Fast(a.View, 1280, 820, "en")
	defer tt.Close()
	still(tt)
	editor := a.DraftComposer(local.ID)
	if editor == nil || len(local.Turns) != 1000 {
		t.Fatal("long conversation was not mounted")
	}
	editor.Draft = "local draft"
	for _, cv := range []*viewmodel.Conversation{local, local, remote, remote, local} {
		previous, main := a.SelectedConversation(), a.mainPane
		tt.ClickAt(sidebarRow(t, tt, cv.Title).Bounds.Center())
		still(tt)
		if a.Sidebar.SelectedNode() != cv.Node || a.paneSession(session(cv.ID)) != cv || a.SelectedConversation() != cv {
			t.Fatalf("click on %q selected host %q", cv.Title, a.Sidebar.SelectedNode())
		}
		if (previous == cv) != (main == a.mainPane) {
			t.Fatalf("click %s -> %s retained main pane: %v", previous.Node, cv.Node, main == a.mainPane)
		}
		current := a.DraftComposer(cv.ID)
		if current == nil || current.Host != cv.Node || (current == editor) != (cv == local) {
			t.Fatalf("click on %q used another host's composer", cv.Title)
		}
	}
	if editor.Draft != "local draft" {
		t.Fatal("returning to the local conversation lost the draft")
	}
}

func TestSidebarSharedHostSplitClick(t *testing.T) {
	chat := func(id, host, title string) *viewmodel.Conversation {
		return &viewmodel.Conversation{Node: host, ID: id, Title: title, Turns: []conversation.Turn{{
			ID: "turn-" + title, User: title + " message", Reply: conversation.Reply{Status: conversation.Completed},
		}}}
	}
	local, remote, other := chat("shared", "local", "Local"), chat("shared", "remote", "Remote"), chat("other", "local", "Other")
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}, Projects: []*viewmodel.Project{
		{ID: "one", Host: "local", Name: "One", Conversations: []*viewmodel.Conversation{local, other}},
		{ID: "two", Host: "remote", Name: "Two", Conversations: []*viewmodel.Conversation{remote}},
	}})
	a.Sidebar.SelectOn(other.Node, other.ID)
	tt := uitest.Fast(a.View, 1680, 820, "en")
	defer tt.Close()
	still(tt)
	a.dropPane(a.context, session(other.ID), session(local.ID), local.Node, panes.Right)
	a.Notify()
	still(tt)
	neighbor := *a.panes.handle(session(other.ID))
	if !neighbor.Valid() || !tt.HasText("Local message") {
		t.Fatal("split did not mount both conversations")
	}
	for _, cv := range []*viewmodel.Conversation{remote, local} {
		tt.ClickAt(sidebarRow(t, tt, cv.Title).Bounds.Center())
		still(tt)
		if a.SelectedConversation() != cv || !tt.HasText(cv.Title+" message") || a.DraftComposerOn(cv.Node, cv.ID) == nil {
			t.Fatalf("pane still showed the previous host after selecting %q", cv.Title)
		}
		if !tt.HasText("Other message") || *a.panes.handle(session(other.ID)) != neighbor {
			t.Fatal("switching hosts replaced the neighboring pane")
		}
	}
	a.toggleEnlarged(a.context, session(local.ID))
	still(tt)
	a.Sidebar.Show(remote)
	a.Notify()
	still(tt)
	if !tt.HasText("Remote message") || a.SelectedConversation() != remote {
		t.Fatal("enlarged pane did not follow its selected host")
	}
}

func TestRestoredComposersKeepTheirNode(t *testing.T) {
	const id = "shared"
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}, Unassigned: []*viewmodel.Conversation{
		{Node: "a", ID: id}, {Node: "b", ID: id},
	}})
	a.Sidebar.SelectOn("b", id)
	b := a.Composer(id)
	b.Draft, b.Permission = "private", composer.FullAccess
	a.Sidebar.SelectOn("a", id)
	first := a.Composer(id)
	if first == b || first.Draft != "" || first.Permission == b.Permission || first.Host != "a" {
		t.Fatal("restored session inherited the other node's editor")
	}
	a.Sidebar.SelectOn("b", id)
	if a.DraftComposer(id) != b || b.Draft != "private" {
		t.Fatal("switching back lost the original draft")
	}
	a.Sidebar.SelectOn("", id)
	if a.Composer(id) != first {
		t.Fatal("ID-only selection did not follow the first listed row")
	}
	if dropped := a.PruneComposers(nil); len(dropped) != 1 || dropped[id] != first || a.DraftComposer(id) != nil || a.DraftComposerOn("b", id) != b {
		t.Fatalf("idle cleanup lost the typed draft or exposed a private key: %v", dropped)
	}
	first = a.ComposerOn("a", id)
	if a.DropComposerOn("b", id) != b || a.DraftComposerOn("b", id) != nil || a.DraftComposer(id) != first {
		t.Fatal("removing the first owner released its sibling")
	}
	b = a.ComposerOn("b", id)
	released := map[*composer.State]string{}
	a.PruneComposersOn(nil, func(key string, comp *composer.State) { released[comp] = key })
	if len(released) != 2 || released[first] != id || released[b] != id || a.DraftComposer(id) != nil {
		t.Fatalf("expected two independent releases under the same session ID: %v", released)
	}
}

func TestDraftAdoptionKeepsRestoredPeer(t *testing.T) {
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}, Unassigned: []*viewmodel.Conversation{
		{ID: "shared", Node: "peer"}, {ID: "draft/1", Node: "local"},
	}})
	peer := a.Composer("shared")
	peer.Draft = "peer draft"
	a.Sidebar.SelectOn("local", "draft/1")
	draft := a.Composer("draft/1")
	if draft != a.ComposerOn("peer", "draft/1") {
		t.Fatal("changing the target split a movable draft")
	}
	a.ReplaceConversationID("draft/1", "shared")
	if a.Composer("shared") != draft || a.DraftComposerOn("peer", "shared") != peer || peer.Draft != "peer draft" || a.DraftComposer("draft/1") != nil {
		t.Fatal("draft adoption overwrote the other node's restored editor")
	}
	unbound := a.Composer("later")
	if a.ComposerOn("local", "later") != unbound || unbound.Host != "local" || a.ComposerOn("peer", "later") == unbound {
		t.Fatal("the first explicit owner did not bind the unassigned editor")
	}
}

// A session pane chosen from one host's row shows that host's session from
// then on: clicked, dropped, focused away and back, shown beside another
// pane without the focus, and held while its host is away, though another
// host lists a session of the same ID first. A layout read back keeps IDs
// alone, so its panes find their sessions by ID as before.
func TestPanesKeepTheirRowsHost(t *testing.T) {
	alone := &viewmodel.Conversation{Node: "local", ID: "alone", Title: "Alone"}
	localShared := &viewmodel.Conversation{Node: "local", ID: "shared", Title: "Local shared"}
	remoteShared := &viewmodel.Conversation{Node: "remote", ID: "shared", Title: "Remote shared"}
	listed := func(list ...*viewmodel.Conversation) *viewmodel.Data {
		return &viewmodel.Data{Unassigned: list, Workspace: &viewmodel.Workspace{}}
	}
	a := NewLive(listed(alone, localShared, remoteShared))
	a.Sidebar.Selected = alone.ID
	shared := session("shared")
	titles := map[panes.Target]string{}
	tt := uitest.New(a.View, 1200, 820, 1, "en", opaque)
	t.Cleanup(tt.Close)
	settle := func() {
		a.Notify()
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		clear(titles)
		for _, m := range a.panes.Members(a.panes.Active) {
			titles[m] = a.paneTitle(a.context, m)
		}
	}
	focus := func(target panes.Target) { a.panes.handle(target).Focus(); settle() }
	settle()
	selected := func(cv *viewmodel.Conversation) bool {
		return a.Sidebar.Selected == cv.ID && a.Sidebar.SelectedNode() == cv.Node &&
			a.SelectedConversation() == cv && a.Sidebar.Current() == cv
	}

	// Click: a row selects its host's session, and the pane shows it.
	a.Sidebar.SelectOn(remoteShared.Node, remoteShared.ID)
	settle()
	if a.panes.Active != shared || a.paneSession(shared) != remoteShared || !selected(remoteShared) {
		t.Fatalf("the remote row's click shows %+v", a.paneSession(shared))
	}
	// The other host's row of the same ID is another choice.
	a.Sidebar.SelectOn(localShared.Node, localShared.ID)
	settle()
	if a.paneSession(shared) != localShared || !selected(localShared) {
		t.Fatalf("the local row's click shows %+v", a.paneSession(shared))
	}

	// Drop: the remote row dropped beside another pane, chosen from its own
	// local row, splits in the remote session.
	a.Sidebar.SelectOn(alone.Node, alone.ID)
	settle()
	a.dropPane(a.context, session(alone.ID), shared, remoteShared.Node, panes.Right)
	settle()
	if a.panes.Group(shared) < 0 || a.panes.Active != shared || a.paneSession(shared) != remoteShared || !selected(remoteShared) {
		t.Fatalf("the drop shows %+v, selected %q on %q", a.paneSession(shared), a.Sidebar.Selected, a.Sidebar.SelectedNode())
	}

	// Focus away: both panes show, the remote one without the focus.
	focus(session(alone.ID))
	if !selected(alone) || a.paneSession(shared) != remoteShared {
		t.Fatalf("after focusing %q: active=%+v selected=%q host=%q current=%p want=%p unfocused=%p want=%p", alone.ID, a.panes.Active, a.Sidebar.Selected, a.Sidebar.SelectedNode(), a.Sidebar.Current(), alone, a.paneSession(shared), remoteShared)
	}
	if titles[shared] != remoteShared.Title || titles[session(alone.ID)] != alone.Title {
		t.Fatalf("the split shows %v", titles)
	}

	// And back: by the pane itself, and by its ID alone as a tab or a
	// notification opens it.
	focus(shared)
	if !selected(remoteShared) {
		t.Fatalf("focus back selected %q on %q", a.Sidebar.Selected, a.Sidebar.SelectedNode())
	}
	focus(session(alone.ID))
	a.OpenConversation(shared.ID)
	settle()
	if a.panes.Active != shared || !selected(remoteShared) || a.paneSession(shared) != remoteShared {
		t.Fatalf("opening the ID selected %q on %q", a.Sidebar.Selected, a.Sidebar.SelectedNode())
	}

	// A pane's own drag carries no host and keeps the pane's.
	a.dropPane(a.context, session(alone.ID), shared, "", panes.Left)
	settle()
	if a.panes.Group(shared) < 0 || a.paneSession(shared) != remoteShared || !selected(remoteShared) {
		t.Fatalf("the pane's move shows %+v", a.paneSession(shared))
	}

	// Away: while the remote host does not list it, the pane is held for it
	// rather than given the local session of its ID, and it comes back.
	focus(session(alone.ID))
	a.ApplyData(listed(alone, localShared))
	settle()
	if a.panes.Group(shared) >= 0 || a.paneSession(shared) != nil {
		t.Fatalf("the away host's pane shows %+v", a.paneSession(shared))
	}
	a.ApplyData(listed(alone, localShared, remoteShared))
	settle()
	if a.panes.Group(shared) < 0 || a.paneSession(shared) != remoteShared || titles[shared] != remoteShared.Title {
		t.Fatalf("the returning host's pane shows %+v", a.paneSession(shared))
	}

	// A layout read back: its targets are IDs alone, and a new window finds
	// each pane's session by ID, the first of a shared one, as before.
	saved, err := json.Marshal(a.panes.Saved())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), remoteShared.Node) {
		t.Fatalf("the saved layout names a host: %s", saved)
	}
	var groups []*panes.Node
	if err := json.Unmarshal(saved, &groups); err != nil {
		t.Fatal(err)
	}
	restored := NewLive(listed(alone, localShared, remoteShared))
	restored.Sidebar.Selected = alone.ID
	restored.SetPrefs(Prefs{Panes: groups})
	if restored.panes.Group(shared) < 0 || restored.paneSession(shared) != localShared {
		t.Fatalf("the restored pane shows %+v", restored.paneSession(shared))
	}
	restored.focusPane(shared)
	if restored.Sidebar.SelectedNode() != "" || restored.SelectedConversation() != localShared {
		t.Fatal("a restored pane chose a host")
	}
}
