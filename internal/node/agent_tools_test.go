package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	ocrnode "github.com/sailry/sailry-harness/modules/ocr/node"
)

// agentToolScript is a fake model whose calls for each request come from the
// running subtest. It records the offered tools, the context and every result.
type agentToolScript struct {
	fantasy.LanguageModel
	mu      sync.Mutex
	offered [][]string
	prompts []string
	results map[string]string
	plan    func(step int, results map[string]string) [][3]string
}

// declaredToolName is the name a model reads for a package tool's alias when
// no other captured tool declares the same name.
func declaredToolName(alias string) string {
	if rest, found := strings.CutPrefix(alias, "plugin_"); found && len(rest) > 17 && rest[16] == '_' {
		return rest[17:]
	}
	return alias
}

func (script *agentToolScript) reset(plan func(int, map[string]string) [][3]string) {
	script.mu.Lock()
	defer script.mu.Unlock()
	script.offered, script.prompts, script.results, script.plan = nil, nil, map[string]string{}, plan
}

var loadedToolPattern = regexp.MustCompile(`<loaded-tool name="([^"]+)">`)

// callableTools lists the tools a request lets the model call: its
// declarations, then the loaded deferred tools its context describes, which
// the model runs through call_tool without a change to the declarations.
func callableTools(call fantasy.Call) []string {
	var names []string
	for _, tool := range call.Tools {
		names = append(names, tool.GetName())
	}
	for _, message := range call.Prompt {
		for _, part := range message.Content {
			if text, found := fantasy.AsMessagePart[fantasy.TextPart](part); found {
				for _, match := range loadedToolPattern.FindAllStringSubmatch(text.Text, -1) {
					if !slices.Contains(names, match[1]) {
						names = append(names, match[1])
					}
				}
			}
		}
	}
	return names
}

func (script *agentToolScript) Stream(_ context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	script.mu.Lock()
	script.offered = append(script.offered, callableTools(call))
	var prompt strings.Builder
	for _, message := range call.Prompt {
		for _, part := range message.Content {
			if text, found := fantasy.AsMessagePart[fantasy.TextPart](part); found {
				prompt.WriteString(text.Text + "\n")
			}
			if result, found := fantasy.AsMessagePart[fantasy.ToolResultPart](part); found {
				if text, found := fantasy.AsToolResultOutputType[fantasy.ToolResultOutputContentText](result.Output); found {
					script.results[result.ToolCallID] = text.Text
				}
			}
		}
	}
	script.prompts = append(script.prompts, prompt.String())
	calls := script.plan(len(script.offered), script.results)
	script.mu.Unlock()
	return func(yield func(fantasy.StreamPart) bool) {
		for _, call := range calls {
			if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ID: call[0], ToolCallName: call[1], ToolCallInput: call[2]}) {
				return
			}
		}
		if len(calls) == 0 && !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, ID: "answer", Delta: "Done"}) {
			return
		}
		yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
	}, nil
}

// TestAgentManagementTools runs real turns in which the model discovers and
// calls the plugin, MCP and skill managers, the role and team catalog tools,
// a package's roles.* operations and the native OCR tools through historical aliases.
func TestAgentManagementTools(t *testing.T) {
	t.Parallel()
	script := &agentToolScript{}
	environment := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	assembly := hostassembly.Harness()
	// Exercise the legacy management tools even in the API-only preset.
	for i, m := range assembly.Modules {
		if m.ID() == "ocr" {
			assembly.Modules[i] = ocrnode.Module()
		}
	}
	var processMu sync.Mutex
	var processCalls []process.Launch
	node, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{
		Assembly: assembly, MCP: fixtureMCPOptions(), Environment: &environment, Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil },
		Process: process.Options{After: func(time.Duration) <-chan time.Time { return make(chan time.Time) }, Run: func(_ context.Context, launch process.Launch, _ func(protocol.ProcessOutputOutputStream, []byte), _ <-chan []byte) (protocol.ProcessCompletion, error) {
			processMu.Lock()
			processCalls = append(processCalls, launch)
			processMu.Unlock()
			return protocol.ProcessCompletion{}, errors.New("management tools must not launch a process")
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer node.Stop(context.Background())
	installLegacyFilesFixture(t, node, 0)
	for _, name := range []string{"brief", "goals", "commands", "retained-mcp"} {
		installPluginFixture(t, node, name)
	}
	fixture := t.TempDir()
	if err := os.WriteFile(filepath.Join(fixture, "plugin.json"), []byte(`{"$schema":"`+plugins.ManifestSchema+`","name":"roles-fixture","version":"0.1.0","extensions":{"dev.sailry.platform":{"api_version":"v1","actions":["roles.read","roles.write"],"tools":[{"name":"roster","operation":"roles.list"},{"name":"keep","operation":"roles.save"},{"name":"drop","operation":"roles.remove"},{"name":"assign","operation":"roles.apply"}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	flows := t.TempDir()
	for name, body := range map[string]string{
		"plugin.json":                 `{"$schema":"` + plugins.ManifestSchema + `","name":"flow-fixture","version":"0.1.0","extensions":{"dev.sailry.platform":{"api_version":"v1","scope":"host","actions":["files.read","files.write"],"host":{"entry":"dev.sailry.platform/main.js","resources":["dev.sailry.platform/main.js"],"handlers":["step"]},"tools":[{"name":"rewrite","description":"Rewrite a file in steps","handler":{"name":"step","flow":{"operations":["files.read"]},"parameters":{"type":"object"}}}]}}}`,
		"dev.sailry.platform/main.js": `export function step(input){return input.step===0?{call:{operation:"files.write",arguments:{path:"flow.txt",text:"flow",expected_revision:null}}}:{result:{done:true}};}`,
	} {
		filename := filepath.Join(flows, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, source := range map[string]string{"roles-fixture": fixture, "flow-fixture": flows} {
		info, err := node.plugins.manager.Install(t.Context(), source, "", name)
		if err != nil || len(info.Issues) != 0 || info.Extension == nil {
			t.Fatalf("%s is invalid: %+v, %v", name, info.Issues, err)
		}
		if name == "flow-fixture" {
			// Installation refuses a flow that declares a workspace change.
			// This record is one stored before that rule: it still does.
			flow := info.Extension.Tools[0].Handler.Flow
			flow.Operations = append(flow.Operations, protocol.ToolOperationWriteFile)
		}
		if err := node.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
			_, err := store.InstallPlugin(t.Context(), db, info, 0, true)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Revision, provider.Enabled, provider.Name = protocol.NewProviderID(), 1, true, "Fixture"
	provider.Api, provider.Authentication, provider.Endpoint, provider.DefaultModel = protocol.ConversationModelApiChatCompletions, protocol.AuthenticationApiKey, "http://fixture.invalid/v1", "fixture"
	selected := protocol.DefaultConversationModel()
	selected.ID, selected.Context, selected.Output, selected.Tools = "fixture", 32000, 8000, true
	provider.Models = []protocol.ConversationModel{selected}
	if err := node.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
		body, err := json.Marshal(map[string]any{"id": provider.ID, "provider": provider, "listed": true, "authorizations": map[string]any{}, "quota": nil})
		if err != nil {
			return err
		}
		_, err = db.ExecContext(t.Context(), "INSERT INTO providers(id,body) VALUES(?1,?2)", provider.ID.String(), body)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := commandFixture(t, node, protocol.Command{Kind: "create_project", Data: protocol.ProjectsDraft{
		Name: "Management tools", Path: root, Source: protocol.ProjectsSource{Kind: "local"}, Appearance: protocol.DefaultProjectsAppearance(),
	}}).Data.(protocol.Project)
	subscription, err := node.Subscribe(t.Context(), node.ID(), protocol.Topic{Kind: "node"})
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()

	managers := []string{"manage_skills", "manage_mcp", "manage_plugins"}
	catalog := []string{"list_agents", "add_agent", "edit_agent", "delete_agent", "apply_agents", "list_teams", "add_team", "edit_team", "delete_team", "apply_team"}
	roles := func(name string) string { return operations.Alias("roles-fixture", name) }
	ocr := func(name string) string { return operations.Alias("files", name) }
	scoped := []string{roles("roster"), roles("keep"), roles("drop"), roles("assign"), ocr("list_ocr_models"), ocr("install_ocr_model"), ocr("uninstall_ocr_model")}
	// tool_search loads at most eight tools per call.
	all := slices.Concat(managers, catalog, scoped)
	var discover [][3]string
	for index, names := range [][]string{all[:8], all[8:16], all[16:]} {
		discover = append(discover, [3]string{"discover-" + string(rune('a'+index)), "tool_search", `{"limit":8,"query":"select:` + strings.Join(names, ",") + `"}`})
	}
	field := func(t *testing.T, results map[string]string, call string, path ...string) string {
		t.Helper()
		var value any
		decoder := json.NewDecoder(strings.NewReader(results[call]))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			t.Fatalf("%s result %q is not JSON: %v", call, results[call], err)
		}
		for _, key := range path {
			object, valid := value.(map[string]any)
			if !valid {
				t.Fatalf("%s result %q has no %v", call, results[call], path)
			}
			value = object[key]
		}
		switch value := value.(type) {
		case string:
			return value
		case json.Number:
			return value.String()
		}
		t.Fatalf("%s result %q has no scalar %v", call, results[call], path)
		return ""
	}
	// turn submits one message and settles it, resolving every pending
	// approval with decide. It returns the approvals the turn recorded.
	turn := func(t *testing.T, mode protocol.WorkMode, permission protocol.Permission, decide func(protocol.ConversationApproval) string, plan func(int, map[string]string) [][3]string) (protocol.Session, []protocol.ConversationApproval, protocol.ConversationHistory) {
		t.Helper()
		script.reset(plan)
		config := protocol.DefaultSessionConfig()
		config.Provider, config.Model, config.Mode, config.Permission = provider.ID, "fixture", mode, permission
		session := commandFixture(t, node, protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Project: &project.ID, Config: &config}}).Data.(protocol.Session)
		commandFixture(t, node, protocol.Command{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{
			Session: session.ID, ExpectedRevision: session.Revision, Message: protocol.ConversationInput{Text: "Manage the catalog"},
		}})
		for {
			var history protocol.ConversationHistory
			if err := node.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
				var err error
				history, err = store.ReadConversation(t.Context(), db, session.ID, nil, 100)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			for _, approval := range history.Page.Approvals {
				if approval.State == protocol.ConversationApprovalStatePending {
					commandFixture(t, node, protocol.Command{Kind: "resolve_approval", Data: protocol.CommandResolveApprovalPayload{Session: session.ID, Approval: approval.ID, Decision: protocol.ConversationDecision{Kind: decide(approval)}}})
				}
			}
			for _, run := range history.Page.Runs {
				switch run.Status {
				case protocol.ConversationStatusCompleted:
					return session, history.Page.Approvals, history
				case protocol.ConversationStatusFailed, protocol.ConversationStatusInterrupted, protocol.ConversationStatusCancelled:
					t.Fatalf("management turn failed: %+v", run)
				}
			}
			if _, err := subscription.Next(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	expect := func(t *testing.T, results map[string]string, expected map[string][]string) {
		t.Helper()
		for call, fragments := range expected {
			for _, fragment := range fragments {
				if !strings.Contains(results[call], fragment) {
					t.Errorf("%s result %.300q omits %s", call, results[call], fragment)
				}
			}
		}
	}
	expectCodes := func(t *testing.T, history protocol.ConversationHistory, expected map[string]protocol.ErrorCode) {
		t.Helper()
		actual := make(map[string]protocol.ErrorCode)
		for _, entry := range history.Page.Entries {
			for _, part := range entry.Parts {
				if value, ok := part.Data.(*protocol.ConversationPartToolResultPayload); ok && value.ID != nil && value.Summary != nil && value.Summary.Failure != nil && value.Summary.Failure.Code != nil {
					actual[*value.ID] = *value.Summary.Failure.Code
				}
			}
		}
		for call, code := range expected {
			if actual[call] != code {
				t.Errorf("%s history has error code %q, want %q", call, actual[call], code)
			}
		}
	}
	unknown := strings.Repeat("a", 64)

	t.Run("patches match current contents across consecutive edits", func(t *testing.T) {
		path := filepath.Join(root, "repeated.txt")
		turn(t, protocol.WorkModeCode, protocol.PermissionFull, func(protocol.ConversationApproval) string { return "deny" }, func(step int, results map[string]string) [][3]string {
			switch step {
			case 1:
				return [][3]string{{"create", "apply_patch", `{"input":"*** Begin Patch\n*** Add File: repeated.txt\n+first\n*** End Patch"}`}}
			case 2:
				return [][3]string{{"update", "apply_patch", `{"input":"*** Begin Patch\n*** Update File: repeated.txt\n@@\n-first\n+second\n*** End Patch"}`}}
			case 3:
				return [][3]string{{"update-again", "apply_patch", `{"input":"*** Begin Patch\n*** Update File: repeated.txt\n@@\n-second\n+third\n*** End Patch"}`}}
			case 4:
				contents, err := os.ReadFile(path)
				if err != nil || string(contents) != "third\n" {
					t.Errorf("consecutive native patch results: file=%q error=%v", contents, err)
					return nil
				}
				if err = os.WriteFile(path, []byte("third\nexternal\n"), 0600); err != nil {
					t.Error(err)
					return nil
				}
				return [][3]string{{"current", "apply_patch", `{"input":"*** Begin Patch\n*** Update File: repeated.txt\n@@\n-third\n+fourth\n*** End Patch"}`}}
			case 5:
				if !strings.Contains(results["current"], "repeated.txt") {
					t.Errorf("patch result after external change: %s", results["current"])
				}
			}
			return nil
		})
		content, err := os.ReadFile(path)
		if err != nil || string(content) != "fourth\nexternal\n" {
			t.Fatalf("patch did not preserve an unrelated external line: file=%q error=%v", content, err)
		}
	})
	t.Run("mixed file patch keeps worktree receipts and revisions", func(t *testing.T) {
		name := "mixed-local.txt"
		local := filepath.Join(root, name)
		outside := filepath.Join(t.TempDir(), "mixed-external.txt")
		if err := os.WriteFile(local, []byte("before\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		patch := "*** Begin Patch\n*** Update File: " + name + "\n@@\n-before\n+after\n*** Add File: " + filepath.ToSlash(outside) + "\n+outside\n*** End Patch"
		args, err := json.Marshal(map[string]string{"input": patch})
		if err != nil {
			t.Fatal(err)
		}
		session, _, history := turn(t, protocol.WorkModeCode, protocol.PermissionFull, func(protocol.ConversationApproval) string {
			t.Fatal("full permission must not ask")
			return "deny"
		}, func(step int, _ map[string]string) [][3]string {
			switch step {
			case 1:
				return [][3]string{{"mixed-read", "read_file", `{"path":"mixed-local.txt"}`}}
			case 2:
				return [][3]string{{"mixed-patch", "apply_patch", string(args)}}
			case 3:
				return [][3]string{{"mixed-edit", "edit_file", `{"path":"mixed-local.txt","old_text":"after","new_text":"next"}`}}
			}
			return nil
		})
		for path, want := range map[string]string{local: "next\n", outside: "outside\n"} {
			if got, err := os.ReadFile(path); err != nil || string(got) != want {
				t.Errorf("file %q = %q, %v, want %q", path, got, err, want)
			}
		}
		page := commandFixture(t, node, protocol.Command{Kind: "list_file_checkpoints", Data: protocol.CommandListFileCheckpointsPayload{Session: session.ID, Turn: history.Page.Runs[0].Turn, Limit: 10}}).Data.(protocol.ConversationCheckpointPage)
		if len(page.Files) != 2 {
			t.Fatalf("checkpoint count = %d, want 2: %+v", len(page.Files), page.Files)
		}
		for _, checkpoint := range page.Files {
			if checkpoint.Path != name || files.CheckpointReceipt(checkpoint) != protocol.ConversationCheckpointReceiptWritten {
				t.Errorf("invalid worktree checkpoint: %+v", checkpoint)
			}
		}
	})
	t.Run("full permission file tools reach absolute paths outside the worktree", func(t *testing.T) {
		// A test directory on macOS is under /var, a symbolic link the tools
		// resolve; the results name the resolved path.
		outside := t.TempDir()
		resolved, err := filepath.EvalSymlinks(outside)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(outside, "outside.txt")
		canonical := filepath.ToSlash(filepath.Join(resolved, "outside.txt"))
		added := filepath.Join(outside, "nested", "added.txt")
		if err := os.WriteFile(path, []byte("one\n"), 0600); err != nil {
			t.Fatal(err)
		}
		slash := filepath.ToSlash(path)
		quoted := func(value string) string { raw, _ := json.Marshal(value); return string(raw) }
		var results map[string]string
		turn(t, protocol.WorkModeCode, protocol.PermissionFull, func(protocol.ConversationApproval) string {
			t.Fatal("full permission must not ask")
			return "deny"
		}, func(step int, current map[string]string) [][3]string {
			results = current
			switch step {
			case 1:
				return [][3]string{{"read", "read_file", `{"path":` + quoted(path) + `}`}}
			case 2:
				return [][3]string{{"edit", "edit_file", `{"path":` + quoted(path) + `,"old_text":"one","new_text":"two"}`}}
			case 3:
				patch := "*** Begin Patch\n*** Update File: " + slash + "\n@@\n-two\n+three\n*** Add File: " + filepath.ToSlash(added) + "\n+added\n*** End Patch"
				return [][3]string{{"patch", "apply_patch", `{"input":` + quoted(patch) + `}`}}
			}
			return nil
		})
		expect(t, results, map[string][]string{"read": {canonical, "one"}, "edit": {canonical}, "patch": {canonical}})
		if content, err := os.ReadFile(path); err != nil || string(content) != "three\n" {
			t.Fatalf("outside file: %q %v; results %v", content, err, results)
		}
		if content, err := os.ReadFile(added); err != nil || string(content) != "added\n" {
			t.Fatalf("added outside file: %q %v", content, err)
		}
	})
	t.Run("non-full read-only file tools inspect sibling repos while blocking writes and sensitive paths", func(t *testing.T) {
		outside := t.TempDir()
		resolved, err := filepath.EvalSymlinks(outside)
		if err != nil {
			t.Fatal(err)
		}
		siblingFile := filepath.Join(outside, "sibling.go")
		canonical := filepath.ToSlash(filepath.Join(resolved, "sibling.go"))
		if err := os.WriteFile(siblingFile, []byte("package sibling\n"), 0600); err != nil {
			t.Fatal(err)
		}
		siblingFile2 := filepath.Join(outside, "sibling2.go")
		canonical2 := filepath.ToSlash(filepath.Join(resolved, "sibling2.go"))
		if err := os.WriteFile(siblingFile2, []byte("package sibling2\n"), 0600); err != nil {
			t.Fatal(err)
		}
		relToSibling, err := filepath.Rel(root, siblingFile2)
		if err != nil {
			t.Fatal(err)
		}
		profileSecret := filepath.Join(node.profile.Ownership.Path, "secret.txt")
		if err := os.WriteFile(profileSecret, []byte("top-secret\n"), 0600); err != nil {
			t.Fatal(err)
		}
		quoted := func(value string) string { raw, _ := json.Marshal(value); return string(raw) }
		var results map[string]string
		_, _, history := turn(t, protocol.WorkModeCode, protocol.PermissionProject, func(protocol.ConversationApproval) string {
			return "deny"
		}, func(step int, current map[string]string) [][3]string {
			results = current
			if step == 1 {
				return [][3]string{
					{"read-abs", "read_file", `{"path":` + quoted(siblingFile) + `}`},
					{"read-rel", "read_file", `{"path":` + quoted(filepath.ToSlash(relToSibling)) + `}`},
					{"edit-ext", "edit_file", `{"path":` + quoted(siblingFile) + `,"old_text":"sibling","new_text":"mutated"}`},
					{"read-profile", "read_file", `{"path":` + quoted(profileSecret) + `}`},
				}
			}
			return nil
		})
		expect(t, results, map[string][]string{
			"read-abs": {canonical, "package sibling"},
			"read-rel": {canonical2, "package sibling2"},
		})
		expectCodes(t, history, map[string]protocol.ErrorCode{
			"edit-ext":     protocol.ErrorCodeInvalidRequest,
			"read-profile": protocol.ErrorCodePermissionDenied,
		})
		if content, err := os.ReadFile(siblingFile); err != nil || string(content) != "package sibling\n" {
			t.Fatalf("external file was mutated under project permission: %q %v", content, err)
		}
	})
	t.Run("full permission", func(t *testing.T) {
		var results map[string]string
		var preview struct {
			Output     protocol.ToolOutputOutputReference `json:"output"`
			Truncated  bool                               `json:"preview_truncated"`
			Bytes      int                                `json:"bytes"`
			Head       string                             `json:"head"`
			HeadBytes  int                                `json:"head_bytes"`
			Tail       string                             `json:"tail"`
			TailOffset int                                `json:"tail_offset"`
		}
		_, approvals, history := turn(t, protocol.WorkModeCode, protocol.PermissionFull, func(protocol.ConversationApproval) string {
			t.Fatal("full permission must not ask")
			return "deny"
		}, func(step int, current map[string]string) [][3]string {
			results = current
			switch step {
			case 1:
				return discover
			case 2:
				return [][3]string{
					{"plugins", "manage_plugins", `{"action":"list"}`},
					{"inspect", "manage_plugins", `{"action":"inspect","target":{"kind":"installed","name":"roles-fixture"}}`},
					{"mcp-install", "manage_mcp", `{"action":"install","name":"mcp-fixture","definition":{"type":"stdio","command":"fixture-mcp","args":["serve"],"env":["TOKEN"]}}`},
					{"skills", "manage_skills", `{"action":"list"}`},
					{"skill-uninstall", "manage_skills", `{"action":"uninstall","name":"roles-fixture","expected_revision":1}`},
					{"agents", "list_agents", `{}`},
					{"agent", "add_agent", `{"key":"reviewer","name":"Reviewer","instructions":"Review the change"}`},
					{"ocr-models", ocr("list_ocr_models"), `{}`},
					{"ocr-install", ocr("install_ocr_model"), `{"id":"` + unknown + `"}`},
					{"ocr-remove", ocr("uninstall_ocr_model"), `{"id":"` + unknown + `"}`},
				}
			case 3:
				id, revision := field(t, current, "agent", "id"), field(t, current, "agent", "revision")
				// Ten calls share a 32 KiB batch, so the OCR list exceeds the 4 KiB per-call budget.
				if err := json.Unmarshal([]byte(current["ocr-models"]), &preview); err != nil {
					t.Errorf("decode OCR preview: %v", err)
				}
				ref, _ := json.Marshal(preview.Output)
				return [][3]string{
					{"ocr-readback", "read_tool_output", `{"output":` + string(ref) + `,"offset":0}`},
					{"mcp-list", "manage_mcp", `{"action":"list"}`},
					{"mcp-inspect", "manage_mcp", `{"action":"inspect","name":"mcp-fixture"}`},
					{"mcp-update", "manage_mcp", `{"action":"update","name":"mcp-fixture","expected_revision":` + field(t, current, "mcp-install", "revision") + `,"clear_credentials":["TOKEN"]}`},
					{"plugin-remove", "manage_plugins", `{"action":"uninstall","name":"mcp-fixture","expected_revision":1}`},
					{"edit", "edit_agent", `{"id":"` + id + `","expected_revision":"` + revision + `","description":"Reviews changes"}`},
					{"stale", "edit_agent", `{"id":"` + id + `","expected_revision":"` + revision + `","description":"Stale"}`},
					{"team", "add_team", `{"key":"review","name":"Review","members":["` + id + `"]}`},
					{"teams", "list_teams", `{}`},
					{"roster", roles("roster"), `{}`},
				}
			case 4:
				id, revision := field(t, current, "edit", "id"), field(t, current, "edit", "revision")
				captured := strings.SplitN(strings.SplitN(script.prompts[0], "Captured conversation revision: ", 2)[1], ".", 2)[0]
				return [][3]string{
					{"mcp-remove", "manage_mcp", `{"action":"uninstall","name":"mcp-fixture","expected_revision":` + field(t, current, "mcp-update", "revision") + `}`},
					{"apply", "apply_agents", `{"agents":[{"id":"` + id + `","revision":"` + revision + `"}],"expected_session_revision":"` + captured + `"}`},
					{"apply-stale", "apply_agents", `{"agents":[],"expected_session_revision":"` + captured + `"}`},
				}
			case 5:
				return [][3]string{
					{"apply-team", "apply_team", `{"team":{"id":"` + field(t, current, "team", "id") + `","revision":"` + field(t, current, "team", "revision") + `"},"expected_session_revision":"` + field(t, current, "apply", "revision") + `"}`},
					{"keep", roles("keep"), `{"role":{"id":"` + field(t, current, "edit", "id") + `","revision":"` + field(t, current, "edit", "revision") + `","key":"reviewer","name":"Lead reviewer","description":"","read_only":true,"skills":[],"instructions":"Review"},"expected_revision":"` + field(t, current, "edit", "revision") + `"}`},
				}
			case 6:
				return [][3]string{
					{"assign", roles("assign"), `{"roles":[],"expected_revision":"` + field(t, current, "apply-team", "revision") + `"}`},
					{"delete-team", "delete_team", `{"id":"` + field(t, current, "team", "id") + `","expected_revision":"` + field(t, current, "team", "revision") + `"}`},
					{"drop", roles("drop"), `{"role":"` + field(t, current, "edit", "id") + `","expected_revision":"` + field(t, current, "keep", "data", "revision") + `"}`},
					{"delete-missing", "delete_agent", `{"id":"` + field(t, current, "edit", "id") + `","expected_revision":"1"}`},
				}
			}
			return nil
		})
		script.mu.Lock()
		offered, prompts := script.offered, script.prompts
		script.mu.Unlock()
		for _, name := range slices.Concat(managers, catalog, scoped[1:]) {
			// The model reads a package tool under its declared name.
			name = declaredToolName(name)
			if slices.Contains(offered[0], name) {
				t.Fatalf("%s must be deferred until discovery: %v", name, offered[0])
			}
			if !slices.Contains(offered[1], name) {
				t.Fatalf("%s was not offered after discovery: %v", name, offered[1])
			}
		}
		if !strings.Contains(prompts[0], "Catalog changes do not change this turn's roster") {
			t.Fatalf("turn context omits the captured conversation revision: %q", prompts[0])
		}
		expect(t, results, map[string][]string{
			"plugins":         {`"plugins":[`, `"name":"files"`, `"name":"roles-fixture"`, `"origin"`},
			"inspect":         {`"summary":{`, `"name":"roles-fixture"`, `"issues":[]`},
			"mcp-install":     {`"name":"mcp-fixture"`, `"standalone":true`, `"credential_slots":["TOKEN"]`, `"transport":"stdio"`},
			"skills":          {`{"skills":[]}`},
			"skill-uninstall": {"only standalone skill packages can be managed by this tool"},
			"agents":          {`{"agents":[]}`},
			"agent":           {`"key":"reviewer"`, `"revision":"1"`},
			"ocr-models":      {"read_tool_output"},
			"ocr-readback":    {`"models"`},
			"ocr-install":     {"local model is not registered"},
			"ocr-remove":      {"local model is not registered"},
			"mcp-list":        {`"servers":[`, `"name":"mcp-fixture"`},
			"mcp-inspect":     {`"command":"fixture-mcp"`, `"args":["serve"]`, `"env":["TOKEN"]`, `"unconfigured_slots":["TOKEN"]`},
			"mcp-update":      {`"name":"mcp-fixture"`, `"credential_slots":["TOKEN"]`, `"standalone":true`},
			"plugin-remove":   {"use manage_skills or manage_mcp for standalone packages"},
			"edit":            {`"description":"Reviews changes"`, `"revision":"2"`},
			"stale":           {"configuration revision changed; reload before editing"},
			"team":            {`"key":"review"`, `"revision":"1"`, `"members":["`},
			"teams":           {`"teams":[`, `"key":"review"`},
			"roster":          {`"kind":"roles"`, `"key":"reviewer"`, `"revision":"2"`},
			"mcp-remove":      {`"servers":[`, `"name":"retained-mcp"`},
			"apply":           {`"session":"`, `"roles":[{"id":"`, `"revision":"2"`},
			"apply-stale":     {"configuration revision changed; reload before editing"},
			"apply-team":      {`"team":{"id":"`, `"roles":[`},
			"keep":            {`"kind":"role"`, `"name":"Lead reviewer"`, `"revision":"3"`},
			"assign":          {`"kind":"session_roles"`, `"roles":[]`},
			"delete-team":     {`[]`},
			"drop":            {`"kind":"roles"`, `"data":[]`},
			"delete-missing":  {"role does not exist"},
		})
		if !preview.Truncated || preview.Bytes <= 4<<10 || len(results["ocr-models"]) > 4<<10 ||
			preview.Output.Call != "ocr-models" || preview.Output.Revision == "" ||
			preview.Head == "" || preview.Tail == "" || preview.HeadBytes != len(preview.Head) ||
			preview.HeadBytes >= preview.TailOffset || preview.TailOffset != preview.Bytes-len(preview.Tail) {
			t.Fatalf("invalid OCR preview: %.300q", results["ocr-models"])
		}
		// read_tool_output renders the original bytes between a range header and a JSON cursor.
		_, rest, _ := strings.Cut(results["ocr-readback"], "\n")
		if len(rest) <= preview.Bytes || rest[preview.Bytes] != '\n' {
			t.Fatalf("expected %d OCR bytes before the readback cursor: %.300q", preview.Bytes, results["ocr-readback"])
		}
		original, cursor := rest[:preview.Bytes], rest[preview.Bytes+1:]
		var footer struct {
			Output     protocol.ToolOutputOutputReference `json:"output"`
			NextOffset json.RawMessage                    `json:"next_offset"`
		}
		if err := json.Unmarshal([]byte(cursor), &footer); err != nil || footer.Output != preview.Output || string(footer.NextOffset) != "null" {
			t.Fatalf("invalid OCR readback cursor %.300q: %v", cursor, err)
		}
		if !strings.HasPrefix(original, preview.Head) || !strings.HasSuffix(original, preview.Tail) {
			t.Fatalf("OCR readback did not match the complete %d-byte result: %.300q", preview.Bytes, original)
		}
		var listing struct {
			Models []json.RawMessage `json:"models"`
		}
		if err := json.Unmarshal([]byte(original), &listing); err != nil || len(listing.Models) == 0 {
			t.Fatalf("expected a nonempty OCR model list in %.300q: %v", original, err)
		}
		expectCodes(t, history, map[string]protocol.ErrorCode{
			"skill-uninstall": protocol.ErrorCodePermissionDenied, "ocr-install": protocol.ErrorCodeNotFound,
			"ocr-remove": protocol.ErrorCodeNotFound, "plugin-remove": protocol.ErrorCodeInvalidRequest,
			"stale": protocol.ErrorCodeRevisionConflict, "apply-stale": protocol.ErrorCodeRevisionConflict, "delete-missing": protocol.ErrorCodeNotFound,
		})
		for _, call := range []string{"ocr-install", "ocr-remove"} {
			if strings.Contains(results[call], "permission_denied") {
				t.Fatalf("%s was refused instead of reaching the local model owner: %q", call, results[call])
			}
		}
		for _, approval := range approvals {
			if approval.Source != protocol.ConversationApprovalSourceFull || approval.State != protocol.ConversationApprovalStateApproved || approval.CanRemember {
				t.Fatalf("full permission approval is not automatic: %+v", approval)
			}
		}
		// Every non-read call that passed its pre-approval checks was
		// authorized: the two refused package removals fail before approval,
		// and list_agents, list_teams, the roster and the OCR listing are
		// read-only and never ask.
		// The mixed MCP manager includes a separate inspection call.
		if len(approvals) != 22 {
			t.Fatalf("full permission recorded %d approvals", len(approvals))
		}
		var named []string
		for _, entry := range history.Page.Entries {
			for _, part := range entry.Parts {
				result, ok := dispatchPayload[protocol.ConversationPartToolResultPayload](part.Data)
				if !ok || result.Name != "manage_mcp" || result.ID == nil || result.Summary == nil || result.Summary.Resolved == nil {
					continue
				}
				resolved := result.Summary.Resolved
				if result.Summary.HasDetails || resolved.Output != nil {
					t.Fatalf("successful MCP management call %q has redundant details", *result.ID)
				}
				if resolved.Input.Summary != nil && resolved.Input.Summary.Text == "mcp-fixture" {
					named = append(named, *result.ID)
				}
			}
		}
		slices.Sort(named)
		if !slices.Equal(named, []string{"mcp-inspect", "mcp-install", "mcp-remove", "mcp-update"}) {
			t.Fatalf("unexpected named MCP summaries: %v", named)
		}
		body, err := json.Marshal(history)
		if err != nil {
			t.Fatal(err)
		}
		for _, fragment := range []string{`"label":"Plugins"`, `"label":"MCP"`, `"label":"Skills"`, `"label":"Add agent"`, `"label":"Apply team"`, `"zh-CN":"列出代理"`} {
			if !strings.Contains(string(body), fragment) {
				t.Fatalf("recorded tool displays omit %s", fragment)
			}
		}
	})

	t.Run("ask permission", func(t *testing.T) {
		var results map[string]string
		_, approvals, history := turn(t, protocol.WorkModeCode, protocol.PermissionAsk, func(approval protocol.ConversationApproval) string {
			script.mu.Lock()
			defer script.mu.Unlock()
			// add_agent is approved; the next request's add_team and OCR
			// removal are refused. Only the scoped OCR operation, which has an
			// approval binding, can be remembered.
			_, added := script.results["agent"]
			if approval.Source != protocol.ConversationApprovalSourceUser || approval.CanRemember != (added && approval.Index == 1) {
				t.Fatalf("unexpected management approval: %+v", approval)
			}
			if added {
				return "deny"
			}
			return "approve"
		}, func(step int, current map[string]string) [][3]string {
			results = current
			switch step {
			case 1:
				return discover
			case 2:
				return [][3]string{{"teams", "list_teams", `{}`}, {"agent", "add_agent", `{"key":"writer","name":"Writer","instructions":"Write"}`}}
			case 3:
				return [][3]string{{"denied", "add_team", `{"key":"writers","name":"Writers"}`}, {"ocr-remove", ocr("uninstall_ocr_model"), `{"id":"` + unknown + `"}`}}
			case 4:
				// An invalid definition is refused before any approval is
				// requested: none of these calls reaches the user.
				return [][3]string{
					{"agents", "list_agents", `{}`},
					{"invalid-agent", "add_agent", `{"key":"Bad Key","name":"Invalid","instructions":"Write"}`},
					{"invalid-edit", "edit_agent", `{"id":"` + field(t, current, "agent", "id") + `","expected_revision":"` + field(t, current, "agent", "revision") + `","name":" "}`},
					{"invalid-team", "add_team", `{"key":"default","name":"Default"}`},
					{"invalid-members", "add_team", `{"key":"pair","name":"Pair","members":["` + field(t, current, "agent", "id") + `","` + field(t, current, "agent", "id") + `"]}`},
					{"invalid-keep", roles("keep"), `{"role":{"id":"` + field(t, current, "agent", "id") + `","revision":"` + field(t, current, "agent", "revision") + `","key":"Bad Key","name":"Writer","description":"","read_only":false,"skills":[],"instructions":"Write"},"expected_revision":"` + field(t, current, "agent", "revision") + `"}`},
				}
			}
			return nil
		})
		expect(t, results, map[string][]string{
			"teams":           {`{"teams":[]}`},
			"agent":           {`"key":"writer"`, `"revision":"1"`},
			"agents":          {`"key":"writer"`},
			"invalid-agent":   {"role key, name or turn limit is invalid"},
			"invalid-edit":    {"role key, name or turn limit is invalid"},
			"invalid-team":    {"team key or name is invalid"},
			"invalid-members": {"team members must be distinct"},
			"invalid-keep":    {"role key, name or turn limit is invalid"},
		})
		expectCodes(t, history, map[string]protocol.ErrorCode{
			"invalid-agent": protocol.ErrorCodeInvalidRequest, "invalid-edit": protocol.ErrorCodeInvalidRequest,
			"invalid-team": protocol.ErrorCodeInvalidRequest, "invalid-members": protocol.ErrorCodeInvalidRequest, "invalid-keep": protocol.ErrorCodeInvalidRequest,
			"denied": protocol.ErrorCodePermissionDenied, "ocr-remove": protocol.ErrorCodePermissionDenied,
		})
		if strings.Contains(results["denied"], `"key":"writers"`) || strings.Contains(results["ocr-remove"], "local model is not registered") {
			t.Fatalf("denied calls executed: %q, %q", results["denied"], results["ocr-remove"])
		}
		states := map[protocol.ConversationApprovalState]int{}
		for _, approval := range approvals {
			states[approval.State]++
		}
		// The invalid definitions of the last request asked for nothing.
		if len(approvals) != 3 || states[protocol.ConversationApprovalStateApproved] != 1 {
			t.Fatalf("ask permission recorded %+v", approvals)
		}
		teams := commandFixture(t, node, protocol.Command{Kind: "list_teams"}).Data.([]protocol.TeamProfile)
		if len(teams) != 0 {
			t.Fatalf("a denied team was created: %+v", teams)
		}
	})

	// An artifact belongs to its conversation and a package's values to the
	// package: neither asks the user at any permission level. A plain script
	// handler asks for nothing either. Only the artifact survives Plan mode.
	for _, level := range []struct {
		name       string
		mode       protocol.WorkMode
		permission protocol.Permission
	}{{"ask", protocol.WorkModeCode, protocol.PermissionAsk}, {"project", protocol.WorkModeCode, protocol.PermissionProject}, {"plan", protocol.WorkModePlan, protocol.PermissionAsk}} {
		t.Run("own storage under "+level.name, func(t *testing.T) {
			var results map[string]string
			_, approvals, _ := turn(t, level.mode, level.permission, func(approval protocol.ConversationApproval) string {
				t.Errorf("a write to own storage asked the user: %+v", approval)
				return "deny"
			}, func(step int, current map[string]string) [][3]string {
				results = current
				switch step {
				case 1:
					return [][3]string{{"discover", "tool_search", `{"limit":8,"query":"select:` + plugins.ToolAlias("brief", "write_brief") + `,` + plugins.ToolAlias("goals", "create_goal") + `,` + plugins.ToolAlias("goals", "update_goal") + `,save_memory"}`}}
				case 2:
					calls := [][3]string{
						{"brief", plugins.ToolAlias("brief", "write_brief"), `{"title":"Notes","html":"<p>Outline</p>"}`},
						{"memory", "save_memory", `{"kind":"user","title":"Editor theme","body":"Prefers a dark theme"}`},
					}
					// The goals package offers no writing tool to a planning
					// turn. Its plain update handler asks for nothing; with no
					// goal set it answers that, so no goal turns follow.
					// create_goal declares that it asks and is covered with
					// the goal loop.
					if level.mode != protocol.WorkModePlan {
						calls = append(calls, [3]string{"goal", plugins.ToolAlias("goals", "update_goal"), `{"status":"paused"}`})
					}
					return calls
				}
				return nil
			})
			planning := level.mode == protocol.WorkModePlan
			if !strings.Contains(results["brief"], `"title":"Notes"`) || strings.Contains(results["brief"], "permission_denied") {
				t.Errorf("artifact was not written: %.300q", results["brief"])
			}
			if refused := strings.Contains(results["memory"], "planning mode permits read-only tools"); refused != planning {
				t.Errorf("memory under %s returned %.300q", level.name, results["memory"])
			}
			if !planning && (strings.Contains(results["memory"], "permission_denied") || !strings.Contains(results["goal"], "No goal is set")) {
				t.Errorf("own storage was not reached: %.300q, %.300q", results["memory"], results["goal"])
			}
			// The artifact and, outside Plan, the memory transaction record
			// their storage authority; the plain goal handlers record none.
			expected := 2
			if planning {
				expected = 1
			}
			if len(approvals) != expected {
				t.Errorf("recorded %d approvals: %+v", len(approvals), approvals)
			}
			for _, approval := range approvals {
				if approval.Source != protocol.ConversationApprovalSourceStorage || approval.State != protocol.ConversationApprovalStateApproved || approval.CanRemember {
					t.Errorf("storage write was not authorized by its scope: %+v", approval)
				}
			}
		})
	}

	// A written artifact is a conversation fact: a conversation opened later
	// reads it in its snapshot, and an open one is told when the write commits.
	t.Run("an artifact reaches its conversation", func(t *testing.T) {
		write := func(title string) func(int, map[string]string) [][3]string {
			return func(step int, _ map[string]string) [][3]string {
				switch step {
				case 1:
					return [][3]string{{"discover", "tool_search", `{"limit":8,"query":"select:` + plugins.ToolAlias("brief", "write_brief") + `"}`}}
				case 2:
					return [][3]string{{"brief", plugins.ToolAlias("brief", "write_brief"), `{"title":"` + title + `","html":"<p>Outline</p>"}`}}
				}
				return nil
			}
		}
		session, _, _ := turn(t, protocol.WorkModeCode, protocol.PermissionAsk, func(approval protocol.ConversationApproval) string {
			t.Errorf("an artifact write asked the user: %+v", approval)
			return "deny"
		}, write("First"))
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		stream, err := node.subscribeConversation(ctx, session.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		update, err := stream.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, ok := update.Data.(protocol.ConversationSnapshot)
		if !ok || len(snapshot.Artifacts.Items) != 1 || snapshot.Artifacts.Items[0].Title != "First" || snapshot.Artifacts.Items[0].Session != session.ID {
			t.Fatalf("the snapshot lists artifacts %+v", update.Data)
		}
		script.reset(write("Second"))
		current := commandFixture(t, node, protocol.Command{Kind: "read_session", Data: protocol.CommandReadSessionPayload{Session: session.ID}}).Data.(protocol.Session)
		commandFixture(t, node, protocol.Command{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{
			Session: session.ID, ExpectedRevision: current.Revision, Message: protocol.ConversationInput{Text: "Write another"},
		}})
		var written []protocol.ArtifactSummary
		for finished := false; !finished; {
			update, err := stream.Next(ctx)
			if err != nil {
				t.Fatalf("the conversation ended after artifacts %+v: %v", written, err)
			}
			if update.Kind != "conversation_frame" {
				t.Fatalf("unexpected conversation update %+v", update)
			}
			// The frame is read as a controller reads it from the wire.
			body, err := json.Marshal(update.Data)
			if err != nil {
				t.Fatal(err)
			}
			var frame protocol.ConversationFrame
			if err = json.Unmarshal(body, &frame); err != nil {
				t.Fatal(err)
			}
			switch value := frame.Change.Data.(type) {
			case *protocol.ArtifactSummary:
				written = append(written, *value)
			case *protocol.ConversationRun:
				if slices.ContainsFunc(snapshot.Page.Runs, func(run protocol.ConversationRun) bool { return run.Turn == value.Turn }) {
					continue
				}
				switch value.Status {
				case protocol.ConversationStatusCompleted:
					finished = true
				case protocol.ConversationStatusFailed, protocol.ConversationStatusInterrupted, protocol.ConversationStatusCancelled:
					t.Fatalf("the artifact turn failed: %+v", value)
				}
			}
		}
		if len(written) != 1 || written[0].Title != "Second" || written[0].Revision != 1 || written[0].Session != session.ID || written[0].ID == snapshot.Artifacts.Items[0].ID {
			t.Fatalf("the open conversation was told %+v", written)
		}
		listed := commandFixture(t, node, protocol.Command{Kind: "list_artifacts", Data: protocol.CommandListArtifactsPayload{Session: session.ID, Limit: 64}}).Data.(protocol.ArtifactPage)
		if len(listed.Items) != 2 || listed.Items[0] != written[0] {
			t.Fatalf("the stored artifacts are %+v", listed.Items)
		}
	})

	t.Run("presented files reach the conversation", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(root, "summary.docx"), []byte("docx"), 0o600); err != nil {
			t.Fatal(err)
		}
		session, _, history := turn(t, protocol.WorkModeCode, protocol.PermissionAsk, func(approval protocol.ConversationApproval) string {
			t.Errorf("presenting a file asked the user: %+v", approval)
			return "deny"
		}, func(step int, _ map[string]string) [][3]string {
			if step == 1 {
				if !slices.Contains(script.offered[0], "present_files") {
					t.Errorf("the turn offers %v", script.offered[0])
				}
				return [][3]string{{"present", "present_files", `{"paths":["summary.docx"]}`}}
			}
			return nil
		})
		expectCodes(t, history, map[string]protocol.ErrorCode{"present": ""})
		var page protocol.ConversationAssetsPage
		if err := node.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
			var err error
			page, err = store.ListConversationAssets(t.Context(), db, session.ID, protocol.ConversationAssetsQuery{Limit: 16})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, group := range page.Groups {
			for _, item := range group.Items {
				if file, ok := item.Data.(*protocol.ConversationAssetsTargetFilePayload); ok {
					paths = append(paths, file.Path)
				}
			}
		}
		if !slices.Equal(paths, []string{"summary.docx"}) {
			t.Fatalf("the conversation assets are %+v", page.Groups)
		}
	})

	t.Run("core commands work with the terminal package disabled", func(t *testing.T) {
		setTerminalPackage := func(enabled bool) {
			info := commandFixture(t, node, protocol.Command{Kind: "read_plugin", Data: protocol.CommandReadPluginPayload{Name: "commands"}}).Data.(protocol.PluginInfo)
			commandFixture(t, node, protocol.Command{Kind: "set_plugin_enabled", Data: protocol.CommandSetPluginEnabledPayload{Name: info.Summary.Name, ExpectedRevision: info.Summary.Revision, Enabled: enabled}})
		}
		setTerminalPackage(false)
		defer setTerminalPackage(true)
		current := commandFixture(t, node, protocol.Command{Kind: "read_sandbox_settings"}).Data.(protocol.SandboxSettings)
		if !current.Enabled {
			t.Fatal("fixture requires the default enabled sandbox")
		}
		processMu.Lock()
		before := len(processCalls)
		processMu.Unlock()
		_, approvals, _ := turn(t, protocol.WorkModeCode, protocol.PermissionFull, func(protocol.ConversationApproval) string {
			t.Fatal("full permission commands must not ask")
			return "deny"
		}, func(step int, _ map[string]string) [][3]string {
			if step == 1 {
				return [][3]string{
					{"default", "run_command", `{"command":"git --no-pager diff"}`},
					{"workspace", "run_command", `{"command":"git --no-pager diff","access":"workspace"}`},
					{"unrestricted", "run_command", `{"command":"git --no-pager diff","access":"unrestricted"}`},
				}
			}
			return nil
		})
		for _, name := range []string{"run_command", "read_command", "stop_command"} {
			if !slices.Contains(script.offered[0], name) {
				t.Errorf("the first model request lacks %q: %v", name, script.offered[0])
			}
		}
		if !strings.Contains(strings.Join(script.prompts, "\n"), "write_command") {
			t.Error("the disabled terminal package hid command input from tool discovery")
		}
		if len(approvals) != 3 {
			t.Fatalf("command approvals = %d, want 3", len(approvals))
		}
		for _, approval := range approvals {
			if approval.Source != protocol.ConversationApprovalSourceFull || approval.State != protocol.ConversationApprovalStateApproved || approval.Access == nil || *approval.Access != protocol.ProcessAccessUnrestricted {
				t.Fatalf("full command retained workspace access: %+v", approval)
			}
		}
		processMu.Lock()
		launches := slices.Clone(processCalls[before:])
		processMu.Unlock()
		if len(launches) != 3 {
			t.Fatalf("prepared command launches = %d, want 3", len(launches))
		}
		for _, launch := range launches {
			if launch.Access != protocol.ProcessAccessUnrestricted {
				t.Fatalf("executed command differs from full approval: %s", launch.Access)
			}
		}
	})

	// With the sandbox setting off a command is an ordinary approval the
	// session can remember, and each command reads the setting as it is now.
	// The fixture launches nothing: the calls fail after their approval.
	t.Run("commands follow the sandbox setting", func(t *testing.T) {
		sandbox := func(enabled bool) {
			current := commandFixture(t, node, protocol.Command{Kind: "read_sandbox_settings"}).Data.(protocol.SandboxSettings)
			current.Enabled = enabled
			commandFixture(t, node, protocol.Command{Kind: "save_sandbox_settings", Data: &current})
		}
		sandbox(false)
		defer sandbox(true)
		asked := 0
		_, approvals, _ := turn(t, protocol.WorkModeCode, protocol.PermissionAsk, func(approval protocol.ConversationApproval) string {
			asked++
			if !approval.CanRemember || approval.Prefix == nil || *approval.Prefix != "git status" || approval.Access == nil || *approval.Access != protocol.ProcessAccessUnrestricted {
				t.Errorf("command without a sandbox is not an ordinary approval: %+v", approval)
			}
			return "approve_session"
		}, func(step int, _ map[string]string) [][3]string {
			switch step {
			case 1:
				return [][3]string{{"first", "run_command", `{"command":"git status --short"}`}}
			case 2:
				return [][3]string{{"second", "run_command", `{"command":"git log"}`}}
			case 3:
				// The user turns the sandbox back on while the turn runs.
				sandbox(true)
				return [][3]string{{"third", "run_command", `{"command":"git diff"}`}}
			}
			return nil
		})
		if asked != 1 || len(approvals) != 3 || approvals[1].Source != protocol.ConversationApprovalSourceSessionRule || approvals[1].State != protocol.ConversationApprovalStateApproved {
			t.Fatalf("session rule did not answer the second command: asked %d, %+v", asked, approvals)
		}
		if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
			if last := approvals[2]; last.Source != protocol.ConversationApprovalSourceSandbox || last.Access == nil || *last.Access != protocol.ProcessAccessWorkspace {
				t.Fatalf("command ignored the sandbox turned on during its turn: %+v", last)
			}
		}
	})

	// A flow step has no approval of its own: a stored flow that declares a
	// workspace change is refused before the user is asked, and the file it
	// would have rewritten keeps its content.
	t.Run("flow with a workspace change", func(t *testing.T) {
		kept := filepath.Join(root, "flow.txt")
		if err := os.WriteFile(kept, []byte("kept"), 0o600); err != nil {
			t.Fatal(err)
		}
		rewrite := operations.Alias("flow-fixture", "rewrite")
		var results map[string]string
		_, approvals, _ := turn(t, protocol.WorkModeCode, protocol.PermissionAsk, func(approval protocol.ConversationApproval) string {
			t.Errorf("flow asked for an approval it cannot use: %+v", approval)
			return "deny"
		}, func(step int, got map[string]string) [][3]string {
			results = got
			switch step {
			case 1:
				return [][3]string{{"discover", "tool_search", `{"query":"select:` + rewrite + `"}`}}
			case 2:
				return [][3]string{{"rewrite", declaredToolName(rewrite), `{}`}}
			}
			return nil
		})
		if len(approvals) != 0 || !strings.Contains(results["rewrite"], "plugin flows cannot run files.write") {
			t.Fatalf("flow result = %q, approvals %+v", results["rewrite"], approvals)
		}
		if content, err := os.ReadFile(kept); err != nil || string(content) != "kept" {
			t.Fatalf("flow changed the workspace: %q %v", content, err)
		}
	})

	// A capture is a read. Saving it asks first, is refused while planning
	// and publishes the checked pixels below assets/generated once.
	t.Run("browser capture saving", func(t *testing.T) {
		var picture bytes.Buffer
		if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
			t.Fatal(err)
		}
		controller := protocol.NodeID{7}
		stream, err := node.browsers.subscribe(controller)
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		go func() {
			for {
				update, err := stream.Next(t.Context())
				if err != nil {
					return
				}
				reply, _ := json.Marshal(map[string]any{"url": "https://example.com/", "path": "/etc/passwd", "base64_image": base64.StdEncoding.EncodeToString(picture.Bytes())})
				raw := json.RawMessage(reply)
				_ = node.browsers.complete(controller, update.Data.(protocol.BrowserCall).ID, protocol.BrowserResult{Ok: &raw})
			}
		}()
		inv := &store.AgentInvocation{Caller: controller}
		inv.Session.ID = protocol.NewSessionID()
		if err := node.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
			var id string
			if err := db.QueryRowContext(t.Context(), "SELECT id FROM worktrees WHERE project=?1", project.ID.String()).Scan(&id); err != nil {
				return err
			}
			var err error
			inv.Run.Worktree, err = protocol.ParseWorktreeID(id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var schema map[string]any
		if err := json.Unmarshal(browserToolSchema, &schema); err != nil {
			t.Fatal(err)
		}
		capture := func(id string, save bool) canonical.ToolRequest {
			arguments, _ := json.Marshal(map[string]any{"action": "screenshot", "arguments": map[string]any{"tab": 1, "format": "png", "save": save}})
			return canonical.ToolRequest{ID: id, Name: "capture", Arguments: arguments}
		}
		// Exercise the native browser tool binding directly without a plugin package.
		tool := node.browserTool(inv, protocol.PluginReference{}, "capture", browserReadOperation, schema)
		if tool.Approval || !tool.ReadOnly {
			t.Fatalf("capture tool is not a read: %+v", tool)
		}
		for _, save := range []bool{false, true} {
			call := capture("capture", save)
			if err := tool.Prepare(t.Context(), call); err != nil {
				t.Fatal(err)
			}
			if tool.Confirm(call) != save {
				t.Fatalf("save=%v confirms %v", save, !save)
			}
			result := tool.Execute(t.Context(), call)
			if result.Failure != nil {
				t.Fatalf("save=%v: %+v", save, result.Failure)
			}
			var facts map[string]any
			if err := json.Unmarshal(result.Value.(map[string]any)["data"].(json.RawMessage), &facts); err != nil {
				t.Fatal(err)
			}
			if facts["mime_type"] != "image/png" || facts["inline_data"] == nil || facts["base64_image"] != nil {
				t.Fatalf("save=%v capture = %v", save, facts)
			}
			saved, _ := facts["path"].(string)
			if !save {
				if saved != "" {
					t.Fatalf("unsaved capture names a path: %q", saved)
				}
				continue
			}
			if matched, _ := path.Match("assets/generated/browser-*.png", saved); !matched {
				t.Fatalf("saved capture path = %q", saved)
			}
			if written, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(saved))); err != nil || !bytes.Equal(written, picture.Bytes()) {
				t.Fatalf("saved capture differs from its pixels: %v", err)
			}
		}
		// A published capture is never replaced.
		id := protocol.NewRequestID()
		input := protocol.CommandUseBrowserPayload{Session: inv.Session.ID, Worktree: inv.Run.Worktree, Action: protocol.BrowserAction{Kind: "screenshot", Data: &protocol.BrowserActionScreenshotPayload{Tab: 1, Scale: protocol.BrowserScaleCss, Format: protocol.BrowserFormatPng, Save: true}}}
		if _, err := node.useBrowser(t.Context(), controller, id, input); err != nil {
			t.Fatal(err)
		}
		if _, err := node.useBrowser(t.Context(), controller, id, input); err == nil {
			t.Fatal("a second capture replaced the saved file")
		}
		inv.Turn.Config.Mode = protocol.WorkModePlan
		var refused *protocol.Fault
		if err := tool.Prepare(t.Context(), capture("planned", true)); !errors.As(err, &refused) || refused.Message != "planning turns cannot save browser captures" {
			t.Fatalf("planning turn prepared a saved capture: %v", err)
		}
		if err := tool.Prepare(t.Context(), capture("planned", false)); err != nil {
			t.Fatalf("planning turn refused a plain capture: %v", err)
		}
	})

	t.Run("plan mode", func(t *testing.T) {
		// list_agents reports the catalog, not a built-in roster. Seed this
		// fixture here so the subtest does not rely on a prior permission test.
		role := protocol.DefaultRoleProfile()
		role.ID, role.Key, role.Name, role.ReadOnly = protocol.NewRoleID(), "plan-reader", "Plan reader", true
		role = commandFixture(t, node, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}}).Data.(protocol.RoleProfile)
		setCommandSandbox(t, node, false)
		var results map[string]string
		_, approvals, history := turn(t, protocol.WorkModePlan, protocol.PermissionFull, func(protocol.ConversationApproval) string {
			t.Fatal("plan mode must not ask")
			return "deny"
		}, func(step int, current map[string]string) [][3]string {
			results = current
			switch step {
			case 1:
				return discover
			case 2:
				return [][3]string{
					{"plugins", "manage_plugins", `{"action":"list"}`},
					{"plugin-remove", "manage_plugins", `{"action":"uninstall","name":"roles-fixture","expected_revision":1}`},
					{"mcp-list", "manage_mcp", `{"action":"list"}`},
					{"mcp-install", "manage_mcp", `{"action":"install","name":"mcp-plan","definition":{"type":"stdio","command":"fixture-mcp","args":[],"env":[]}}`},
					{"skills", "manage_skills", `{"action":"list"}`},
					{"skill-remove", "manage_skills", `{"action":"uninstall","name":"roles-fixture","expected_revision":1}`},
					{"agents", "list_agents", `{}`},
					{"agent", "add_agent", `{"key":"planner","name":"Planner","instructions":"Plan"}`},
					{"keep", roles("drop"), `{"role":"` + protocol.NewRoleID().String() + `","expected_revision":"1"}`},
					{"ocr-install", ocr("install_ocr_model"), `{"id":"` + unknown + `"}`},
					{"command", "run_command", `{"command":"git --no-pager diff"}`},
				}
			}
			return nil
		})
		expect(t, results, map[string][]string{
			"plugins":       {`"name":"roles-fixture"`},
			"plugin-remove": {"planning turns cannot change plugins"},
			"mcp-list":      {`"servers":[`, `"name":"retained-mcp"`, `"standalone":false`},
			"mcp-install":   {"MCP mutations are unavailable in Plan mode"},
			"skills":        {`{"skills":[]}`},
			"skill-remove":  {"skill installation changes are unavailable in Plan mode"},
			"agents":        {`{"agents":[`, `"id":"` + role.ID.String() + `"`, `"key":"plan-reader"`},
			"agent":         {"planning mode permits read-only tools"},
			"keep":          {"planning mode permits read-only tools"},
			"ocr-install":   {"planning mode permits read-only tools"},
			"command":       {"planning mode permits only commands in an enabled read-only OS sandbox"},
		})
		expectCodes(t, history, map[string]protocol.ErrorCode{
			"plugin-remove": protocol.ErrorCodePermissionDenied, "mcp-install": protocol.ErrorCodePermissionDenied,
			"skill-remove": protocol.ErrorCodePermissionDenied, "agent": protocol.ErrorCodePermissionDenied,
			"keep": protocol.ErrorCodePermissionDenied, "ocr-install": protocol.ErrorCodePermissionDenied, "command": protocol.ErrorCodePermissionDenied,
		})
		if len(approvals) != 0 {
			t.Fatalf("plan mode recorded approvals: %+v", approvals)
		}
		roles := commandFixture(t, node, protocol.Command{Kind: "list_roles"}).Data.([]protocol.RoleProfile)
		if slices.ContainsFunc(roles, func(entry protocol.RoleProfile) bool { return entry.Key == "planner" }) {
			t.Fatalf("plan mode edited the agent catalog: %+v", roles)
		}
		installed := commandFixture(t, node, protocol.Command{Kind: "list_plugins"}).Data.([]protocol.PluginSummary)
		if !slices.ContainsFunc(installed, func(entry protocol.PluginSummary) bool { return entry.Name == "roles-fixture" }) ||
			slices.ContainsFunc(installed, func(entry protocol.PluginSummary) bool { return entry.Name == "mcp-plan" }) {
			t.Fatalf("plan mode changed the installed packages: %+v", installed)
		}
	})
}

func TestWorkspaceRevisionsTrackPatchReceipts(t *testing.T) {
	t.Parallel()
	var observed workspaceRevisions
	var records []canonical.Record
	add := func(id, status, raw string, byValue bool) {
		response := canonical.ToolResponse{Status: canonical.ToolStatus(status), Result: canonical.Payload{Value: json.RawMessage(raw)}}
		var data any = &response
		if byValue {
			data = response
		}
		records = append(records, canonical.Record{ID: id, Kind: "message", Provenance: canonical.Provenance{Author: "tool"}, Data: canonical.NewMessage(canonical.User, canonical.Block{Kind: "tool_response", Data: data})})
		observed.update(records)
	}
	add("read", "success", `{"kind":"file_lines","data":{"path":"a","revision":"old"}}`, false)
	add("patch", "error", `{"kind":"file_changes","data":{"files":[{"kind":"modified","status":"applied","path":"a","revision":"new"},{"kind":"added","status":"applied","path":"b","revision":"created"},{"kind":"modified","status":"failed","path":"c","revision":"untrusted"}]}}`, true)
	if len(observed.paths) != 2 || observed.paths["a"] != "new" || observed.paths["b"] != "created" {
		t.Fatalf("partial patch observations: %v", observed.paths)
	}
	add("rename", "success", `{"kind":"file_changes","data":{"files":[{"kind":"renamed","status":"applied","path":"b","destination":"d"}]}}`, false)
	add("unknown", "error", `{"kind":"file_changes","data":{"files":[{"kind":"modified","status":"unknown","path":"a"}]}}`, false)
	if len(observed.paths) != 1 || observed.paths["d"] != "created" {
		t.Fatalf("rename/unknown: %v", observed.paths)
	}
	add("read-child", "success", `{"kind":"file_lines","data":{"path":"dir/child","revision":"src"}}`, true)
	add("read-destination", "success", `{"kind":"file_lines","data":{"path":"other/child","revision":"dest"}}`, true)
	add("read-sibling", "success", `{"kind":"file_lines","data":{"path":"directory/child","revision":"keep"}}`, true)
	add("cross-root", "success", `{"kind":"entry_moved","data":{"from":"dir","to":"other"}}`, false)
	if len(observed.paths) != 2 || observed.paths["d"] != "created" || observed.paths["directory/child"] != "keep" {
		t.Fatalf("cross-root directory move: %v", observed.paths)
	}
	add("trash", "success", `{"kind":"entry_trashed","data":{"path":"directory"}}`, false)
	if len(observed.paths) != 1 || observed.paths["d"] != "created" {
		t.Fatalf("directory deletion: %v", observed.paths)
	}
	observed.update(records[:1])
	if len(observed.paths) != 1 || observed.paths["a"] != "old" {
		t.Fatalf("rewound history: %v", observed.paths)
	}
}

func TestCatalogToolsAvailableInProjectlessBotSessions(t *testing.T) {
	t.Parallel()
	node, err := Start(t.Context(), filepath.Join(t.TempDir(), "profile"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = node.Stop(context.Background()) })

	toolNames := func(inv *store.AgentInvocation) map[string]string {
		tools, err := node.agentTools(inv)
		if err != nil {
			t.Fatalf("agentTools: %v", err)
		}
		out := make(map[string]string, len(tools))
		for _, tool := range tools {
			out[tool.Definition.Name] = tool.Definition.Description
		}
		return out
	}

	// Projectless / Bot session gets all 8 catalog CRUD tools (no session-level apply_agents/apply_team).
	projectless := &store.AgentInvocation{
		Caller:  node.ID(),
		Session: protocol.Session{ID: protocol.NewSessionID()},
	}
	botTools := toolNames(projectless)
	for _, want := range []string{"list_agents", "add_agent", "edit_agent", "delete_agent"} {
		desc, ok := botTools[want]
		if !ok {
			t.Fatalf("projectless session missing %q: %v", want, botTools)
		}
		if !strings.Contains(desc, "Bot") {
			t.Fatalf("%q description missing Bot keyword for tool_search: %q", want, desc)
		}
	}
	for _, want := range []string{"list_teams", "add_team", "edit_team", "delete_team"} {
		desc, ok := botTools[want]
		if !ok {
			t.Fatalf("projectless session missing %q: %v", want, botTools)
		}
		if !strings.Contains(desc, "group") {
			t.Fatalf("%q description missing group keyword for tool_search: %q", want, desc)
		}
	}
	for _, forbidden := range []string{"apply_agents", "apply_team"} {
		if _, exists := botTools[forbidden]; exists {
			t.Fatalf("projectless session unexpectedly exposed %q", forbidden)
		}
	}

	// Project session gets all 10 catalog tools including apply_agents and apply_team.
	projID := protocol.NewProjectID()
	withProject := &store.AgentInvocation{
		Caller:   node.ID(),
		Session:  protocol.Session{ID: protocol.NewSessionID()},
		Worktree: protocol.Worktree{Project: &projID},
	}
	projTools := toolNames(withProject)
	for _, want := range []string{"list_agents", "add_agent", "edit_agent", "delete_agent", "apply_agents", "list_teams", "add_team", "edit_team", "delete_team", "apply_team"} {
		if _, ok := projTools[want]; !ok {
			t.Fatalf("project session missing %q", want)
		}
	}

	// Restricted resource session without assistant gets no catalog tools.
	restricted := &store.AgentInvocation{
		Caller:  node.ID(),
		Session: protocol.Session{ID: protocol.NewSessionID()},
	}
	restricted.Turn.Config.Resource = &protocol.ConnectionResource{}
	restrictedTools := toolNames(restricted)
	for _, forbidden := range []string{"list_agents", "add_agent", "edit_agent", "delete_agent", "list_teams", "add_team", "edit_team", "delete_team"} {
		if _, exists := restrictedTools[forbidden]; exists {
			t.Fatalf("restricted session unexpectedly exposed %q", forbidden)
		}
	}

	// Execute add_agent -> edit_agent -> delete_agent end-to-end from the projectless invocation.
	tools, err := node.agentTools(projectless)
	if err != nil {
		t.Fatal(err)
	}
	runTool := func(name, id, args string) map[string]any {
		for i := range tools {
			if tools[i].Definition.Name != name {
				continue
			}
			req := canonical.ToolRequest{ID: id, Name: name, Arguments: json.RawMessage(args)}
			if err := tools[i].Prepare(t.Context(), req); err != nil {
				t.Fatalf("%s Prepare: %v", name, err)
			}
			res := tools[i].Execute(t.Context(), req)
			if res.Failure != nil {
				t.Fatalf("%s Execute: failure=%+v", name, res.Failure)
			}
			raw, err := json.Marshal(res.Value)
			if err != nil {
				t.Fatal(err)
			}
			var decoded map[string]any
			if json.Unmarshal(raw, &decoded) == nil {
				return decoded
			}
			return nil
		}
		t.Fatalf("tool %q not found", name)
		return nil
	}

	added := runTool("add_agent", "c1", `{"key":"helper-bot","name":"Helper Bot","instructions":"Help with daily tasks"}`)
	agentID, _ := added["id"].(string)
	rev1, _ := added["revision"].(string)
	if agentID == "" || rev1 != "1" {
		t.Fatalf("add_agent result = %+v", added)
	}
	edited := runTool("edit_agent", "c2", `{"id":"`+agentID+`","expected_revision":"`+rev1+`","name":"Helper Bot v2"}`)
	rev2, _ := edited["revision"].(string)
	if edited["name"] != "Helper Bot v2" || rev2 != "2" {
		t.Fatalf("edit_agent result = %+v", edited)
	}
	runTool("delete_agent", "c3", `{"id":"`+agentID+`","expected_revision":"`+rev2+`"}`)
	remaining := commandFixture(t, node, protocol.Command{Kind: "list_roles"}).Data.([]protocol.RoleProfile)
	if len(remaining) != 0 {
		t.Fatalf("delete_agent left %+v", remaining)
	}
}
