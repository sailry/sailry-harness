package live

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A mount with Node set to a connected peer opens, lists and drafts that
// Node's sessions only; while the peer is away it is unavailable and never
// turns to the window's Node, and it resumes when the peer reconnects.
// Profile-scoped native module calls reach the peer through PrepareOn and
// ExecuteOn.
func TestMountedConversationOnPeerNode(t *testing.T) {
	localNode, peerNode := protocol.NodeID{1}, protocol.NodeID{2}
	localSession, peerSession := protocol.SessionID{0x11}, protocol.SessionID{0x22}
	association := protocol.ConversationAssociation{Namespace: "work", Kind: "bot", ID: "maya"}
	withSession := func(node protocol.NodeID, id protocol.SessionID) protocol.Snapshot {
		snap := protocol.DefaultSnapshot()
		snap.Node = node
		s := protocol.DefaultSession()
		s.ID, s.Revision, s.Association = id, 1, &association
		snap.Sessions = []protocol.Session{s}
		return snap
	}
	localSource := &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: withSession(localNode, localSession), updates: make(chan protocol.Update, 4)}}
	var called []protocol.NativeModuleCall
	peerSource := &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: withSession(peerNode, peerSession), updates: make(chan protocol.Update, 4)}}
	peerSource.respond = func(req protocol.Request) link.Response {
		if req.Command.Kind == protocol.CallNativeModule {
			if call, ok := detail[protocol.NativeModuleCall](req.Command.Data); ok {
				called = append(called, call)
				return link.Response{Output: protocol.Output{Kind: protocol.NativeModuleResultKind, Data: protocol.NativeModuleResult{Output: json.RawMessage(`{"tasks":2}`)}}}
			}
		}
		return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable}}
	}
	connectPeer := func() *client.Client {
		t.Helper()
		peer := client.New(link.NewLocal(peerNode, peerNode, peerSource))
		t.Cleanup(func() { _ = peer.Close() })
		if err := peer.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		return peer
	}
	var mount view.Conversation
	r, services, _ := newWindowServicesFixture(t, localSource, func(shell.WindowContext) shell.WindowBinding {
		return shell.WindowBinding{Render: func(c *ui.Context) {
			windowColumn(c, func() {
				windowRow(c, func() { mount.Header(c, "Maya") })
				mount.Render(c)
			})
		}}
	})
	r.bindings = map[string]*Runtime{peerNode.String(): r.newBinding(connectPeer())}

	if away := services.MountConversation(view.ConversationSpec{Node: protocol.NodeID{9}, Association: &association, Draft: &view.ConversationDraft{}}); away.Render != nil {
		t.Fatal("a mount on a Node that is not connected was made")
	}
	spec := view.ConversationSpec{Node: peerNode, Association: &association, Draft: &view.ConversationDraft{}, HideWelcomeShortcuts: true}
	mount = services.MountConversation(spec)
	if mount.Render == nil || mount.FocusSession == nil {
		t.Fatal("no mount on the connected peer")
	}
	defer mount.Close()
	r.App.Navigate(servicesTestPage)
	surface := mountFixtureWindow(t, r.App.View, 960, 600, "en", ui.TesterOptions{})
	surface.Frame()
	if got := mount.SelectedSession(); got != peerSession {
		t.Fatalf("the peer mount selected %v, want the peer's session %v", got, peerSession)
	}
	surface.Frame()
	if _, ok := surface.AccessByRole(ui.RoleTextField, i18n.In("en", "composer")); !ok {
		t.Errorf("the peer mount draws no composer: %v", surface.Texts())
	}
	if _, ok := surface.AccessByRole(ui.RoleButton, i18n.In("en", "chat_connection_history")); !ok {
		t.Error("the peer mount's header has no history control")
	}
	if mount.FocusSession(localSession) {
		t.Error("the peer mount focused the window Node's session")
	}
	if !mount.FocusSession(peerSession) {
		t.Error("the peer mount cannot focus the peer's session")
	}

	// The peer goes away: the mount is unavailable, not the local Node's.
	delete(r.bindings, peerNode.String())
	notifyWindow(r.App)
	surface.Frame()
	if _, ok := surface.AccessByRole(ui.RoleTextField, i18n.In("en", "composer")); ok {
		t.Error("a mount whose peer is away still draws a composer")
	}
	if mount.FocusSession(peerSession) || mount.FocusSession(localSession) {
		t.Error("a mount whose peer is away took a focus")
	}
	if mount.FillPrompt != nil && mount.FillPrompt("hello") {
		t.Error("a mount whose peer is away took an edit")
	}
	if mount.SelectedSession() == localSession {
		t.Error("the mount fell back to the window Node's session")
	}

	// The peer reconnects with a new client: the mount follows it.
	r.bindings[peerNode.String()] = r.newBinding(connectPeer())
	notifyWindow(r.App)
	surface.Frame()
	if !mount.FocusSession(peerSession) || mount.SelectedSession() != peerSession {
		t.Error("the mount did not resume on the reconnected peer")
	}

	// A draft of a peer mount runs on the peer.
	bound := r.bindings[peerNode.String()]
	drafting := &windowDockedConversation{runtime: bound, node: peerNode, spec: view.ConversationSpec{
		Association: &association, Draft: &view.ConversationDraft{}, Match: func(view.Session) bool { return false },
	}}
	defer drafting.close()
	if target := drafting.target(); target == nil || target != drafting.draft || target.Node != peerNode.String() || r.App.Composer(target.ID).Host != peerNode.String() {
		t.Fatalf("the peer mount's draft does not run on the peer: %+v", target)
	}
	if _, ok := r.pluginViews.drafts[drafting.draftID]; !ok {
		t.Error("the peer draft is not the window's")
	}

	// Profile-scoped native module calls on the peer.
	if snap, ok := services.Snapshot(peerNode); !ok || snap.Node != peerNode {
		t.Fatalf("Snapshot(peer) = %+v, %v", snap, ok)
	}
	call := protocol.NativeModuleCall{Module: "work/board", Action: "list", Scope: protocol.NativeModuleScopeProfile, Input: json.RawMessage(`{}`)}
	req, err := services.PrepareOn(peerNode, protocol.Command{Kind: protocol.CallNativeModule, Data: call})
	if err != nil || req.Target != peerNode {
		t.Fatalf("PrepareOn(peer, call_native_module) = %+v, %v", req, err)
	}
	out, err := services.ExecuteOn(t.Context(), peerNode, req)
	if err != nil || out.Kind != protocol.NativeModuleResultKind {
		t.Fatalf("ExecuteOn(peer, call_native_module) = %+v, %v", out, err)
	}
	if len(called) != 1 || called[0].Scope != protocol.NativeModuleScopeProfile || called[0].Module != "work/board" {
		t.Fatalf("the peer saw %+v", called)
	}
	if _, err := services.ExecuteOn(t.Context(), localNode, req); err == nil {
		t.Error("a request prepared for the peer ran on the window's Node")
	}

	// Rebinding on peer reconnect re-scopes active draft and clears cancelled pickers.
	reconnectedPeer := r.newBinding(connectPeer())
	r.bindings[peerNode.String()] = reconnectedPeer
	drafting.rebind()
	if drafting.runtime != reconnectedPeer {
		t.Fatal("rebind did not adopt reconnected peer runtime")
	}
	cancelledPick := false
	drafting.pickCancel = func() { cancelledPick = true }
	drafting.close()
	if !cancelledPick {
		t.Fatal("close did not cancel active picker")
	}
}
