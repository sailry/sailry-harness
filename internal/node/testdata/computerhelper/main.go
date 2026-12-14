// Command computerhelper stands in for the packaged computer helper in the
// B13 integration tests. It answers `permissions [--request]` with the
// helper's JSON envelope, refuses `session` commands and serves synthetic
// `desktop_*` tools over MCP stdio. It never touches the screen, the pointer,
// the keyboard or the system's privacy settings: its grants are the content
// of state.json beside the executable, and every invocation and tool call is
// appended to calls.log there.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type grants struct {
	Accessibility   string `json:"accessibility"`
	ScreenRecording string `json:"screen_recording"`
}

func directory() string {
	executable, err := os.Executable()
	if err != nil {
		os.Exit(70)
	}
	return filepath.Dir(executable)
}

func record(line string) {
	file, err := os.OpenFile(filepath.Join(directory(), "calls.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(71)
	}
	defer file.Close()
	fmt.Fprintln(file, line)
}

// A test may arm a barrier beside its private helper executable. Keep the
// synchronization out of tool arguments so snapshots use only window_id.
func waitAtBarrier(ctx context.Context, name, window string) error {
	if (name != "desktop_snapshot" && name != "desktop_mouse_click") || window != "w-101" {
		return nil
	}
	path := filepath.Join(directory(), "snapshot-w-101")
	for entered := false; ; entered = true {
		if _, err := os.Stat(path + ".hold"); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return err
		}
		if !entered {
			if err := os.WriteFile(path+".entered", nil, 0o600); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func main() {
	args := os.Args[1:]
	record("run " + strings.Join(args, " "))
	if len(args) == 0 {
		os.Exit(64)
	}
	switch args[0] {
	case "permissions":
		path := filepath.Join(directory(), "state.json")
		state := grants{Accessibility: "denied", ScreenRecording: "denied"}
		if body, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(body, &state)
		}
		if state.Accessibility == "malformed" {
			fmt.Println("not json")
			return
		}
		if len(args) > 1 && args[1] == "--request" {
			// The stand-in for the system prompt: every refused grant
			// becomes granted, as if the user had allowed it.
			if state.Accessibility == "denied" {
				state.Accessibility = "granted"
			}
			if state.ScreenRecording == "denied" {
				state.ScreenRecording = "granted"
			}
			body, _ := json.Marshal(state)
			if err := os.WriteFile(path, body, 0o600); err != nil {
				os.Exit(72)
			}
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": true, "command": "permissions", "data": map[string]any{
			"accessibility": map[string]string{"state": state.Accessibility}, "screen_recording": map[string]string{"state": state.ScreenRecording},
		}})
	case "session":
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": false, "command": "session", "error": map[string]string{"code": "UNSUPPORTED"}})
		os.Exit(1)
	case "mcp":
		server := sdk.NewServer(&sdk.Implementation{Name: "computer-helper-fixture", Version: "1"}, nil)
		type input struct {
			Ref      string `json:"ref_id,omitempty"`
			WindowID string `json:"window_id,omitempty"`
			XY       string `json:"xy,omitempty"`
			WindowXY string `json:"window_xy,omitempty"`
		}
		tool := func(name string, hints *sdk.ToolAnnotations) {
			sdk.AddTool(server, &sdk.Tool{Name: name, Description: "Fixture " + name, Annotations: hints},
				func(ctx context.Context, _ *sdk.CallToolRequest, value input) (*sdk.CallToolResult, any, error) {
					target := value.Ref
					if target == "" {
						target = value.WindowID
					}
					record("tool " + name + " " + target)
					if err := waitAtBarrier(ctx, name, value.WindowID); err != nil {
						return nil, nil, err
					}
					body, _ := json.Marshal(map[string]any{"ok": true, "data": map[string]string{"receipt": "fixture:" + name + ":" + target}})
					if name == "desktop_list_windows" {
						body = []byte(`{"ok":true,"data":[{"id":"w-101"},{"id":"w-102"}]}`)
					}
					if value.Ref == "stale" {
						body = []byte(`{"ok":false,"error":{"code":"STALE_REF"}}`)
					}
					return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(body)}}}, nil, nil
				})
		}
		// The pinned native helper omits annotations even for observations.
		tool("desktop_list_windows", nil)
		tool("desktop_find", nil)
		tool("desktop_mouse_click", nil)
		tool("desktop_snapshot", &sdk.ToolAnnotations{ReadOnlyHint: true})
		tool("desktop_click", nil)
		tool("desktop_get", nil)
		if err := server.Run(context.Background(), &sdk.StdioTransport{}); err != nil {
			os.Exit(1)
		}
	default:
		os.Exit(64)
	}
}
