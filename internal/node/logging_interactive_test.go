package node

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNativeInteractiveDiagnostics(t *testing.T) {
	closeLog, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "host")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLog)
	node := &Node{profile: &Profile{}, logs: true}
	run := func(module, action, phase, code string) {
		cmd := protocol.Command{Kind: protocol.CallNativeModule, Data: &protocol.NativeModuleCall{
			Module: module, Action: action, Scope: protocol.NativeModuleScopeProfile,
		}}
		if !cmd.Durable() {
			t.Fatalf("missing durable admission for %s", action)
		}
		span := node.commandSpan(node.ID(), protocol.NewRequest(node.ID(), cmd))
		span.Record(logging.Admitted)
		span.Finish(phase, code, false)
	}
	for _, action := range []string{"input_terminal", "resize_terminal", "set_terminal_appearance"} {
		run("terminal", action, logging.Completed, "")
	}
	run("terminal", "resize_terminal", logging.Failed, "unavailable")
	run("terminal", "close_terminal", logging.Completed, "")
	run("other", "input_terminal", logging.Completed, "")
	path, err := logging.CurrentFile()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := string(data)
	if strings.Count(lines, "\n") != 7 || strings.Count(lines, "operation=resize_terminal") != 1 ||
		!strings.Contains(lines, "phase=failed") || !strings.Contains(lines, "code=unavailable") ||
		strings.Count(lines, "operation=close_terminal") != 3 || strings.Count(lines, "operation=input_terminal") != 3 {
		t.Fatalf("unexpected native module log:\n%s", lines)
	}
}
