package node

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

func TestSlowWorkspaceSweepDoesNotBlockConversations(t *testing.T) {
	entered, gate := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	module := serviceTestWorkspaceModule{serviceTestModule: "sweep-gate", bind: func(*moduleapi.WorkspaceRuntime) (moduleapi.WorkspaceBindings, error) {
		return moduleapi.WorkspaceBindings{RemoveUnusedWorktree: func(ctx context.Context, _ store.ProjectWorktree, _ func()) (bool, error) {
			close(entered)
			select {
			case <-gate:
				return false, nil
			case <-ctx.Done():
				return false, ctx.Err()
			}
		}}, nil
	}}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{module}})
	n.modelFactory = func(context.Context, model.Binding) (fantasy.LanguageModel, error) {
		return nil, fmt.Errorf("fixture only exercises admission")
	}
	project := commandFixture(t, n, protocol.Command{Kind: "register_project", Data: protocol.CommandRegisterProjectPayload{Name: "Sweep fixture", Path: t.TempDir()}}).Data.(protocol.Project)
	first, second := sessionFixture(t, n), sessionFixture(t, n)
	tree := recordWorkspaceFixture(t, n, project.ID, t.TempDir())
	bind := protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Project: &project.ID, Worktree: &tree.ID, Config: &first.Config}}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	data := []byte("upload")
	spec := protocol.AttachmentSpec{Name: "upload.txt", MediaType: "text/plain", Size: uint64(len(data)), Revision: fmt.Sprintf("%x", blake3.Sum256(data))}
	upload := commandFixture(t, n, protocol.Command{Kind: "upload_attachment", Data: spec}).Data.(protocol.AttachmentUpload)
	stream, err := n.Open(ctx, n.ID(), upload.Stream)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err = stream.Write(data); err == nil {
		err = stream.CloseWrite()
	}
	if err == nil {
		_, err = io.ReadFull(stream, make([]byte, 1))
	}
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); n.sweepUnusedManagedWorktrees(ctx) }()
	defer func() { release(); <-done }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("sweep did not enter hook")
	}
	commands := []protocol.Command{
		{Kind: "set_session_read", Data: protocol.CommandSetSessionReadPayload{Session: first.ID, Read: false}},
		{Kind: "finish_attachment_upload", Data: protocol.CommandFinishAttachmentUploadPayload{Stream: upload.Stream}},
		{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{Session: second.ID, ExpectedRevision: second.Revision, Message: protocol.ConversationInput{Text: "Send during cleanup"}}},
		bind,
	}
	results := make(chan error, len(commands)+2)
	for _, cmd := range commands {
		go func() {
			a, err := n.Dispatch(ctx, n.ID(), protocol.NewRequest(n.ID(), cmd))
			if err == nil {
				result, ok := <-a.Completion
				if !ok {
					err = fmt.Errorf("missing %s receipt", cmd.Kind)
				} else if cmd.Kind == "create_session" {
					if result.Fault == nil || result.Fault.Code != protocol.ErrorCodeBusy {
						err = fmt.Errorf("checkout not reserved: %v", result.Fault)
					}
				} else if result.Fault != nil {
					err = result.Fault
				}
			}
			results <- err
		}()
	}
	for _, session := range []protocol.Session{first, second} {
		go func() {
			sub, err := n.subscribeConversation(ctx, session.ID)
			if err == nil {
				defer sub.Close()
				_, err = sub.Next(ctx)
			}
			results <- err
		}()
	}
	for range cap(results) {
		select {
		case err := <-results:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("startup cleanup held the writer or publication lock during external work")
		}
	}
	release()
	<-done
	commandFixture(t, n, bind)
}

func TestInterruptedWorktreeCleanupReleasesReservationOnRestart(t *testing.T) {
	ctx := t.Context()
	profile := filepath.Join(t.TempDir(), "profile")
	start := func() *Node {
		t.Helper()
		n, err := startFixtureNode(ctx, profile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := n.Stop(context.Background()); err != nil {
				t.Error(err)
			}
		})
		return n
	}
	n := start()
	project := commandFixture(t, n, protocol.Command{Kind: "register_project", Data: protocol.CommandRegisterProjectPayload{Name: "Recovery fixture", Path: t.TempDir()}}).Data.(protocol.Project)
	tree := recordWorkspaceFixture(t, n, project.ID, t.TempDir())
	config := sessionConfigFixture(t, n)
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		reserved, err := store.ReserveWorktreeCleanup(ctx, db, tree)
		if err == nil && !reserved {
			return fmt.Errorf("did not reserve unused checkout")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := n.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	owner := start()
	commandFixture(t, owner, protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Project: &project.ID, Worktree: &tree.ID, Config: &config}})
}
