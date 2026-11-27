package live

import (
	"testing"
	"testing/synctest"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestHistoricalMarkdownImagesKeepSeparateWorktrees(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		snapshot, session, current := conversationLinkSnapshot(1, t.TempDir())
		old := protocol.Worktree{ID: protocol.WorktreeID{2}, Path: t.TempDir(), Project: current.Project}
		snapshot.Worktrees = append(snapshot.Worktrees, old)
		r.snapshotCopy, r.snapshotRevision, r.snapshotRead = snapshot, r.controller.Revision(), true
		r.conversationSeen = map[protocol.SessionID]bool{session.ID: true}
		cv := &viewmodel.Conversation{ID: session.ID.String()}
		const path = ".runtime/assistant-handoff/surfaces/before-after.png"
		state := client.ConversationState{Snapshot: protocol.DefaultConversationSnapshot()}
		state.Snapshot.Node, state.Snapshot.Page.Session = snapshot.Node, session.ID
		page := &state.Snapshot.Page
		var row protocol.TurnID
		for i, tree := range []protocol.Worktree{old, current} {
			turn := protocol.TurnID{byte(i + 1)}
			run := protocol.ConversationRun{Turn: turn, Session: session.ID, Worktree: tree.ID, Sequence: uint64(i + 1), Kind: "task", Status: "completed"}
			if i == 0 {
				row = turn
			} else {
				run.Joined = &row
			}
			page.Runs = append(page.Runs, run)
			page.Entries = append(page.Entries, protocol.ConversationEntry{Turn: turn, ID: turn.String(), Sequence: uint64(i + 1), Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "![compare](" + path + ")"}}})
		}
		cv.Turns, cv.Session, _, _ = Conversation(state)
		if len(cv.Turns) != 1 || len(cv.Turns[0].Reply.Blocks) != 2 {
			t.Fatalf("joined images were merged: %+v", cv.Turns)
		}
		r.conversationCopies = map[protocol.SessionID]conversationCopy{session.ID: {state: state, ok: true}}
		source.images = map[protocol.StreamID][]byte{{1}: cardPNG(t, 11, 5), {2}: cardPNG(t, 22, 5)}
		source.opens = map[protocol.StreamID]int{}
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return link.Response{}, false
			}
			p, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			stream := protocol.StreamID{1}
			if p.Worktree == current.ID {
				stream = protocol.StreamID{2}
			} else if p.Worktree != old.ID {
				t.Fatalf("unknown worktree: %v", p.Worktree)
			}
			if p.Path != path || p.ThumbnailEdge == 0 {
				t.Errorf("unexpected thumbnail request: %+v", p)
			}
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: cardThumbnailDownload(p.Worktree, path, stream, source.images[stream])}}, true
		}
		for range 3 {
			for i, b := range cv.Turns[0].Reply.Blocks {
				embed, ok := r.chatEmbed(cv, b.SourceTurn, path, "compare", true)
				if !ok || embed.Image == nil {
					t.Fatalf("missing image for %s", b.SourceTurn)
				}
				r.resolveConversationImage(cv.ID, *embed.Image)
				settle()
				if img := r.resolveConversationImage(cv.ID, *embed.Image); img.Width != 11*(i+1) || img.Height != 5 {
					t.Fatalf("wrong thumbnail for run %s: %dx%d", b.SourceTurn, img.Width, img.Height)
				}
			}
		}
		if len(source.opens) != 2 || source.opens[protocol.StreamID{1}] != 1 || source.opens[protocol.StreamID{2}] != 1 {
			t.Fatalf("thumbnail reads after repeated frames: %v", source.opens)
		}
		if _, ok := r.chatEmbed(cv, (protocol.TurnID{99}).String(), path, "compare", true); ok {
			t.Fatal("unresolved historical source fell back to current worktree")
		}
	})
}
