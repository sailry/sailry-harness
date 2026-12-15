package live

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestReprojectedPublicationReadsOriginalWorktree(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		session, original, current := protocol.SessionID{2}, protocol.WorktreeID{3}, protocol.WorktreeID{4}
		const archive, page = "result.zip", "notes.html"
		roots := map[protocol.WorktreeID]string{original: t.TempDir(), current: t.TempDir()}
		var originalZIP []byte
		for tree, root := range roots {
			root, err := filepath.EvalSymlinks(root)
			if err != nil {
				t.Fatal(err)
			}
			roots[tree] = root
			var buf bytes.Buffer
			w := zip.NewWriter(&buf)
			entry, err := w.Create("owner.txt")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = entry.Write([]byte(tree.String())); err != nil {
				t.Fatal(err)
			}
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, archive), buf.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			if tree == original {
				originalZIP = buf.Bytes()
			}
			if err := os.WriteFile(filepath.Join(root, page), []byte(tree.String()), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		fs, err := core.OpenFiles(roots[original], core.RestrictedFiles)
		if err != nil {
			t.Fatal(err)
		}
		defer fs.Close()
		summary := protocol.ToolDetailSummary{HasDetails: true, Published: true, Revision: "result"}
		for index, path := range []string{archive, page} {
			stamp, err := fs.SourceRevision(path)
			if err != nil {
				t.Fatal(err)
			}
			mime := []string{"application/zip", "text/html"}[index]
			summary.Publications = append(summary.Publications, protocol.ToolDetailPublication{Index: uint64(index), Block: protocol.ToolContentBlock{Kind: "file", Data: protocol.ToolContentFile{Path: path, Revision: &stamp, Mime: mime}}})
		}
		state := client.ConversationState{Snapshot: protocol.DefaultConversationSnapshot(), Connected: true}
		history := &state.Snapshot.Page
		history.Session = session
		oldRun := protocol.ConversationRun{Session: session, Turn: protocol.TurnID{5}, Worktree: original, Sequence: 1, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusCompleted}
		history.Runs = []protocol.ConversationRun{oldRun}
		history.Entries = []protocol.ConversationEntry{{ID: "old-publication", Sequence: 1, Turn: oldRun.Turn, Author: "tool", Parts: []protocol.ConversationPart{{Kind: "tool_result", Data: protocol.ConversationPartToolResultPayload{Name: "present_files", Summary: &summary}}}}}
		cv := &viewmodel.Conversation{ID: session.String(), Node: source.Target().String()}
		r.admittedSessions = map[string]protocol.Session{cv.ID: {ID: session, Worktree: original}}
		r.projectConversation(cv, session, state, time.Now(), "en")

		// Rebuild the old rows from history after another run in a different tree.
		r.admittedSessions[cv.ID] = protocol.Session{ID: session, Worktree: current}
		newRun := oldRun
		newRun.Turn, newRun.Sequence, newRun.Worktree = protocol.TurnID{6}, 2, current
		history.Runs = append(history.Runs, newRun)
		history.Entries = append(history.Entries, protocol.ConversationEntry{ID: "current-reply", Sequence: 2, Turn: newRun.Turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Done"}}})
		clear(r.attachments.files)
		r.projectConversation(cv, session, state, time.Now(), "en")
		cards := map[string]conversation.File{}
		for _, turn := range cv.Turns {
			if turn.ID == oldRun.Turn.String() {
				for _, block := range turn.Reply.Blocks {
					for _, file := range block.Files {
						cards[file.Path] = file
					}
				}
			}
		}
		for _, p := range summary.Publications {
			f := p.Block.Data.(protocol.ToolContentFile)
			d, ok := r.attachmentDescriptor(cv.ID, cards[f.Path].ID)
			if !ok || d.worktree != original || d.revision == nil || *d.revision != *f.Revision {
				t.Fatalf("reprojected %s has source %+v", f.Path, d)
			}
		}

		// The transport routes by the requested tree; Node opens the actual file,
		// supplies its source stamp and digest, and serves the single-use stream.
		transfers := files.NewTransfers(t.TempDir())
		defer transfers.Close()
		caller := source.Target()
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return link.Response{}, false
			}
			input, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			d, err := transfers.DownloadFile(t.Context(), caller, roots[input.Worktree], input.Worktree, input.Path, core.RestrictedFiles)
			if err != nil {
				t.Errorf("download_file: %v", err)
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotFound}}, true
			}
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
		}
		gate := make(chan struct{})
		source.openImage = func(ctx context.Context, id protocol.StreamID) (link.Stream, error) {
			select {
			case <-gate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return transfers.Open(ctx, caller, protocol.UserID{}, id)
		}
		destination := filepath.Join(t.TempDir(), archive)
		r.attachments.native.SaveFile = func(name string, selectPath func(string)) {
			if name != archive {
				t.Errorf("save name = %q", name)
			}
			selectPath(destination)
		}
		x := &conversationActions{r: r, cv: cv, comp: &composer.State{Draft: "keep"}}
		x.FileAction(cards[archive], conversation.Download)
		settle()
		if !r.attachments.saving || r.hasTransferDialog() {
			t.Error("the save should run in the background without a progress dialog")
		}
		close(gate)
		settle()
		if r.attachments.saving || r.hasTransferDialog() {
			t.Error("the save left an active transfer or completion dialog")
		}
		got, err := os.ReadFile(destination)
		if err != nil || !bytes.Equal(got, originalZIP) {
			t.Fatalf("saved ZIP does not match original worktree: size=%d, err=%v", len(got), err)
		}

		x.OpenFile(cards[page])
		settle()
		if shown := r.attachments.previewContent[r.App.Panel.Active.ID].Html; shown != original.String() {
			t.Fatalf("preview = %q, want original tree's page", shown)
		}
		r.enqueue(func(c *ui.Context) {
			x.c = c
			x.FileAction(cards[page], conversation.RequestEdit)
		})
		settle()
		if x.comp.Draft != "keep" || len(x.comp.References) != 0 {
			t.Fatal("cross-worktree edit inserted a relative path into the current draft")
		}

		// Closing the owning runtime while Save As is waiting for bytes must
		// discard the staging file without replacing the selected destination.
		gate = make(chan struct{})
		prior := []byte("keep this copy")
		if err := os.WriteFile(destination, prior, 0o600); err != nil {
			t.Fatal(err)
		}
		x.FileAction(cards[archive], conversation.Download)
		settle()
		if !r.attachments.saving {
			t.Fatal("second save did not start")
		}
		r.closeAttachments()
		settle()
		got, err = os.ReadFile(destination)
		if err != nil || !bytes.Equal(got, prior) {
			t.Fatalf("cancelled save changed existing file: %q, %v", got, err)
		}
		if entries, err := os.ReadDir(filepath.Dir(destination)); err != nil || len(entries) != 1 {
			t.Fatalf("cancelled save left staging files: %v, %v", entries, err)
		}
	})
}
