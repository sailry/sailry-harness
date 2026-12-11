package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// packageTool is a captured package tool as the Node builds it: the alias is
// its identity, and Deferred carries the manifest's initial flag.
func packageTool(owner, name string, operation protocol.ToolOperation, initial bool, run func(context.Context, canonical.ToolRequest) ToolResult) Tool {
	tool := objectTool(operations.Alias(owner, name), true, true, run)
	tool.Deferred = !initial
	tool.Binding = &store.ApprovalBinding{Owner: protocol.PluginReference{Name: owner}, Tool: tool.Definition.Name}
	if operation != "" {
		tool.Binding.Operation = &operation
	}
	return tool
}

func offeredNames(call fantasy.Call) []string {
	var names []string
	for _, tool := range call.Tools {
		names = append(names, tool.GetName())
	}
	return names
}

func promptText(call fantasy.Call) string {
	var text strings.Builder
	for _, message := range call.Prompt {
		for _, part := range message.Content {
			if value, ok := fantasy.AsMessagePart[fantasy.TextPart](part); ok {
				text.WriteString(value.Text + "\n")
			}
			if value, ok := fantasy.AsMessagePart[fantasy.ToolResultPart](part); ok {
				if output, ok := value.Output.(fantasy.ToolResultOutputContentText); ok {
					text.WriteString(output.Text + "\n")
				}
			}
		}
	}
	return text.String()
}

func TestCoreCommandAliases(t *testing.T) {
	t.Parallel()
	const name = "write_command"
	legacy := operations.Alias("commands", name)
	other := operations.Alias("other", name)
	operation := protocol.ToolOperationWriteCommand
	native := objectTool(name, false, false, nil)
	native.Binding = &store.ApprovalBinding{Tool: name, Operation: &operation}
	native.LegacyPackage = "commands"
	tools := []Tool{native, packageTool("other", name, operation, false, nil)}
	names := captureExposure(tools, []string{legacy})
	if names.name(legacy) != name || names.alias(legacy) != name || names.alias(name) != name || names.name(other) != other {
		t.Fatalf("unexpected tool alias mapping: %v %v", names.forward, names.reverse)
	}
	selector := protocol.PluginConversationTool{Kind: "package", Data: &protocol.PluginConversationToolPackagePayload{Package: "commands", Name: name}}
	if !roleToolMatches(selector, native, legacyToolAliases(tools)) || roleToolMatches(selector, tools[1], legacyToolAliases(tools)) {
		t.Fatal("the legacy role selector did not bind exclusively to the core command tool")
	}
	if !toolLoaded([]string{legacy}, native, names) || toolLoaded([]string{other}, native, names) {
		t.Fatal("the core command did not preserve the saved discovery state")
	}
	t.Run("alias not offered in captured context", func(t *testing.T) {
		native.LegacyPackage = ""
		tools[0] = native
		names := captureExposure(tools, []string{legacy})
		request := canonical.ToolRequest{ID: "old-alias", Name: legacy}
		names.restoreCall(&request)
		if request.Name != legacy || findTool(tools, request.Name) != nil || toolLoaded([]string{legacy}, native, names) ||
			roleToolMatches(selector, native, legacyToolAliases(tools)) {
			t.Fatal("an unclaimed package alias resolved to core command authority")
		}
	})
}

func TestToolSelectionAndNames(t *testing.T) {
	t.Parallel()
	done := func(context.Context, canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"ok": true}}
	}
	remote := func(owner, server, name string) Tool {
		tool := objectTool(mcp.Alias(owner, server, name), true, true, done)
		tool.Deferred = true
		tool.Binding = &store.ApprovalBinding{Owner: protocol.PluginReference{Name: owner}, Tool: tool.Definition.Name}
		tool.Exposed = MCPToolName(server, name)
		return tool
	}
	t.Run("core tools start visible under declared names and the rest are listed", func(t *testing.T) {
		t.Parallel()
		var read atomic.Int32
		tools := []Tool{
			packageTool("files", "read_file", protocol.ToolOperationReadFile, false, func(context.Context, canonical.ToolRequest) ToolResult {
				read.Add(1)
				return ToolResult{Value: map[string]any{"ok": true}}
			}),
			packageTool("files", "delete_file", protocol.ToolOperationDeleteFile, false, done),
			packageTool("commands", "run_command", protocol.ToolOperationRunCommand, false, done),
			packageTool("memory", "save_memory", "", true, done),
			packageTool("goals", "create_goal", "", false, done),
			remote("github", "github", "run trigger"),
		}
		model := &scriptedModel{scripts: []script{
			response(call("read", "read_file", `{}`), call("find", "tool_search", `{"query":"select:delete_file,mcp__github__run_trigger"}`), finish()),
			response(text("Final answer"), finish()),
		}}
		fixture := newFixture(t, model, tools...)
		fixture.start()
		fixture.waitRun(fixture.submit("Read the file"), protocol.ConversationStatusCompleted)
		if read.Load() != 1 {
			t.Fatalf("declared name did not reach its tool: %d calls", read.Load())
		}
		first := offeredNames(model.calls[0])
		for _, name := range []string{"read_file", "run_command", "save_memory", "read_tool_output", "tool_search", "set_session_title", "ask_user", "spawn_agent", "guide_agent", "wait_agent", "stop_agent", "list_subagents"} {
			if !slices.Contains(first, name) {
				t.Errorf("first request lacks %q: %v", name, first)
			}
		}
		for _, name := range first {
			if strings.HasPrefix(name, "plugin_") || strings.HasPrefix(name, "mcp_") || slices.Contains([]string{"delete_file", "create_goal", "list_sessions", "read_session", "search_session"}, name) {
				t.Errorf("first request offers %q", name)
			}
		}
		if context := promptText(model.calls[0]); !strings.Contains(context, "Deferred tools\ncreate_goal, delete_file, list_sessions, mcp__github__run_trigger, read_session, run_tool_pipeline, search_session\n") {
			t.Fatalf("deferred names are not listed:\n%s", context)
		}
		// Loaded tools are described under their declared names in context;
		// the declarations stay those of the first request.
		if second := offeredNames(model.calls[1]); !slices.Equal(second, first) {
			t.Fatalf("discovery changed the declarations: %v", second)
		}
		if context := promptText(model.calls[1]); !strings.Contains(context, `<loaded-tool name="delete_file">`) || !strings.Contains(context, `<loaded-tool name="mcp__github__run_trigger">`) || strings.Contains(context, `<loaded-tool name="create_goal">`) {
			t.Fatalf("discovery did not load the selected tools:\n%s", context)
		}
		// The history a model reads uses the names it called.
		var called []string
		for _, message := range model.calls[1].Prompt {
			for _, part := range message.Content {
				if value, ok := fantasy.AsMessagePart[fantasy.ToolCallPart](part); ok {
					called = append(called, value.ToolName+" "+value.Input)
				}
			}
		}
		if len(called) != 2 || called[0] != "read_file {}" || !strings.Contains(called[1], "select:delete_file,mcp__github__run_trigger") {
			t.Fatalf("history calls=%v", called)
		}
		if result := promptText(model.calls[1]); !strings.Contains(result, `"name":"delete_file"`) || !strings.Contains(result, `"name":"mcp__github__run_trigger"`) || strings.Contains(result, "plugin_") {
			t.Fatalf("discovery result names:\n%s", result)
		}
		// Records, loaded tools and discovery keep the canonical aliases.
		state := fixture.state()
		for _, alias := range []string{operations.Alias("files", "delete_file"), mcp.Alias("github", "github", "run trigger")} {
			if !slices.Contains(state.LoadedTools, alias) {
				t.Errorf("loaded tools %v lack %q", state.LoadedTools, alias)
			}
		}
		stored := map[string]string{}
		for _, record := range state.Records {
			if message := record.Message(); message != nil {
				for _, block := range message.Content {
					if request, ok := block.Data.(*canonical.ToolRequest); ok {
						stored[request.ID] = request.Name + " " + string(request.Arguments)
					}
				}
			}
		}
		if stored["read"] != operations.Alias("files", "read_file")+" {}" || !strings.Contains(stored["find"], "select:"+operations.Alias("files", "delete_file")+","+mcp.Alias("github", "github", "run trigger")) {
			t.Fatalf("stored calls=%v", stored)
		}
	})
	t.Run("a child inherits parent tools and a listed role defers nothing", func(t *testing.T) {
		fixture, x := delegationFixture(t)
		fixture.r.tools = []Tool{
			packageTool("files", "read_file", protocol.ToolOperationReadFile, false, done),
			packageTool("files", "delete_file", protocol.ToolOperationDeleteFile, false, done),
			packageTool("memory", "search_memory", "", true, done),
			{Definition: fantasy.FunctionTool{Name: "apply_team"}, Deferred: true},
		}
		if err := fixture.r.captureTools(x); err != nil {
			t.Fatal(err)
		}
		x.parentTools = captureInheritedTools(x.tools)
		delegation := &protocol.Delegation{}
		x.inv.Session.Delegation = &delegation
		fixture.r.tools = append(fixture.r.tools, packageTool("fixture", "child_only", protocol.ToolOperationReadFile, true, done))
		capture := func(role *protocol.RoleProfile) (visible, deferred []string, err error) {
			x.inv.ChildRole = role
			if err = fixture.r.captureTools(x); err != nil {
				return nil, nil, err
			}
			for _, tool := range x.tools {
				if tool.Deferred {
					deferred = append(deferred, tool.Definition.Name)
				} else {
					visible = append(visible, tool.Definition.Name)
				}
			}
			return visible, deferred, nil
		}
		visible, deferred, err := capture(nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(visible, []string{"read_tool_output", manageContextToolName, operations.Alias("files", "read_file"), operations.Alias("memory", "search_memory"), "tool_search", callToolName}) ||
			!slices.Equal(deferred, []string{"list_sessions", "read_session", "search_session", runToolPipelineToolName, operations.Alias("files", "delete_file")}) {
			t.Fatalf("default child visible=%v deferred=%v", visible, deferred)
		}
		selection := func(kind string, data any) protocol.PluginConversationTool {
			return protocol.PluginConversationTool{Kind: kind, Data: data}
		}
		listed := []protocol.PluginConversationTool{selection("package", &protocol.PluginConversationToolPackagePayload{Package: "files", Name: "delete_file"}), selection("builtin", &protocol.PluginConversationToolBuiltinPayload{Name: "list_sessions"})}
		visible, deferred, err = capture(&protocol.RoleProfile{Tools: &listed})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(visible, []string{"list_sessions", "read_tool_output", operations.Alias("files", "delete_file")}) || len(deferred) != 0 {
			t.Fatalf("listed child visible=%v deferred=%v", visible, deferred)
		}
		legacyPlan := []protocol.PluginConversationTool{selection("package", &protocol.PluginConversationToolPackagePayload{Package: "progress", Name: operations.UpdatePlanTool})}
		visible, deferred, err = capture(&protocol.RoleProfile{Tools: &legacyPlan})
		if err != nil || !slices.Equal(visible, []string{operations.UpdatePlanTool, "read_tool_output"}) || len(deferred) != 0 {
			t.Fatalf("legacy plan selector visible=%v deferred=%v error=%v", visible, deferred, err)
		}
		for _, unavailable := range []protocol.PluginConversationTool{
			selection("builtin", &protocol.PluginConversationToolBuiltinPayload{Name: "list_subagents"}),
			selection("builtin", &protocol.PluginConversationToolBuiltinPayload{Name: "ask_user"}),
			selection("builtin", &protocol.PluginConversationToolBuiltinPayload{Name: "set_session_title"}),
			selection("builtin", &protocol.PluginConversationToolBuiltinPayload{Name: "apply_team"}),
			selection("package", &protocol.PluginConversationToolPackagePayload{Package: "fixture", Name: "child_only"}),
		} {
			tools := []protocol.PluginConversationTool{unavailable}
			_, _, err = capture(&protocol.RoleProfile{Tools: &tools})
			var failure *protocol.Fault
			if !errors.As(err, &failure) || failure.Code != protocol.ErrorCodeNotConfigured || failure.Message != "role references an unavailable tool" {
				t.Fatalf("a role gave %v to a child: %v", unavailable.Data, err)
			}
		}
	})
	t.Run("collisions keep an unambiguous name", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("s", 40)
		tools := []Tool{
			packageTool("first", "read", protocol.ToolOperationReadFile, false, done),
			packageTool("second", "read", protocol.ToolOperationReadFile, false, done),
			packageTool("third", "ask_user", protocol.ToolOperationReadFile, false, done),
			packageTool("third", "earlier", protocol.ToolOperationReadFile, false, done),
			packageTool("third", "bad name", protocol.ToolOperationReadFile, false, done),
			packageTool("third", "write", protocol.ToolOperationWriteFile, false, done),
			objectTool("ask_user", false, false, done),
			remote("one", "service", "read"),
			remote("two", "service", "read"),
			remote("one", long, long),
			remote("one", "service", "write"),
		}
		names := captureExposure(tools, []string{"earlier"})
		for _, alias := range []string{operations.Alias("first", "read"), operations.Alias("second", "read"), operations.Alias("third", "ask_user"), operations.Alias("third", "earlier"), operations.Alias("third", "bad name")} {
			if names.name(alias) != alias {
				t.Errorf("%q is exposed as %q", alias, names.name(alias))
			}
		}
		if names.name(operations.Alias("third", "write")) != "write" || names.alias("write") != operations.Alias("third", "write") {
			t.Fatal("a unique declared name is not exposed")
		}
		one, two := names.name(mcp.Alias("one", "service", "read")), names.name(mcp.Alias("two", "service", "read"))
		if one == two || !strings.HasPrefix(one, "mcp__service__read_") || !strings.HasPrefix(two, "mcp__service__read_") || len(one) != len("mcp__service__read_")+toolHashChars {
			t.Fatalf("equal MCP names are not separated: %q %q", one, two)
		}
		if name := names.name(mcp.Alias("one", long, long)); len(name) != maxToolName || !providerToolName(name) || names.alias(name) != mcp.Alias("one", long, long) {
			t.Fatalf("overlong MCP name=%q", name)
		}
		if names.name(mcp.Alias("one", "service", "write")) != "mcp__service__write" {
			t.Fatal("a unique MCP name is not exposed")
		}
		for _, tool := range tools {
			if name := names.name(tool.Definition.Name); !providerToolName(name) && name != operations.Alias("third", "bad name") {
				t.Errorf("%q breaks the provider name rule", name)
			}
		}
	})
	t.Run("request and response cross the boundary without touching records", func(t *testing.T) {
		t.Parallel()
		alias := operations.Alias("files", "read_file")
		names := captureExposure([]Tool{packageTool("files", "read_file", protocol.ToolOperationReadFile, false, done)}, nil)
		request := canonical.ToolRequest{ID: "a", Name: alias, Arguments: json.RawMessage(`{}`)}
		failed := canonical.ToolRequest{ID: "b", Name: alias, Arguments: json.RawMessage(`{}`), Error: &canonical.ToolError{Message: "malformed"}}
		record := canonical.NewRecord(protocol.NewTurnID(), "message", canonical.NewMessage(canonical.Assistant,
			canonical.Block{Index: 0, Kind: "tool_request", Data: &request}, canonical.Block{Index: 1, Kind: "tool_request", Data: &failed}), manualNow())
		answer := canonical.NewRecord(record.Turn, "message", canonical.NewMessage(canonical.User,
			canonical.Block{Index: 0, Kind: "tool_response", Data: &canonical.ToolResponse{ID: "a", Name: alias}}), manualNow())
		records, tools, schemas := names.request([]canonical.Record{record, answer}, []fantasy.FunctionTool{{Name: alias}, {Name: "ask_user"}}, map[string]json.RawMessage{alias: json.RawMessage(`{}`)})
		sent := records[0].Message().Content
		if sent[0].Data.(*canonical.ToolRequest).Name != "read_file" || sent[1].Data.(*canonical.ToolRequest).Name != alias || records[1].Message().Content[0].Data.(*canonical.ToolResponse).Name != "read_file" {
			t.Fatalf("history names=%+v", sent)
		}
		if tools[0].Name != "read_file" || tools[1].Name != "ask_user" || schemas["read_file"] == nil || len(schemas) != 1 {
			t.Fatalf("declarations=%v schemas=%v", tools, schemas)
		}
		if request.Name != alias || record.Message().Content[0].Data.(*canonical.ToolRequest).Name != alias {
			t.Fatal("the stored record was renamed")
		}
		received := []canonical.Block{{Kind: "tool_request", Data: &canonical.ToolRequest{ID: "c", Name: "read_file"}}, {Kind: "tool_request", Data: &canonical.ToolRequest{ID: "d", Name: "unknown"}}}
		names.restore(received)
		if received[0].Data.(*canonical.ToolRequest).Name != alias || received[1].Data.(*canonical.ToolRequest).Name != "unknown" {
			t.Fatalf("restored names=%+v", received)
		}
	})
}

// TestDispatchedCallsKeepCanonicalNames covers the model boundary of
// call_tool: a response naming a captured tool by its declared name becomes
// that tool's canonical call, and history shows an undeclared tool's call as
// the call_tool call that ran it.
func TestDispatchedCallsKeepCanonicalNames(t *testing.T) {
	t.Parallel()
	deleteFile := packageTool("files", "delete_file", protocol.ToolOperationDeleteFile, false, nil)
	alias := deleteFile.Definition.Name
	names := captureExposure([]Tool{deleteFile, jsonTool("tool_search", "", `{"type":"object"}`, true, true, nil), callTool()}, nil)
	for input, want := range map[string]string{
		`{"name":"delete_file","arguments":{"path":"a.txt"}}`:               alias + ` {"path":"a.txt"}`,
		`{"name":"delete_file","arguments":"{\"path\":\"a.txt\"}"}`:         alias + ` {"path":"a.txt"}`,
		`{"name":"absent","arguments":{}}`:                                  callToolName + ` {"name":"absent","arguments":{}}`,
		`{"name":"delete_file","arguments":[1]}`:                            callToolName + ` {"name":"delete_file","arguments":[1]}`,
		`{"name":"call_tool","arguments":{}}`:                               callToolName + ` {"name":"call_tool","arguments":{}}`,
		`{"name":"tool_search","arguments":{"query":"select:delete_file"}}`: `tool_search {"query":"select:` + alias + `"}`,
	} {
		request := &canonical.ToolRequest{ID: "call", Name: callToolName, Arguments: json.RawMessage(input)}
		names.restore([]canonical.Block{{Kind: "tool_request", Data: request}})
		if got := request.Name + " " + string(request.Arguments); got != want {
			t.Errorf("restore(%s) = %s, want %s", input, got, want)
		}
	}
	records := []canonical.Record{
		canonical.NewRecord(protocol.TurnID{}, "message", canonical.NewMessage(canonical.Assistant,
			canonical.Block{Kind: "tool_request", Data: &canonical.ToolRequest{ID: "loaded", Name: alias, Arguments: json.RawMessage(`{"path":"a.txt"}`)}},
			canonical.Block{Index: 1, Kind: "tool_request", Data: &canonical.ToolRequest{ID: "removed", Name: "removed_tool", Arguments: json.RawMessage(`{}`)}},
		), time.Time{}),
		canonical.NewRecord(protocol.TurnID{}, "message", canonical.NewMessage(canonical.User,
			canonical.Block{Kind: "tool_response", Data: &canonical.ToolResponse{ID: "loaded", Name: alias}},
			canonical.Block{Index: 1, Kind: "tool_response", Data: &canonical.ToolResponse{ID: "removed", Name: "removed_tool"}},
		), time.Time{}),
	}
	declared := []fantasy.FunctionTool{{Name: "tool_search"}, {Name: callToolName}}
	projected, tools, _ := names.request(records, declared, nil)
	if !slices.Equal([]string{tools[0].Name, tools[1].Name}, []string{"tool_search", callToolName}) {
		t.Fatalf("declarations = %+v", tools)
	}
	var got []string
	for _, record := range projected {
		for _, block := range record.Message().Content {
			switch value := block.Data.(type) {
			case *canonical.ToolRequest:
				got = append(got, value.Name+" "+string(value.Arguments))
			case *canonical.ToolResponse:
				got = append(got, value.Name)
			}
		}
	}
	if want := []string{callToolName + ` {"name":"delete_file","arguments":{"path":"a.txt"}}`, `removed_tool {}`, callToolName, "removed_tool"}; !slices.Equal(got, want) {
		t.Fatalf("projected history = %v", got)
	}
	if stored := records[0].Message().Content[0].Data.(*canonical.ToolRequest); stored.Name != alias {
		t.Fatalf("projection changed the stored call: %+v", stored)
	}
}

func TestVisibleOperationsExposeEverydayCodingTools(t *testing.T) {
	t.Parallel()
	done := func(context.Context, canonical.ToolRequest) ToolResult {
		return ToolResult{Value: map[string]any{"ok": true}}
	}
	tools := []Tool{
		packageTool("files", "apply_patch", protocol.ToolOperationApplyChanges, false, done),
		packageTool("files", "read_file", protocol.ToolOperationReadFile, false, done),
		packageTool("commands", "run_command", protocol.ToolOperationRunCommand, false, done),
		packageTool("git", "git_status", protocol.ToolOperationInspectGit, false, done),
		packageTool("git", "git_diff", protocol.ToolOperationReadGitDiff, false, done),
		packageTool("git", "git_log", protocol.ToolOperationReadGitLog, false, done),
		packageTool("git", "git_blame", protocol.ToolOperationReadGitBlame, false, done),
	}
	model := &scriptedModel{scripts: []script{response(text("Done"), finish())}}
	fixture := newFixture(t, model, tools...)
	fixture.start()
	fixture.waitRun(fixture.submit("Check tool visibility"), protocol.ConversationStatusCompleted)
	first := offeredNames(model.calls[0])
	for _, visible := range []string{"apply_patch", "read_file", "run_command"} {
		if !slices.Contains(first, visible) {
			t.Errorf("expected everyday coding tool %q in initial declarations: %v", visible, first)
		}
	}
	for _, deferred := range []string{"git_status", "git_diff", "git_log", "git_blame"} {
		if slices.Contains(first, deferred) {
			t.Errorf("expected low-frequency tool %q to stay deferred: %v", deferred, first)
		}
	}
	context := promptText(model.calls[0])
	for _, deferred := range []string{"git_status", "git_diff", "git_log", "git_blame"} {
		if !strings.Contains(context, deferred) {
			t.Errorf("deferred catalog is missing %q:\n%s", deferred, context)
		}
	}
}
