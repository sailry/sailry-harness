//go:build integration && !sailry_no_computer

package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Exercise the captured Node tools, including MCP transport completion and
// lease cleanup. Neither helper process has access to a real desktop tool.
func TestComputerParallelMCP(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("window-scoped snapshots are macOS-only")
	}
	helpers, helper := buildComputerHelper(t)
	t.Setenv("SAILRY_HELPERS_DIR", helpers)
	helperGrants(t, helper, "granted", "granted")
	n, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{Assembly: hostassembly.Harness()})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Stop(context.Background())
	enableNativeComputer(t, n)
	var local protocol.User
	if err := n.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
		var err error
		local, err = store.LocalUser(t.Context(), db)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	const list, snapshot, click = "desktop_list_windows", "desktop_snapshot", "desktop_click"
	const point, find = "desktop_mouse_click", "desktop_find"
	catalog := moduleapi.CatalogSpec{Tools: []moduleapi.ToolSpec{{Name: list}, {Name: snapshot}, {Name: click}, {Name: point}, {Name: find}}}
	host := nodeModuleHost{node: n, moduleID: "computer"}
	for _, tc := range []struct {
		name, tool, args      string
		parallel, closeQueued bool
	}{
		{"DistinctWindows", snapshot, `{"window_id":"w-102"}`, true, false},
		{"UnannotatedRead", find, `{"window_id":"w-102"}`, true, false},
		{"DistinctClicks", point, `{"window_id":"w-102","window_xy":"25,40"}`, true, false},
		{"SameWindowClick", point, `{"window_id":"w-101","window_xy":"25,40"}`, false, false},
		{"SameWindowRead", find, `{"window_id":"w-101"}`, false, false},
		{"Write", click, `{"ref_id":"button"}`, false, false},
		{"UnlistedWindow", snapshot, `{"window_id":"w-999"}`, false, false},
		{"MissingTarget", snapshot, `{}`, false, false},
		{"CloseQueued", click, `{"ref_id":"queued"}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			connect := func() (protocol.SessionID, map[string]engine.Tool) {
				t.Helper()
				inv := &store.AgentInvocation{Caller: n.ID(), User: local, StorageUser: local.ID}
				inv.Session.ID = protocol.NewSessionID()
				inv.Run.Turn = protocol.NewTurnID()
				inv.Run.Status = protocol.ConversationStatusRunning
				tools, err := host.ConnectComputerMCP(ctx, inv, catalog)
				if err != nil {
					t.Fatal(err)
				}
				byName := make(map[string]engine.Tool)
				for _, tool := range tools {
					byName[tool.Definition.Name] = tool
				}
				if len(tools) == 0 {
					t.Fatal("no computer tools connected")
				}
				t.Cleanup(func() {
					if err := tools[0].Close(); err != nil {
						t.Error(err)
					}
				})
				if len(byName) != 5 || !byName[list].Approval || !byName[find].Approval || !byName[point].Approval || byName[point].ReadOnly || !byName[snapshot].ReadOnly || !byName[click].Approval {
					t.Fatal("missing fixture tools or incorrect MCP annotations")
				}
				var schema struct {
					Properties map[string]any
					Required   []string
				}
				if err := json.Unmarshal(byName[point].SchemaJSON, &schema); err != nil || schema.Properties["xy"] != nil || strings.Join(schema.Required, ",") != "window_id,window_xy" {
					t.Fatalf("unexpected window click schema: %s", byName[point].SchemaJSON)
				}
				// Discovery must succeed on this very lease, not just on the Node.
				result := byName[list].Execute(ctx, canonical.ToolRequest{ID: "list", Name: list, Arguments: json.RawMessage(`{}`)})
				if result.Failure != nil || result.Error || result.Format != canonical.MCP {
					t.Fatalf("listing windows before lease close: failure=%v result=%+v", result.Failure, result.Value)
				}
				// The feed only accepts wait notices for an active turn.
				n.feed.Publish(inv.Session.ID, protocol.ConversationChange{Kind: "run", Data: inv.Run})
				t.Cleanup(func() {
					run := inv.Run
					run.Status = protocol.ConversationStatusCompleted
					n.feed.Publish(inv.Session.ID, protocol.ConversationChange{Kind: "run", Data: run})
				})
				return inv.Session.ID, byName
			}
			_, first := connect()
			id, second := connect()
			call := func(tool engine.Tool, args string) <-chan engine.ToolResult {
				done := make(chan engine.ToolResult, 1)
				go func() {
					done <- tool.Execute(ctx, canonical.ToolRequest{ID: "call", Name: tool.Definition.Name, Arguments: json.RawMessage(args)})
				}()
				return done
			}
			success := func(done <-chan engine.ToolResult) {
				t.Helper()
				select {
				case result := <-done:
					if result.Failure != nil || result.Error || result.Format != canonical.MCP {
						t.Fatalf("tool failed: %+v", result)
					}
				case <-ctx.Done():
					t.Fatalf("tool did not complete before lease close: %v", ctx.Err())
				}
			}
			wait := func(what string, done <-chan engine.ToolResult, ready func() bool) {
				t.Helper()
				for !ready() {
					select {
					case result := <-done:
						t.Fatalf("tool returned before %s: %+v", what, result)
					case <-ctx.Done():
						t.Fatalf("waiting for %s: %v", what, ctx.Err())
					case <-time.After(5 * time.Millisecond):
					}
				}
			}

			gate := filepath.Join(filepath.Dir(helper), "snapshot-w-101")
			if err := os.WriteFile(gate+".hold", nil, 0o600); err != nil {
				t.Fatal(err)
			}
			defer os.Remove(gate + ".hold")
			defer os.Remove(gate + ".entered")
			heldTool, heldArgs := point, `{"window_id":"w-101","window_xy":"10,20"}`
			if tc.name == "DistinctWindows" {
				heldTool, heldArgs = snapshot, `{"window_id":"w-101"}`
			}
			a := call(first[heldTool], heldArgs)
			wait("first operation inside helper", a, func() bool {
				_, err := os.Stat(gate + ".entered")
				return err == nil
			})
			before := len(helperCalls(t, helper, "tool "))
			b := call(second[tc.tool], tc.args)
			if tc.parallel {
				success(b)
				if calls := helperCalls(t, helper, "tool ")[before:]; len(calls) != 1 || calls[0] != "tool "+tc.tool+" w-102" {
					t.Fatalf("unexpected calls while w-101 was held: %v", calls)
				}
			} else {
				// Observe admission to the screen queue, not an assumed delay.
				wait("second session's screen wait notice", b, func() bool {
					reservation := n.feed.Reserve(id, ctx.Done())
					defer reservation.Close()
					body, _ := json.Marshal(reservation.Drafts)
					return strings.Contains(string(body), "computer_screen_wait")
				})
				if tc.closeQueued {
					if err := second[snapshot].Close(); err != nil {
						t.Fatal(err)
					}
					select {
					case result := <-b:
						if ctx.Err() != nil || result.Failure == nil || result.Failure.Code != protocol.ErrorCodeCancelled {
							t.Fatalf("closing queued lease: %+v", result)
						}
					case <-ctx.Done():
						t.Fatal("lease close did not wake queued tool")
					}
				}
				if calls := helperCalls(t, helper, "tool ")[before:]; len(calls) != 0 {
					t.Fatalf("conflicting call reached helper: %v", calls)
				}
			}
			if err := os.Remove(gate + ".hold"); err != nil {
				t.Fatal(err)
			}
			success(a)
			if !tc.parallel && !tc.closeQueued {
				// A is still open. Only the operation, not the turn, ended.
				success(b)
			}
			if calls := helperCalls(t, helper, "tool ")[before:]; tc.closeQueued && len(calls) != 0 || !tc.closeQueued && len(calls) != 1 {
				t.Fatalf("unexpected second session calls after release: %v", calls)
			}
		})
	}
}
