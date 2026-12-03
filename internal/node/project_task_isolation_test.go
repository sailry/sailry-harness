package node

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestTaskWorktreeAdmissionRollbackAndReplay(t *testing.T) {
	for _, tc := range []struct{ mode, source string }{
		{"missing", "default"}, {"prepare error", "default"}, {"rejected after prepare", "default"}, {"admitted", "default"},
		{"missing", "main"}, {"admitted", "main"}, {"admitted", "linked"}, {"admitted", "foreign"},
	} {
		t.Run(tc.mode+"/"+tc.source, func(t *testing.T) {
			mode := tc.mode
			var prepared, discarded atomic.Int32
			var expectedSource protocol.WorktreeID
			var assembly moduleapi.Assembly
			if mode != "missing" {
				assembly.Modules = []moduleapi.Module{serviceTestWorkspaceModule{
					serviceTestModule: "fixture-worktrees",
					services: moduleapi.WorkspaceServices{Worktrees: true, Bind: func(*moduleapi.WorkspaceRuntime) (moduleapi.WorkspaceBindings, error) {
						return moduleapi.WorkspaceBindings{PrepareIsolatedWorktree: func(_ context.Context, source store.ProjectWorktree, id protocol.WorktreeID, _ string) (moduleapi.PreparedWorktree, error) {
							prepared.Add(1)
							if source.Worktree.ID != expectedSource {
								return moduleapi.PreparedWorktree{}, errors.New("provider received another source worktree")
							}
							if mode == "prepare error" {
								return moduleapi.PreparedWorktree{}, errors.New("fixture preparation failed")
							}
							path := filepath.Join(source.Project.Path, id.String())
							if err := os.Mkdir(path, 0700); err != nil {
								return moduleapi.PreparedWorktree{}, err
							}
							return moduleapi.PreparedWorktree{Path: path, Branch: "fixture/task", Discard: func(context.Context) error {
								discarded.Add(1)
								return os.Remove(path)
							}}, nil
						}}, nil
					}},
				}}
			}
			n := serviceTestNode(t, assembly)
			root := t.TempDir()
			target := commandFixture(t, n, protocol.Command{Kind: "register_project", Data: protocol.CommandRegisterProjectPayload{Name: "Project", Path: root}}).Data.(protocol.Project)
			ctx := t.Context()
			var selected *protocol.WorktreeID
			if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
				var err error
				expectedSource, err = store.ProjectMainWorktreeID(ctx, db, target.ID)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			switch tc.source {
			case "main":
				selected = &expectedSource
			case "linked":
				tree := protocol.Worktree{ID: protocol.NewWorktreeID(), Project: &target.ID, Path: t.TempDir()}
				if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
					_, _, err := store.RegisterCreatedWorktree(ctx, db, tree, false)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				expectedSource, selected = tree.ID, &tree.ID
			case "foreign":
				other := commandFixture(t, n, protocol.Command{Kind: "register_project", Data: protocol.CommandRegisterProjectPayload{Name: "Other", Path: t.TempDir()}}).Data.(protocol.Project)
				if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
					id, err := store.ProjectMainWorktreeID(ctx, db, other.ID)
					selected = &id
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "admitted" || mode == "missing" {
				config := sessionConfigFixture(t, n)
				if err := n.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
					d, err := store.ReadDefaults(t.Context(), db)
					if err != nil {
						return err
					}
					d.Config = &config
					_, err = store.SaveDefaults(t.Context(), db, n.ID(), d)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			task := protocol.NewRequestID()
			cmd := protocol.Command{Kind: "start_project_task", Data: &protocol.StartProjectTaskInput{Task: &task, Project: target.ID, Worktree: selected, Title: "Isolated task", Message: "Check the project.", Isolation: "worktree"}}
			reply := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), cmd))
			if mode == "admitted" && tc.source != "foreign" {
				if reply.Fault != nil {
					t.Fatal(reply.Fault)
				}
				work := reply.Output.Data.(protocol.ProjectTaskWork)
				if work.Session == nil || work.Branch != "fixture/task" || !work.ManagedWorktree || work.Worktree == expectedSource {
					t.Fatalf("isolated work = %+v", work)
				}
				sess := commandFixture(t, n, protocol.Command{Kind: "read_session", Data: protocol.CommandReadSessionPayload{Session: *work.Session}}).Data.(protocol.Session)
				if sess.Worktree != work.Worktree {
					t.Fatalf("session escaped isolated checkout: %+v", sess)
				}
				again := commandFixture(t, n, cmd).Data.(protocol.ProjectTaskWork)
				if again.Session == nil || *again.Session != *work.Session || prepared.Load() != 1 || discarded.Load() != 0 {
					t.Fatalf("replay = %+v, prepared %d, discarded %d", again, prepared.Load(), discarded.Load())
				}
				return
			}
			if reply.Fault == nil {
				t.Fatal("an isolated request started without a usable checkout or execution model")
			}
			if tc.source == "foreign" && (reply.Fault.Code != protocol.ErrorCodeNotFound || prepared.Load() != 0) {
				t.Fatalf("foreign source: %v, prepared %d", reply.Fault, prepared.Load())
			}
			if mode == "missing" && !strings.Contains(reply.Fault.Message, "cannot create an isolated task worktree") {
				t.Fatalf("missing provider: %v", reply.Fault)
			}
			if mode == "prepare error" && (reply.Fault.Code != protocol.ErrorCodeUnavailable || !strings.Contains(reply.Fault.Message, "isolated task worktree could not be prepared")) {
				t.Fatalf("preparation: %v", reply.Fault)
			}
			if mode == "rejected after prepare" && (prepared.Load() != 1 || discarded.Load() != 1) {
				t.Fatalf("rejection left the checkout: %v, prepared %d, discarded %d", reply.Fault, prepared.Load(), discarded.Load())
			}
			children, err := os.ReadDir(root)
			if err != nil || len(children) != 0 {
				t.Fatalf("remaining checkouts: %v, %v", children, err)
			}
			if err := n.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
				var tasks, sessions, trees int
				if err := db.QueryRowContext(t.Context(), "SELECT (SELECT count(*) FROM project_task_work WHERE id=?1),(SELECT count(*) FROM sessions WHERE project=?2),(SELECT count(*) FROM worktrees WHERE project=?2 AND main=0)", task.String(), target.ID.String()).Scan(&tasks, &sessions, &trees); err != nil {
					return err
				}
				if tasks != 0 || sessions != 0 || trees != 0 {
					t.Errorf("rejection persisted %d tasks, %d sessions, %d worktrees", tasks, sessions, trees)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
