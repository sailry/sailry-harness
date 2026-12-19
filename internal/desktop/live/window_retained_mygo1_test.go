//go:build mygo1

package live

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWindowRetainedSessionInventory(t *testing.T) {
	app := shell.New(preview.Load())
	makeOwner := func(node protocol.NodeID) *Runtime {
		controller := client.New(link.NewLocal(node, node, nil))
		t.Cleanup(func() { _ = controller.Close() })
		return &Runtime{App: app, controller: controller, conversationSeen: map[protocol.SessionID]bool{}, draftsShown: map[string]bool{}}
	}
	r, peer := makeOwner(protocol.NodeID{1}), makeOwner(protocol.NodeID{2})
	r.bindings = map[string]*Runtime{peer.controller.Target().String(): peer}
	peer.parent = r
	id, parent := protocol.SessionID{3}, protocol.SessionID{4}
	cv := &viewmodel.Conversation{ID: id.String(), Turns: []conversation.Turn{{ID: "retained"}}}
	draft := &viewmodel.Conversation{ID: "draft/fixture"}
	peer.saveConversationPresentation(cv, conversationPresentation{generation: 1})
	shown := ui.NewSignal(true)
	localUpdates, peerUpdates, syncs := 0, 0, 0
	app.Hooks.MountWindow = r.mountWindow
	app.Hooks.BeforeFrame = func(*ui.Context) { syncs++ }
	tt := uitest.Fast(func(c *ui.Context) {
		app.View(c)
		app.BindSession(id.String(), func() { localUpdates++; r.trackSession(id.String(), nil) })
		ui.Show(shown, func() {
			app.BindSession(id.String(), func() { peerUpdates++; peer.trackSession(id.String(), cv); peer.trackSession(parent.String(), nil) })
			app.BindSession(draft.ID, func() { r.trackSession(draft.ID, draft) })
		})
	}, 1280, 820, "en")
	defer tt.Close()
	tt.Frame()
	before, local, remote := syncs, localUpdates, peerUpdates
	for range 20 {
		r.beginConversationFrame()
		peer.beginConversationFrame()
		r.collectMountedSessions()
		peer.finishConversationFrame()
		r.finishConversationFrame()
	}
	if !r.conversationSeen[id] || !peer.conversationSeen[id] || !peer.conversationSeen[parent] || !r.draftsShown[draft.ID] || len(cv.Turns) != 1 {
		t.Fatal("idle projection reclaimed a mounted session, dependency, presentation or draft")
	}
	for range 128 {
		peer.conversationChanged(parent)
	}
	tt.Frame()
	if syncs != before || localUpdates != local || peerUpdates != remote+1 {
		t.Fatalf("parent delivery leaked across slots: syncs=%d local=%d peer=%d", syncs-before, localUpdates-local, peerUpdates-remote)
	}
	peer.conversationChanged(id)
	tt.Frame()
	if syncs != before || localUpdates != local || peerUpdates != remote+2 {
		t.Fatal("same-ID feed crossed Node boundaries")
	}
	shown.Set(false)
	tt.Frame()
	r.collectMountedSessions()
	peer.finishConversationFrame()
	if !r.conversationSeen[id] || len(peer.conversationSeen) != 0 || len(peer.conversationPresentations) != 0 || len(cv.Turns) != 0 || len(r.draftsShown) != 0 {
		t.Fatal("branch cleanup retained another Node's resources or released its sibling")
	}
}

func TestWindowRetainedCommandDetail(t *testing.T) {
	id := protocol.SessionID{1}
	r := &Runtime{conversationSeen: map[protocol.SessionID]bool{id: true}}
	r.initCommands()
	key := commandDetailKey{}
	key.ref.Detail.Session = id
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	read := &commandDetailRead{cancel: cancel}
	r.commands.details = map[commandDetailKey]*commandDetailRead{key: read}
	left, right := ui.NewSignal(true), ui.NewSignal(true)
	tt := ui.NewTester(func() {
		for _, shown := range []*ui.Signal[bool]{left, right} {
			ui.Show(shown, func() {
				ui.Dynamic(func() {
					r.observeCommandDetail(key, read)
					if read.value.Output != nil {
						ui.Text(read.value.Output.Text)
					}
				})
			})
		}
	}, 640, 480)
	defer tt.Close()
	for range 10 {
		r.pruneCommandDetails()
	}
	read.value.Output = &conversation.Output{Text: "completed command"}
	read.publish()
	tt.Frame()
	if !tt.HasText("completed command") || read.consumers != 2 || ctx.Err() != nil {
		t.Fatal("async output did not reach both mounted rows")
	}
	left.Set(false)
	tt.Frame()
	r.pruneCommandDetails()
	if ctx.Err() != nil || read.consumers != 1 {
		t.Fatal("closing one row canceled the other")
	}
	right.Set(false)
	tt.Frame()
	if len(r.commands.details) != 0 || ctx.Err() == nil {
		t.Fatal("last row did not release command detail")
	}
}
