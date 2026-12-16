//go:build !sailry_no_computer && !windows

package node

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	computernode "github.com/sailry/sailry-harness/modules/computer/node"
	filesnode "github.com/sailry/sailry-harness/modules/files/node"
)

// An unrelated child turn must survive a helper that exits while reading initialize.
func TestComputerEarlyExit(t *testing.T) {
	root := t.TempDir()
	dir := root
	if runtime.GOOS == "darwin" {
		dir = filepath.Join(root, "Sailry Computer Use.app", "Contents", "MacOS")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(dir, "agent-desktop")
	script := `#!/bin/sh
if [ "$1" != mcp ]; then
  if [ "$2" = start ]; then
    /bin/mkdir -p "$AGENT_DESKTOP_HOME/sessions/run-1"
    echo '{"id":"run-1","ended_at":null}' > "$AGENT_DESKTOP_HOME/sessions/run-1/session.json"
    echo '{"ok":true,"data":{"session_id":"run-1"}}'
  else
    echo '{"ok":true,"data":{}}'
  fi
  exit 0
fi
read -r initialize || exit 2
case "$initialize" in
  *server/discover*) echo discover >> "$0.calls" ;;
  *initialize*) echo initialize >> "$0.calls" ;;
  *) exit 1 ;;
esac
[ -f "$0.recover" ] && [ "$(wc -l < "$0.calls")" -eq 4 ] || exit 1
reply() {
  id=$(printf '%s' "$1" | sed -E 's/.*"id"[ ]*:[ ]*([0-9]+).*/\1/')
  printf '{"jsonrpc":"2.0","id":%s,"result":%s}\n' "$id" "$2"
}
reply "$initialize" '{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"Fixture","version":"1"}}'
while read -r request; do
  case "$request" in
    *tools/list*) reply "$request" '{"tools":[{"name":"desktop_snapshot","inputSchema":{"type":"object"}}]}' ;;
    *tools/call*) echo unexpected >> "$0.calls"; exit 3 ;;
  esac
done
`
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SAILRY_HELPERS_DIR", root)
	environment := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	n, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{filesnode.Module(), computernode.Module()}}, Environment: &environment})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Stop(context.Background())
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var local protocol.User
	if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error { var err error; local, err = store.LocalUser(ctx, db); return err }); err != nil {
		t.Fatal(err)
	}
	current := commandFixture(t, n, protocol.Command{Kind: "read_computer_settings"}).Data.(protocol.ComputerSettings)
	if !current.Enabled {
		commandFixture(t, n, protocol.Command{Kind: "save_computer_settings", Data: protocol.ComputerSettings{Revision: current.Revision, Enabled: true}})
	}
	host := nodeModuleHost{node: n, moduleID: "computer"}
	inv := &store.AgentInvocation{Caller: n.ID(), User: local, StorageUser: local.ID, Worktree: protocol.Worktree{Path: t.TempDir()}, Turn: protocol.DefaultQueuedTurn()}
	inv.Session.ID = protocol.NewSessionID()
	inv.Run.Turn = protocol.NewTurnID()
	catalog := moduleapi.CatalogSpec{Tools: []moduleapi.ToolSpec{{Name: "desktop_snapshot"}}}
	tools, err := n.moduleTools(store.WithUser(ctx, local), inv)
	if err != nil || !slices.ContainsFunc(tools, func(tool engine.Tool) bool { return tool.TraceModule == "files" }) || slices.ContainsFunc(tools, func(tool engine.Tool) bool { return tool.TraceModule == "computer" }) {
		t.Fatalf("helper failure affected other tools: tools=%d err=%v", len(tools), err)
	}
	for _, tool := range tools {
		if tool.Close != nil {
			if err := tool.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if data, err := os.ReadFile(helper + ".calls"); err != nil || string(data) != "discover\ninitialize\n" {
		t.Fatalf("expected a single retry, got %q, %v", data, err)
	}
	if err := os.WriteFile(helper+".recover", nil, 0600); err != nil {
		t.Fatal(err)
	}
	inv.Run.Turn = protocol.NewTurnID()
	tools, err = host.ConnectComputerMCP(ctx, inv, catalog)
	if err != nil || len(tools) != 1 || tools[0].Definition.Name != "desktop_snapshot" {
		t.Fatalf("retry failed to recover: tools=%d err=%v", len(tools), err)
	}
	if err := tools[0].Close(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(helper + ".calls"); err != nil || string(data) != "discover\ninitialize\ndiscover\ninitialize\n" {
		t.Fatalf("unexpected helper requests: %q, %v", data, err)
	}
	cancel()
	if _, err = host.ConnectComputerMCP(ctx, inv, catalog); err == nil || !strings.Contains(err.Error(), "cancel") {
		t.Fatal("cancellation was lost")
	}
}

func TestComputerStartupOnlySkipsAvailability(t *testing.T) {
	unavailable := &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: mcp.StdioHandshakeExit}
	for _, e := range []error{context.Canceled, context.DeadlineExceeded, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied}, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown}, errors.New("release failed")} {
		if computerStartupUnavailable(errors.Join(unavailable, e)) || computerStartupUnavailable(errors.Join(e, unavailable)) {
			t.Fatalf("lost %v", e)
		}
	}
}
