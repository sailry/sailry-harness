package botdesktop

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

type previewFixture struct {
	*controller
	snap    protocol.Snapshot
	calls   int
	text    string
	failing bool
	offline bool
}

func (f *previewFixture) addContact(name string) {
	role := protocol.RoleProfile{ID: protocol.NewRoleID(), Name: name}
	f.snap.Roles = append(f.snap.Roles, role)
	f.snap.Sessions = append(f.snap.Sessions, protocol.Session{
		ID: protocol.NewSessionID(),
		Association: &protocol.ConversationAssociation{
			Namespace: bot.DefaultAssociationNamespace,
			Kind:      bot.BotDeskAssociation, ID: role.ID.String(),
		},
		Roles: protocol.RoleSnapshot{Profiles: []protocol.RoleProfile{role}},
	})
}

func newPreviewFixture(t testing.TB) *previewFixture {
	t.Helper()
	node := protocol.NodeID{1}
	f := &previewFixture{snap: protocol.Snapshot{Node: node}, text: "Hello"}
	f.addContact("Example")
	sv := viewapi.Services{
		Node:      node,
		Snapshot:  func(protocol.NodeID) (*protocol.Snapshot, bool) { return &f.snap, true },
		Connected: func() bool { return !f.offline },
		Async:     func(work func()) bool { work(); return true },
		Post:      func(apply func(*ui.Context)) bool { apply(nil); return true },
		PrepareOn: func(_ protocol.NodeID, c protocol.Command) (protocol.Request, error) {
			return protocol.Request{Command: c}, nil
		},
		ExecuteOn: func(_ context.Context, _ protocol.NodeID, req protocol.Request) (protocol.Output, error) {
			if req.Command.Kind != "read_activity" {
				return protocol.Output{}, nil
			}
			f.calls++
			if f.failing {
				return protocol.Output{}, errors.New("offline")
			}
			var previews []protocol.ActivityPreview
			for _, id := range req.Command.Data.(*protocol.CommandReadActivityPayload).Sessions {
				previews = append(previews, protocol.ActivityPreview{Session: id, Text: &f.text})
			}
			return protocol.Output{Kind: "activity", Data: previews}, nil
		},
	}
	f.controller = newController(t.Context(), sv, func() bool { return false }, defaultConfig(), nil)
	t.Cleanup(f.close)
	f.stateLoaded = true
	f.stateNode = node
	return f
}

func TestUnchangedSessionReusesActivityPreview(t *testing.T) {
	f := newPreviewFixture(t)
	for i := 0; i < 20; i++ {
		f.sync()
	}
	if f.calls != 1 {
		t.Errorf("20 syncs on unchanged, invisible bot page: got %d read_activity calls, want 1", f.calls)
	}
}

func TestSessionPreviewScope(t *testing.T) {
	f := newPreviewFixture(t)
	for range 500 {
		f.snap.Sessions[0].ID = protocol.NewSessionID()
		f.sync()
	}
	if len(f.sessionPreviews) != 1 {
		t.Fatalf("one session retained %d previews", len(f.sessionPreviews))
	}
	id := f.snap.Sessions[0].ID
	f.selectedNode = protocol.NodeID{2}
	f.snap.Node = f.selectedNode
	f.text = "Other node"
	f.sync()
	if got := f.sessionPreviews[id].text; got != f.text {
		t.Fatalf("same session ID reused text from another node: %q", got)
	}
	f.offline = true
	f.snap.Sessions[0].Archived = true
	f.sync()
	if len(f.sessionPreviews) != 0 || len(f.previewWanted) != 0 {
		t.Fatal("archived session retained its preview while offline")
	}
	f.offline = false
	f.snap.Sessions[0].Archived = false
	f.sync()
	f.snap.Roles = nil
	f.sync()
	if len(f.sessionPreviews) != 0 {
		t.Fatal("removed contact retained its preview")
	}
}

func TestSessionPreviewCapacity(t *testing.T) {
	f := newPreviewFixture(t)
	for i := range sessionPreviewLimit + 10 {
		f.addContact(fmt.Sprintf("Bot %04d", i))
	}
	// The selected contact sorts beyond the cap.
	f.selectedKey = "role:" + f.snap.Roles[0].ID.String()
	f.sync()
	first := f.calls
	f.sync()
	if len(f.sessionPreviews) != sessionPreviewLimit || first != f.calls || f.sessionPreviews[f.snap.Sessions[0].ID].text != f.text {
		t.Fatalf("unstable or unbounded cache: entries=%d first calls=%d total calls=%d", len(f.sessionPreviews), first, f.calls)
	}
}

func TestSessionPreviewRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newPreviewFixture(t)
		f.failing = true
		for range 200 {
			f.sync()
		}
		if f.calls != 1 {
			t.Fatalf("unchanged failure issued %d requests", f.calls)
		}
		time.Sleep(sessionPreviewRetry)
		f.sync()
		if f.calls != 2 {
			t.Fatal("failed preview did not retry after backoff")
		}
		f.snap.Sessions[0].Revision++
		f.sync()
		if f.calls != 3 {
			t.Fatal("new revision did not bypass backoff")
		}
		f.offline = true
		f.sync()
		f.offline, f.failing, f.text = false, false, ""
		f.sync()
		time.Sleep(sessionPreviewRetry)
		f.sync()
		if f.calls != 4 {
			t.Fatalf("reconnect or empty preview caching failed: got %d calls", f.calls)
		}
	})
}

func TestSessionPreviewLateResponse(t *testing.T) {
	f := newPreviewFixture(t)
	var posted []func(*ui.Context)
	f.services.Post = func(apply func(*ui.Context)) bool {
		posted = append(posted, apply)
		return true
	}
	id := f.snap.Sessions[0].ID
	f.sync()
	f.sync()
	f.snap.Sessions[0].Revision++
	f.text = "Updated"
	f.sync()
	f.selectedNode = protocol.NodeID{2}
	f.stateNode, f.snap.Node = f.selectedNode, f.selectedNode
	f.text = "Other node"
	f.sync()
	if len(posted) != 3 {
		t.Fatalf("got %d pending callbacks, want one per version and node", len(posted))
	}
	posted[2](nil)
	posted[1](nil)
	posted[0](nil)
	if got := f.sessionPreviews[id].text; got != f.text {
		t.Fatalf("stale preview overwrote current text: %q", got)
	}
	f.snap.Sessions[0].Revision++
	f.sync()
	if len(posted) != 4 {
		t.Fatalf("expected one pending callback before closing, got %d", len(posted)-3)
	}
	f.close()
	posted[3](nil)
	if f.previewRead != nil || len(f.sessionPreviews) != 0 {
		t.Fatal("late response retained after close")
	}
}

func TestSessionPreviewCancelsObsoleteRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newPreviewFixture(t)
		f.services.Async = func(work func()) bool { go work(); return true }
		var cancelled bool
		f.services.ExecuteOn = func(ctx context.Context, _ protocol.NodeID, _ protocol.Request) (protocol.Output, error) {
			<-ctx.Done()
			cancelled = true
			return protocol.Output{}, ctx.Err()
		}
		f.sync()
		synctest.Wait()
		f.snap.Sessions = nil
		f.sync()
		synctest.Wait()
		if !cancelled || f.previewRead != nil {
			t.Fatal("preview request outlived its session")
		}
	})
}

func TestSessionPreviewKeepsOnlyCurrentBatchMembers(t *testing.T) {
	f := newPreviewFixture(t)
	f.addContact("Second")
	f.addContact("Third")
	first, second := f.snap.Sessions[0].ID, f.snap.Sessions[1].ID
	f.snap.Sessions[1].Activity.Run = &protocol.ConversationRun{Turn: protocol.NewTurnID()}
	var posted func(*ui.Context)
	post := f.services.Post
	f.services.Post = func(apply func(*ui.Context)) bool {
		posted = apply
		return true
	}
	f.sync()
	f.snap.Sessions = f.snap.Sessions[:2]
	f.snap.Sessions[1].Activity.Run.Turn = protocol.NewTurnID()
	f.sync()
	if posted == nil || f.calls != 1 {
		t.Fatal("unchanged member should share the original pending batch")
	}
	posted(nil)
	if len(f.sessionPreviews) != 1 || f.sessionPreviews[first].text != f.text {
		t.Fatal("discarded a valid result or cached a removed or outdated session")
	}
	f.services.Post = post
	f.text = "Changed turn"
	f.sync()
	if f.calls != 2 || f.sessionPreviews[second].text != f.text || f.sessionPreviews[first].text != "Hello" {
		t.Fatal("only the changed turn should reload")
	}
}

// Measure only the preview cache hit path, excluding catalog construction.
func BenchmarkSessionPreviewHits(b *testing.B) {
	f := newPreviewFixture(b)
	for i := 1; i < 32; i++ {
		f.addContact(fmt.Sprintf("Bot %d", i))
	}
	for _, s := range f.snap.Sessions[:32] {
		for range 4 {
			s.ID = protocol.NewSessionID()
			f.snap.Sessions = append(f.snap.Sessions, s)
		}
	}
	for i := range f.snap.Sessions {
		f.snap.Sessions[i].Activity.Run = &protocol.ConversationRun{Turn: protocol.NewTurnID(), Status: protocol.ConversationStatusRunning}
	}
	f.sync()
	before := f.calls
	b.ReportAllocs()
	for b.Loop() {
		f.refreshSessionPreviews()
	}
	if len(f.sessionPreviews) != 160 || f.calls != before {
		b.Fatal("unchanged sessions were not cached")
	}
}
