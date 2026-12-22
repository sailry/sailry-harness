package live

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

func TestAttachmentThumbnailSurvivesTabSwitch(t *testing.T) {
	a, b := protocol.SessionID{1}, protocol.SessionID{2}
	node := protocol.DefaultSnapshot()
	node.Node = protocol.NodeID{3}
	worktree := protocol.WorktreeID{4}
	node.Worktrees = []protocol.Worktree{{ID: worktree, Path: t.TempDir()}}
	png := cardPNG(t, 120, 60)
	digest := fmt.Sprintf("%x", blake3.Sum256(png))
	image := protocol.Attachment{ID: protocol.AttachmentID{1}, Spec: protocol.AttachmentSpec{Worktree: worktree, Name: "picture.png", MediaType: "image/png", Size: uint64(len(png)), Revision: digest}}
	conversations := map[protocol.SessionID]protocol.ConversationSnapshot{}
	for _, id := range []protocol.SessionID{a, b} {
		s := protocol.DefaultSession()
		s.ID, s.Revision, s.Worktree = id, 1, worktree
		node.Sessions = append(node.Sessions, s)
		snap := protocol.DefaultConversationSnapshot()
		snap.Node, snap.Sequence, snap.Page = node.Node, 10, cacheTestPage(id, 1, id.String())
		snap.Page.Runs[0].Worktree = worktree
		snap.Page.Entries[0].Parts = append(snap.Page.Entries[0].Parts, protocol.ConversationPart{Kind: "attachment", Data: image})
		conversations[id] = snap
	}
	transport := &desktopHistoryTransport{png: png, liveWorkspaceBenchmarkTransport: liveWorkspaceBenchmarkTransport{conversationTestTransport: conversationTestTransport{snapshot: node}, conversations: conversations}}
	var reads atomic.Int32
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "download_attachment" {
			return link.Response{}, false
		}
		n := reads.Add(1)
		return link.Response{Output: protocol.Output{Kind: "attachment_download", Data: protocol.AttachmentDownload{Stream: protocol.StreamID{byte(n)}, Attachment: image, Thumbnail: &protocol.ThumbnailTransfer{Size: uint64(len(png)), Revision: digest}}}}, true
	}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	r, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	app := r.App
	app.Effects = false
	prefs := app.Prefs()
	prefs.NavOpen, prefs.PanelOpen, prefs.OverviewHidden = false, false, true
	app.SetPrefs(prefs)
	tt := uitest.Fast(app.View, 1120, 700, "en")
	defer tt.Close()
	open := func(id protocol.SessionID) *ui.Bitmap {
		t.Helper()
		app.OpenConversation(id.String())
		app.Notify()
		key := attachmentKey(id.String(), image.ID.String())
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
			tt.Advance(time.Second / 60)
			tt.Frame()
			if cache := r.attachments.imageSessions[id.String()]; cache != nil && cache.images[key] != nil {
				return cache.images[key].bitmap
			}
		}
		t.Fatalf("thumbnail did not settle for %s, reads=%d", id, reads.Load())
		return nil
	}
	first := open(a)
	second := open(b)
	if first == second || reads.Load() != 2 || r.attachments.imageSessions[a.String()] != nil {
		t.Fatalf("session ownership not isolated: reads=%d", reads.Load())
	}
	for range 3 {
		if open(a) != first || open(b) != second || reads.Load() != 2 {
			t.Fatalf("switching back reloaded an unchanged attachment: reads=%d", reads.Load())
		}
	}

	weight := thumbnailPixels(120, 60)
	if len(r.attachments.recent) != 1 || r.retainedThumbnailPixels() != 2*weight {
		t.Fatalf("unaccounted posters: %d recent, %d pixels", len(r.attachments.recent), r.retainedThumbnailPixels())
	}
	// Same attachment ID and session, different source revision.
	record := &r.attachments.recent[0]
	previous := *record.source.attachment
	previous.Spec.Revision = "older"
	record.source.attachment = &previous
	replacement := open(a)
	if replacement == first || reads.Load() != 3 {
		t.Fatal("reused a different revision")
	}
	if w, h := first.Size(); w != 0 || h != 0 {
		t.Fatal("superseded bitmap retained")
	}

	// A visible reservation can reclaim every idle pixel but no live tile.
	if !r.reserveVisibleThumbnailSpace(attachmentThumbnailBudget-weight) || r.retainedThumbnailPixels() != weight ||
		r.reserveVisibleThumbnailSpace(attachmentThumbnailBudget-weight+1) {
		t.Fatal("idle tabs took priority over the visible tile")
	}
	if w, h := second.Size(); w != 0 || h != 0 {
		t.Fatal("evicted bitmap not released")
	}
	open(b)
	r.confirmedRemovals = map[protocol.NodeID]map[protocol.SessionID]bool{node.Node: {a: true}}
	r.pruneRecentThumbnails()
	if w, h := replacement.Size(); w != 0 || h != 0 || len(r.attachments.recent) != 0 {
		t.Fatal("removed conversation kept its poster")
	}
}
