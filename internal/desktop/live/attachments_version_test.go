package live

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Exercise the source stamp used by existing conversations and the content
// revision used by new ones against the Node's real download service.
func TestPublicationVersionRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, transport, settle := readRecoveryFixture(t)
		var answer func(int)
		var confirmations int
		tt := mountRuntimeTest(t, func(c *ui.Context) {
			kit.BindConfirmations(c, func(request kit.Confirmation, finish func(int)) {
				if request.Default != 0 || request.Cancel != 0 || len(request.Buttons) != 2 {
					t.Errorf("unsafe confirmation: %+v", request)
				}
				confirmations++
				answer = finish
			})
			r.renderFilePreview(c)
		}, 1, 1, 1, "en", ui.TesterOptions{})
		frame := func() { settle(); tt.Frame(); settle(); tt.Frame() }
		frame()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		const name = "交付.html"
		path := filepath.Join(root, name)
		write := func(body string) {
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		write("version one")
		fs, err := core.OpenFiles(root, core.RestrictedFiles)
		if err != nil {
			t.Fatal(err)
		}
		defer fs.Close()
		stamp, err := fs.SourceRevision(name)
		if err != nil {
			t.Fatal(err)
		}
		_, digest, err := fs.ContentVersion(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0400); err != nil {
			t.Fatal(err)
		}
		transfers := files.NewTransfers(t.TempDir())
		defer transfers.Close()
		caller := transport.Target()
		id, tree := protocol.SessionID{2}, protocol.WorktreeID{3}
		cancelled := 0
		transport.handle = func(req protocol.Request) (link.Response, bool) {
			switch req.Command.Kind {
			case "download_file":
				input, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
				if input.Worktree != tree || input.Path != name {
					t.Errorf("unexpected source %+v", input)
				}
				d, e := transfers.DownloadFile(t.Context(), caller, root, tree, name, core.RestrictedFiles)
				if e != nil {
					t.Error(e)
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotFound}}, true
				}
				return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
			case "cancel_file_transfer":
				input, _ := detail[protocol.CommandCancelFileTransferPayload](req.Command.Data)
				if e := transfers.Cancel(caller, protocol.UserID{}, input.Stream); e != nil {
					t.Error(e)
				}
				cancelled++
				return link.Response{Output: protocol.Output{Kind: "ok"}}, true
			}
			return link.Response{}, false
		}
		transport.openImage = func(ctx context.Context, id protocol.StreamID) (link.Stream, error) {
			return transfers.Open(ctx, caller, protocol.UserID{}, id)
		}
		cv := &viewmodel.Conversation{ID: id.String()}
		x := &conversationActions{r: r, cv: cv}
		card := func(index uint64, version string) conversation.File {
			pub := protocol.ToolDetailPublication{Index: index, Block: protocol.ToolContentBlock{Kind: "file", Data: protocol.ToolContentFile{Path: name, Mime: "text/html", Revision: &version}}}
			item := projectPublishedItems(protocol.ToolDetailReference{Session: id, Turn: protocol.TurnID{4}, Entry: "publish"}, tree, []protocol.ToolDetailPublication{pub})[0]
			r.attachments.files[attachmentKey(cv.ID, item.file.ID)] = item.descriptor
			return item.file
		}
		old, current := card(0, stamp), card(1, digest)
		var opened []string
		r.attachments.native.OpenLocal = func(local string) {
			data, e := os.ReadFile(local)
			if e != nil {
				t.Error(e)
			}
			opened = append(opened, string(data))
		}
		for range 2 {
			x.FileAction(current, conversation.OpenExternal)
			frame()
		}
		if len(opened) != 2 || opened[0] != "version one" || confirmations != 0 {
			t.Fatalf("metadata blocked opening: %v confirmations=%d", opened, confirmations)
		}
		x.FileAction(old, conversation.OpenExternal)
		frame()
		if len(opened) != 2 || answer == nil || cancelled != 1 {
			t.Fatalf("unexpected early open or no confirmation: %v %d", opened, cancelled)
		}
		x.FileAction(old, conversation.OpenExternal)
		frame()
		if confirmations != 1 {
			t.Fatalf("stacked %d prompts", confirmations)
		}
		answer(0)
		frame()
		if len(opened) != 2 || r.attachments.retry.Peek() != nil {
			t.Fatal("cancel opened the file or kept the prompt")
		}
		x.FileAction(old, conversation.OpenExternal)
		frame()
		answer(1)
		frame()
		if len(opened) != 3 || opened[2] != "version one" {
			t.Fatalf("confirmed version not opened: %v", opened)
		}
		x.OpenFile(old)
		frame()
		answer(1)
		frame()
		if html := r.attachments.previewContent[r.App.Panel.Active.ID].Html; html != "version one" {
			t.Fatalf("preview: %q", html)
		}
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
		write("version two")
		x.FileAction(current, conversation.OpenExternal)
		frame()
		write("version tri")
		answer(1)
		frame()
		if len(opened) != 3 || r.attachments.retry.Peek() != nil {
			t.Fatal("accepted a different version after confirmation")
		}
		destination := filepath.Join(t.TempDir(), name)
		r.attachments.native.SaveFile = func(_ string, choose func(string)) { choose(destination) }
		x.FileAction(old, conversation.Download)
		frame()
		if _, err := os.Stat(destination); !os.IsNotExist(err) {
			t.Fatal("saved before user consent")
		}
		answer(1)
		frame()
		if data, e := os.ReadFile(destination); e != nil || string(data) != "version tri" {
			t.Fatalf("save: %q %v", data, e)
		}
		x.FileAction(old, conversation.OpenExternal)
		frame()
		r.dismissPublicationRetry(id)
		if r.attachments.retry.Peek() != nil {
			t.Fatal("retired feed kept an active confirmation")
		}
		frame()
		answer(1)
		frame()
		x.FileAction(old, conversation.OpenExternal)
		frame()
		delete(r.attachments.files, attachmentKey(cv.ID, old.ID))
		answer(1)
		frame()
		if len(opened) != 3 || r.attachments.retry.Peek() != nil {
			t.Fatal("accepted a retired card")
		}
	})
}
