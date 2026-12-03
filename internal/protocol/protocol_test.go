package protocol

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestFixtureRoundTrip(t *testing.T) {
	t.Parallel()
	eachFixture(t, func(t *testing.T, _ string, original []byte, target func() any) {
		value := target()
		if err := json.Unmarshal(original, value); err != nil {
			t.Fatalf("decode Rust fixture: %v", err)
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("encode protocol value: %v", err)
		}
		if !reflect.DeepEqual(fixtureJSON(t, original), fixtureJSON(t, encoded)) {
			t.Fatalf("Rust JSON changed\nwant: %s\n got: %s", original, encoded)
		}
	})
}

// eachFixture runs check as a parallel subtest for every JSON fixture, with
// the fixture's name, its bytes and a constructor of its concrete protocol
// type.
func eachFixture(t *testing.T, check func(t *testing.T, name string, original []byte, target func() any)) {
	t.Helper()
	factories := map[string]func() any{
		"browser_action":        func() any { return new(BrowserAction) },
		"command":               func() any { return new(Command) },
		"decision_answer":       func() any { return new(DecisionAnswer) },
		"decision_request":      func() any { return new(DecisionRequest) },
		"effort":                func() any { return new(Effort) },
		"event":                 func() any { return new(Event) },
		"fault":                 func() any { return new(Fault) },
		"installation_resource": func() any { return new(InstallationResource) },
		"mcp_server":            func() any { return new(PluginMcpServer) },
		"output":                func() any { return new(Output) },
		"progress":              func() any { return new(ConversationProgress) },
		"question_spec":         func() any { return new(ConversationQuestionSpec) },
		"role_model":            func() any { return new(RoleModel) },
		"team_settings":         func() any { return new(TeamSettings) },
		"topic":                 func() any { return new(Topic) },
	}
	fixtures := 0
	err := filepath.WalkDir("testdata", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		relative, err := filepath.Rel("testdata", path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		category, _, _ := strings.Cut(name, "/")
		factory, exists := factories[category]
		if !exists {
			t.Errorf("fixture %s has no concrete protocol type", name)
			return nil
		}
		fixtures++
		name = strings.TrimSuffix(name, ".json")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			check(t, name, original, factory)
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if fixtures == 0 {
		t.Fatal("no protocol JSON fixtures found")
	}
}

func fixtureJSON(t *testing.T, data []byte) any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("normalize fixture JSON: %v", err)
	}
	return value
}

func TestCommandKinds(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/commands.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields(string(data))
	if len(want) != 361 {
		t.Fatalf("command inventory contains %d entries, want 361", len(want))
	}
	for _, removed := range []string{"put_credential", "revoke_credential", "set_defaults", "bind_connection_session", "validate_provider", "read_catalog_status", "read_file_checkpoint"} {
		if slices.Contains(want, removed) {
			t.Fatalf("removed command %s is in the inventory", removed)
		}
		for name, tolerance := range map[string]Tolerance{"authored": Authored, "peer command": PeerCommand, "peer data": PeerData} {
			var command Command
			if err := DecodeAs(tolerance, []byte(`{"kind":"`+removed+`","data":{}}`), &command); (err == nil) != (tolerance == PeerData) {
				t.Fatalf("removed command %s decoded as %s: %v", removed, name, err)
			}
		}
		if _, err := json.Marshal(Command{Kind: removed}); err == nil {
			t.Fatalf("removed command %s was encoded", removed)
		}
	}
	got := CommandKinds()
	if extensions := []string{"apply_git_hunk", "synthesize_speech", "count_feature", "read_plugin_memory", "identity", "configuration_follow", "configuration_sync", "read_resource_catalog", "call_host_handler", CallNativeModule, "resume_controller_login", "read_personal_instructions", "save_personal_instructions", "read_provider_directory", "read_computer_settings", "save_computer_settings", "read_external_browser_settings", "save_external_browser_settings", "read_memory_catalog", "read_memory_entry", "save_memory_entry", "delete_memory_entry", "save_memory_settings", "read_provider_account_usage", "list_scheduled_tasks", "read_scheduled_task", "save_scheduled_task", "remove_scheduled_task", "run_scheduled_task", "read_scheduled_task_runtime", "read_scheduled_task_history", "cancel_scheduled_task_job", "stop_scheduled_task_job", "list_reminders", "read_reminder", "save_reminder", "remove_reminder", "read_reminder_history", "deliver_reminder", "retry_child_turn", "list_standing_approvals", "create_standing_approval", "revoke_standing_approval", CallPackageSource, "read_bot_memory", "save_bot_memory", "undo_bot_memory", "install_team_template", "read_suggestion_settings", "save_suggestion_settings", "stop_project_task", "read_bot_catalog", "install_market_bot", "read_role_skills", "put_role_skill", "remove_role_skill"}; len(got) != len(want)+len(extensions) || !reflect.DeepEqual(got[:len(want)], want) || !reflect.DeepEqual(got[len(want):], extensions) {
		t.Fatalf("command kinds differ from the captured inventory plus the documented native extensions\nwant: %v + %v\n got: %v", want, extensions, got)
	}
	t.Run("native Git hunk extension validates captured revisions", func(t *testing.T) {
		input := CommandApplyGitHunkPayload{Worktree: NewWorktreeID(), Path: "source.go", Scope: GitDiffScopeUnstaged, Operation: GitHunkStage, Hunk: 0, DiffRevision: strings.Repeat("a", 64), ExpectedRevision: strings.Repeat("b", 64), ExpectedIndex: strings.Repeat("c", 64)}
		command := Command{Kind: "apply_git_hunk", Data: input}
		body, err := json.Marshal(command)
		if err != nil {
			t.Fatal(err)
		}
		var decoded Command
		if err = json.Unmarshal(body, &decoded); err != nil {
			t.Fatal(err)
		}
		if !decoded.Durable() || decoded.Data.(*CommandApplyGitHunkPayload).Hunk != 0 {
			t.Fatal("native hunk lost durable identity")
		}
		for _, operation := range []GitHunkOperation{GitHunkStage, GitHunkReject} {
			value := GitHunkApplied{Worktree: input.Worktree, Path: input.Path, Operation: operation, Revision: input.ExpectedRevision}
			if operation == GitHunkStage {
				value.Index = &GitIndex{Revision: input.ExpectedIndex}
			}
			encoded, err := json.Marshal(Output{Kind: "git_hunk_applied", Data: value})
			if err != nil {
				t.Fatal(err)
			}
			var output Output
			if err = json.Unmarshal(encoded, &output); err != nil {
				t.Fatalf("native hunk result roundtrip: %v", err)
			}
		}
		for name, invalid := range map[string]string{
			"unknown field":         strings.Replace(string(body), `"path":"source.go"`, `"path":"source.go","extra":true`, 1),
			"missing nullable head": strings.Replace(string(body), `"expected_head":null,`, "", 1),
			"invalid operation":     strings.Replace(string(body), `"operation":"stage"`, `"operation":"discard_all"`, 1),
			"staged scope":          strings.Replace(string(body), `"scope":"unstaged"`, `"scope":"staged"`, 1),
			"negative hunk":         strings.Replace(string(body), `"hunk":0`, `"hunk":-1`, 1),
		} {
			t.Run(name, func(t *testing.T) {
				if json.Unmarshal([]byte(invalid), new(Command)) == nil {
					t.Fatal("invalid hunk command was accepted")
				}
			})
		}
	})
}

func TestConversationStartRoleWire(t *testing.T) {
	t.Parallel()
	draft := DefaultConversationStart()
	draft.Message.Text = "Start"
	command := Command{Kind: "start_session", Data: &draft}
	const legacy = `{"data":{"config":null,"message":{"text":"Start","attachments":[]},"project":null,"title":"","worktree":null},"kind":"start_session"}`
	if body, err := json.Marshal(command); err != nil || string(body) != legacy {
		t.Fatalf("start without a role changed wire bytes: %s (%v)", body, err)
	}

	role := RoleReference{ID: RoleID{15: 1}, Revision: 7}
	draft.Role = &role
	for _, input := range []any{draft, &draft} {
		body, err := json.Marshal(Command{Kind: "start_session", Data: input})
		if err != nil {
			t.Fatal(err)
		}
		var decoded Command
		if err := DecodeAs(PeerCommand, body, &decoded); err != nil {
			t.Fatal(err)
		}
		got, ok := decoded.Data.(*ConversationStart)
		if decoded.Kind != "start_session" || !ok || got.Execution != ConversationExecutionTeam || got.Role == nil || *got.Role != role {
			t.Fatalf("start lost its role or changed execution: %+v", decoded)
		}

		legacyVariants := map[string]func() any{"start_session": commandVariants["start_session"]}
		decoder := newDecoder(body)
		decoder.tolerance = PeerCommand
		_, _, err = decoder.Union("kind", "data", legacyVariants, false)
		decoder.release()
		if err == nil || !strings.Contains(err.Error(), `unknown variant "start_session_with_role"`) {
			t.Fatalf("legacy peer did not reject the role-aware wire command: %s (%v)", body, err)
		}
	}
	if err := DecodeAs(PeerCommand, []byte(strings.Replace(legacy, `"start_session"`, `"start_session_with_role"`, 1)), new(Command)); err == nil {
		t.Fatal("role-aware wire command accepted a missing role")
	}
}

func TestDenyUnknownFields(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		valid   string
		invalid string
		target  func() any
	}{
		{
			name:    "conversation start",
			valid:   `{"message":{"text":"Start","attachments":[]}}`,
			invalid: `{"message":{"text":"Start","attachments":[]},"future_roster":true}`,
			target:  func() any { return new(ConversationStart) },
		},
		{
			name:    "team settings",
			valid:   `{"revision":0,"child_concurrency":8}`,
			invalid: `{"revision":0,"child_concurrency":8,"other":true}`,
			target:  func() any { return new(TeamSettings) },
		},
		{
			name:    "progress",
			valid:   `{"title":null,"steps":[]}`,
			invalid: `{"title":null,"steps":[],"status":"active"}`,
			target:  func() any { return new(ConversationProgress) },
		},
		{
			name:    "progress step",
			valid:   `{"title":null,"steps":[{"description":"Inspect","state":"pending"}]}`,
			invalid: `{"title":null,"steps":[{"description":"Inspect","state":"pending","extra":true}]}`,
			target:  func() any { return new(ConversationProgress) },
		},
		{
			name:    "internal network selection",
			valid:   `{"kind":"probe_network","data":{"selection":{"kind":"custom","relays":[]}}}`,
			invalid: `{"kind":"probe_network","data":{"selection":{"kind":"custom","relays":[],"extra":true}}}`,
			target:  func() any { return new(Command) },
		},
		{
			name:    "status scope",
			valid:   `{"kind":"status","data":{"worktree":null,"session":null}}`,
			invalid: `{"kind":"status","data":{"worktree":null,"session":null,"extra":true}}`,
			target:  func() any { return new(Topic) },
		},
		{
			name: "duplicate struct field", valid: `{"code":"busy","message":"fixture"}`,
			invalid: `{"code":"busy","code":"unavailable","message":"fixture"}`,
			target:  func() any { return new(Fault) },
		},
		{
			name: "duplicate discriminator", valid: `{"kind":"browser_completed"}`,
			invalid: `{"kind":"browser_completed","kind":"browser_completed"}`,
			target:  func() any { return new(Output) },
		},
		{
			name: "internal duplicate field", valid: `{"kind":"number","integer":false}`,
			invalid: `{"kind":"number","integer":false,"integer":true}`,
			target:  func() any { return new(ConversationQuestionFormInput) },
		},
		{
			name: "numeric token", valid: `{"kind":"number","integer":false,"minimum":1,"maximum":null}`,
			invalid: `{"kind":"number","integer":false,"minimum":"1","maximum":null}`,
			target:  func() any { return new(ConversationQuestionFormInput) },
		},
		{
			name: "untagged null", valid: `"reicon:home-line"`, invalid: `null`,
			target: func() any { return new(PluginDesktopIcon) },
		},
		{
			name: "vector null item", valid: `{"columns":["A"],"rows":[["value"]]}`,
			invalid: `{"columns":["A"],"rows":[[null]]}`,
			target:  func() any { return new(ToolContentTable) },
		},
		{
			name: "fixed array length", valid: `{"effort":"default","overall":1,"axes":[1,2,3,4,5]}`,
			invalid: `{"effort":"default","overall":1,"axes":[1,2,3,4]}`,
			target:  func() any { return new(ConversationCatalogScoresEffortScore) },
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			t.Parallel()
			if err := json.Unmarshal([]byte(item.valid), item.target()); err != nil {
				t.Fatalf("valid control rejected: %v", err)
			}
			if err := json.Unmarshal([]byte(item.invalid), item.target()); err == nil {
				t.Fatal("invalid shape accepted")
			}
		})
	}
}

func TestModelAuthWarning(t *testing.T) {
	t.Parallel()
	polling := `"flow":{"kind":"polling","start":{"url":"https://example.test/start"},"state":"/state","verification_url":"/url","token":{"url":"https://example.test/token"},"success":{"pointer":"/code","values":[0]}}`
	t.Run("a declaration without one decodes as before and omits it", func(t *testing.T) {
		var declaration PluginModelAuthDeclaration
		if err := json.Unmarshal([]byte(`{"id":"account","display":{"label":"Account"},`+polling+`}`), &declaration); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(declaration)
		if err != nil || declaration.Warning != nil || bytes.Contains(encoded, []byte(`"warning"`)) {
			t.Fatalf("absent warning: %v %s", err, encoded)
		}
	})
	t.Run("a declared one round trips and refuses unknown members", func(t *testing.T) {
		source := `{"id":"account","display":{"label":"Account"},` + polling + `,"warning":{"text":"Risk","locales":{"zh-CN":"风险"}}}`
		var declaration, again PluginModelAuthDeclaration
		if err := json.Unmarshal([]byte(source), &declaration); err != nil {
			t.Fatal(err)
		}
		if declaration.Warning == nil || declaration.Warning.Text != "Risk" || declaration.Warning.Locales["zh-CN"] != "风险" {
			t.Fatalf("warning: %+v", declaration.Warning)
		}
		encoded, err := json.Marshal(declaration)
		if err != nil || json.Unmarshal(encoded, &again) != nil || !reflect.DeepEqual(declaration, again) {
			t.Fatalf("round trip: %v %s", err, encoded)
		}
		var warning PluginModelAuthWarning
		if json.Unmarshal([]byte(`{"text":"Risk","title":"extra"}`), &warning) == nil {
			t.Fatal("authored warning accepted an unknown member")
		}
		if json.Unmarshal([]byte(`{"locales":{}}`), &warning) == nil {
			t.Fatal("warning without text was accepted")
		}
	})
	t.Run("a presets entry carries it and an older peer's entry has none", func(t *testing.T) {
		older := `{"source":{"kind":"builtin"},"preset":` + string(must(json.Marshal(DefaultConversationPresetsPreset()))) + `,"provenance":"bundled","package":null,"origin":null}`
		var entry ConversationPresetsEntry
		if err := DecodeAs(PeerData, []byte(older), &entry); err != nil || entry.LoginWarning != nil {
			t.Fatalf("older entry: %v %+v", err, entry.LoginWarning)
		}
		entry.LoginWarning = &PluginModelAuthWarning{Text: "Risk", Locales: map[string]string{"zh-CN": "风险"}}
		encoded, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		var again ConversationPresetsEntry
		if err := DecodeAs(PeerData, encoded, &again); err != nil || !reflect.DeepEqual(entry.LoginWarning, again.LoginWarning) {
			t.Fatalf("entry round trip: %v %s", err, encoded)
		}
		// A newer peer's member this build does not know is ignored.
		widened := bytes.Replace(encoded, []byte(`"text":"Risk"`), []byte(`"text":"Risk","severity":"high"`), 1)
		if err := DecodeAs(PeerData, widened, &again); err != nil || again.LoginWarning.Text != "Risk" {
			t.Fatalf("widened entry: %v", err)
		}
	})
	t.Run("a preset declares one, strictly when authored and tolerantly from a peer", func(t *testing.T) {
		plain := `{"id":"local","name":"Local","routes":[{"protocol":"plugin","endpoint":"https://example.test"}],"auth":{"kind":"none"}`
		var preset, again ConversationPresetsPreset
		if err := json.Unmarshal([]byte(plain+`}`), &preset); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(preset)
		if err != nil || preset.Warning != nil || bytes.Contains(encoded, []byte(`"warning"`)) {
			t.Fatalf("absent warning: %v %s", err, encoded)
		}
		if err := json.Unmarshal([]byte(plain+`,"warning":{"text":"Risk","locales":{"zh-CN":"风险"}}}`), &preset); err != nil {
			t.Fatal(err)
		}
		if preset.Warning == nil || preset.Warning.Text != "Risk" || preset.Warning.Locales["zh-CN"] != "风险" {
			t.Fatalf("warning: %+v", preset.Warning)
		}
		if encoded, err = json.Marshal(preset); err != nil || json.Unmarshal(encoded, &again) != nil || !reflect.DeepEqual(preset, again) {
			t.Fatalf("round trip: %v %s", err, encoded)
		}
		if json.Unmarshal([]byte(plain+`,"warning":{"text":"Risk","title":"extra"}}`), &again) == nil {
			t.Fatal("authored preset warning accepted an unknown member")
		}
		// A newer peer's preset may widen the warning; it still decodes.
		widened := bytes.Replace(encoded, []byte(`"text":"Risk"`), []byte(`"text":"Risk","severity":"high"`), 1)
		if err := DecodeAs(PeerData, widened, &again); err != nil || again.Warning == nil || again.Warning.Text != "Risk" {
			t.Fatalf("widened preset: %v", err)
		}
	})
}

func TestTurnOriginAndActionableNotificationWire(t *testing.T) {
	t.Parallel()
	t.Run("ErrorCodeLimitExceeded Busy and Expired round trip", func(t *testing.T) {
		for _, tc := range []struct {
			code ErrorCode
			want string
		}{
			{ErrorCodeLimitExceeded, "limit_exceeded"},
			{ErrorCodeBusy, "busy"},
			{ErrorCodeExpired, "expired"},
		} {
			raw, err := json.Marshal(tc.code)
			if err != nil || string(raw) != `"`+tc.want+`"` {
				t.Fatalf("marshal %s: %s, %v", tc.code, raw, err)
			}
			var code ErrorCode
			if err := json.Unmarshal(raw, &code); err != nil || code != tc.code {
				t.Fatalf("unmarshal %s: %q, %v", tc.code, code, err)
			}
			text, err := tc.code.MarshalText()
			if err != nil || string(text) != tc.want {
				t.Fatalf("MarshalText %s: %q, %v", tc.code, text, err)
			}
			var textCode ErrorCode
			if err := textCode.UnmarshalText(text); err != nil || textCode != tc.code {
				t.Fatalf("UnmarshalText %s: %q, %v", tc.code, textCode, err)
			}
		}
	})

	t.Run("ConversationRun and ConversationEntry carry optional TurnOrigin", func(t *testing.T) {
		run := DefaultConversationRun()
		run.Worktree, run.Turn, run.Session = NewWorktreeID(), NewTurnID(), NewSessionID()
		run.Kind, run.Status = ConversationRunKindTask, ConversationStatusQueued
		legacyRun, err := json.Marshal(run)
		if err != nil || bytes.Contains(legacyRun, []byte(`"turn_origin"`)) {
			t.Fatalf("legacy run wire changed: %s, %v", legacyRun, err)
		}
		var decodedLegacyRun ConversationRun
		if err := json.Unmarshal(legacyRun, &decodedLegacyRun); err != nil || decodedLegacyRun.TurnOrigin != nil {
			t.Fatalf("legacy run decode: %+v, %v", decodedLegacyRun, err)
		}

		origin := &TurnOrigin{
			Module:  "code/assistant",
			Label:   "Daily brief",
			Locales: map[string]string{"zh-CN": "每日简报"},
		}
		run.TurnOrigin = origin
		runBytes, err := json.Marshal(run)
		if err != nil {
			t.Fatal(err)
		}
		var decodedRun ConversationRun
		if err := json.Unmarshal(runBytes, &decodedRun); err != nil || !reflect.DeepEqual(decodedRun.TurnOrigin, origin) {
			t.Fatalf("run TurnOrigin round trip: %+v, %v", decodedRun.TurnOrigin, err)
		}

		entry := DefaultConversationEntry()
		entry.ID, entry.Turn, entry.Author, entry.Branch = "e1", run.Turn, "user", "main"
		legacyEntry, err := json.Marshal(entry)
		if err != nil || bytes.Contains(legacyEntry, []byte(`"turn_origin"`)) {
			t.Fatalf("legacy entry wire changed: %s, %v", legacyEntry, err)
		}
		entry.TurnOrigin = origin
		entryBytes, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		var decodedEntry ConversationEntry
		if err := json.Unmarshal(entryBytes, &decodedEntry); err != nil || !reflect.DeepEqual(decodedEntry.TurnOrigin, origin) {
			t.Fatalf("entry TurnOrigin round trip: %+v, %v", decodedEntry.TurnOrigin, err)
		}
	})

	t.Run("NotificationDraft optional Target and Key remain backwards compatible", func(t *testing.T) {
		legacyJSON := []byte(`{"title":"Build done","message":"All green","kind":"success","session":null,"presentation":null,"details":null}`)
		var legacy NotificationDraft
		if err := json.Unmarshal(legacyJSON, &legacy); err != nil {
			t.Fatalf("decode legacy draft: %v", err)
		}
		if legacy.Target != nil || legacy.Key != "" {
			t.Fatalf("legacy draft unexpectedly gained target/key: %+v", legacy)
		}
		reencoded, err := json.Marshal(legacy)
		if err != nil || bytes.Contains(reencoded, []byte(`"target"`)) || bytes.Contains(reencoded, []byte(`"key"`)) {
			t.Fatalf("legacy draft reencoded with target/key: %s, %v", reencoded, err)
		}

		draft := DefaultNotificationDraft()
		draft.Title, draft.Message, draft.Kind = "Morning brief", "3 updates ready", NotificationKindInfo
		draft.Key = "brief/proj-1"
		draft.Target = &NotificationTarget{
			Page:    "page:example-assistant",
			Payload: json.RawMessage(`{"item":"brief-1"}`),
		}
		raw, err := json.Marshal(draft)
		if err != nil {
			t.Fatal(err)
		}
		var decoded NotificationDraft
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("decode actionable draft: %v", err)
		}
		if decoded.Key != draft.Key || decoded.Target == nil || decoded.Target.Page != draft.Target.Page || string(decoded.Target.Payload) != string(draft.Target.Payload) {
			t.Fatalf("decoded draft mismatch: %+v", decoded)
		}
	})
}

func must(data []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return data
}
