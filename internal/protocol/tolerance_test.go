package protocol

import (
	"encoding"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// future returns value's JSON with the object at path changed as a build
// that declares more would have written it. A path element is a member name
// or an array index.
func future(t *testing.T, value any, change func(object map[string]any), path ...any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	root := fixtureJSON(t, encoded)
	current := root
	for _, step := range path {
		switch step := step.(type) {
		case string:
			current = current.(map[string]any)[step]
		case int:
			current = current.([]any)[step]
		}
	}
	change(current.(map[string]any))
	encoded, err = json.Marshal(root)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return encoded
}

func set(name string, value any) func(map[string]any) {
	return func(object map[string]any) { object[name] = value }
}

// TestPeerTolerance decodes what a build of the same protocol version that
// declares more may send. A peer's report decodes; the same bytes as authored
// input are refused, as they were before peers were told apart.
func TestPeerTolerance(t *testing.T) {
	t.Parallel()
	extension := DefaultPluginExtension()
	extension.ApiVersion = "v1"
	tool := DefaultToolDeclaration()
	tool.Name, tool.Handler = "inspect", &ToolHandler{Name: "run", Parameters: json.RawMessage(`{"type":"object"}`)}
	extension.Tools = []ToolDeclaration{tool}
	task := DefaultConversationBackgroundTask()
	task.ID, task.Title, task.State = "task", "Build", ConversationBackgroundStateRunning
	task.Session, task.Turn = SessionID{1}, TurnID{2}
	task.Kind = ConversationBackgroundKind{Kind: "agent", Data: &ConversationBackgroundKindAgentPayload{Session: SessionID{3}, Turn: TurnID{4}}}
	page := DefaultConversationPage()
	page.Session = task.Session
	page.Background = []ConversationBackgroundTask{task}
	page.Queue.Paused = true
	backup := DefaultBackupSettings()
	record := BackupRecord{ID: "backup", Sha256: strings.Repeat("0", 64)}
	listing := DefaultFileBrowserListing()
	listing.Separator = "/"
	listing.Locations = []FileBrowserLocation{{Kind: FileBrowserLocationKindHome, Name: "Home", Path: "/home"}}
	fault := Fault{Code: ErrorCodeConflict, Message: "continuation refused", Details: &FaultDetails{Kind: "storage_conflict"}}

	paused := DefaultConversationCompactionFailure()
	paused.Source, paused.Stage, paused.Reason = ConversationCompactionSourceAutomatic, ConversationCompactionStageRequest, ConversationCompactionReasonRequestFailed
	paused.Paused = true

	cases := []struct {
		name string
		data []byte
		// target returns the value to decode into; check inspects it after a
		// tolerant decode and returns the JSON it must encode to, or nil when
		// only the decode is specified.
		target func() any
		check  func(t *testing.T, value any)
		// open marks input the authored decoder accepted before: an unknown
		// member of an object that was never closed.
		open bool
	}{
		{
			name:   "extension with an unknown member",
			data:   future(t, extension, set("future_feature", map[string]any{"enabled": true})),
			target: func() any { return new(PluginExtension) },
			check: func(t *testing.T, value any) {
				if got := value.(*PluginExtension); got.ApiVersion != "v1" || len(got.Tools) != 1 {
					t.Fatalf("extension lost its declared members: %+v", got)
				}
			},
		},
		{
			name:   "tool handler with an unknown member",
			data:   future(t, extension, set("future_gate", true), "tools", 0, "handler"),
			target: func() any { return new(PluginExtension) },
			check: func(t *testing.T, value any) {
				if got := value.(*PluginExtension).Tools[0].Handler; got == nil || got.Name != "run" {
					t.Fatalf("handler lost its declared members: %+v", got)
				}
			},
		},
		{
			name:   "background task with an unknown hold",
			data:   future(t, page, set("hold", "future_hold"), "background", 0),
			target: func() any { return new(ConversationPage) },
			check: func(t *testing.T, value any) {
				hold := value.(*ConversationPage).Background[0].Hold
				if hold == nil || *hold != "future_hold" {
					t.Fatalf("hold = %v, want the peer's value", hold)
				}
			},
		},
		{
			name:   "background task with an unknown member",
			data:   future(t, page, set("future_progress", 3), "background", 0),
			target: func() any { return new(ConversationPage) },
			check: func(t *testing.T, value any) {
				if got := value.(*ConversationPage).Background[0]; got.ID != "task" || got.Hold != nil {
					t.Fatalf("task = %+v", got)
				}
			},
		},
		{
			name:   "queue with an unknown pause reason",
			data:   future(t, page, set("pause_reason", "future_reason"), "queue"),
			target: func() any { return new(ConversationPage) },
			check: func(t *testing.T, value any) {
				reason := value.(*ConversationPage).Queue.PauseReason
				if reason == nil || *reason != "future_reason" {
					t.Fatalf("pause reason = %v, want the peer's value", reason)
				}
			},
		},
		{
			name: "backup settings with unknown members",
			data: future(t, backup, func(object map[string]any) {
				object["future_retention"], object["future_last"] = 7, map[string]any{"at": 1}
			}),
			target: func() any { return new(BackupSettings) },
			check: func(t *testing.T, value any) {
				if got := value.(*BackupSettings); got.Revision != backup.Revision || got.Last != nil {
					t.Fatalf("settings = %+v", got)
				}
			},
		},
		{
			name:   "backup record with an unknown member",
			data:   future(t, record, set("future_verified", true)),
			target: func() any { return new(BackupRecord) },
			check: func(t *testing.T, value any) {
				if got := value.(*BackupRecord); got.ID != "backup" {
					t.Fatalf("record = %+v", got)
				}
			},
		},
		{
			name:   "fault with an unknown details kind",
			data:   future(t, fault, func(object map[string]any) { object["kind"], object["retry_ms"] = "future_details", 500 }, "details"),
			target: func() any { return new(Fault) },
			check: func(t *testing.T, value any) {
				got := value.(*Fault)
				if got.Code != ErrorCodeConflict || got.Message != "continuation refused" || got.Details == nil || got.Details.Kind != "future_details" {
					t.Fatalf("fault = %+v", got)
				}
				content, ok := got.Details.Data.(UnknownVariant)
				if !ok || !reflect.DeepEqual(fixtureJSON(t, content), map[string]any{"kind": "future_details", "retry_ms": json.Number("500")}) {
					t.Fatalf("details content = %#v", got.Details.Data)
				}
			},
		},
		{
			name:   "location with an unknown kind",
			data:   future(t, listing, set("kind", "future_place"), "locations", 0),
			target: func() any { return new(FileBrowserListing) },
			check: func(t *testing.T, value any) {
				if got := value.(*FileBrowserListing).Locations[0]; got.Kind != "future_place" || got.Path != "/home" {
					t.Fatalf("location = %+v", got)
				}
			},
		},
		{
			name:   "location with an unknown medium and member",
			data:   future(t, listing, func(object map[string]any) { object["medium"], object["future_capacity"] = "future_medium", 1 }, "locations", 0),
			target: func() any { return new(FileBrowserListing) },
			check: func(t *testing.T, value any) {
				medium := value.(*FileBrowserListing).Locations[0].Medium
				if medium == nil || *medium != "future_medium" {
					t.Fatalf("medium = %v", medium)
				}
			},
		},
		{
			name:   "decision question with an unknown member",
			data:   []byte(`{"state":"Page","questions":{"visible":{"type":"noul","instructions":"Is Save visible?","future_weight":2}}}`),
			target: func() any { return new(DecisionRequest) },
			check: func(t *testing.T, value any) {
				if got := value.(*DecisionRequest).Questions["visible"]; got.Kind != "noul" {
					t.Fatalf("question = %+v", got)
				}
			},
		},
		{
			name:   "conversation part of an unknown resource type",
			data:   []byte(`{"kind":"resource","data":{"type":"future_resource","limit":3}}`),
			target: func() any { return new(ConversationPart) },
			check: func(t *testing.T, value any) {
				got := value.(*ConversationPart)
				if raw, ok := got.Data.(*json.RawMessage); got.Kind != "resource" || !ok || !strings.Contains(string(*raw), "future_resource") {
					t.Fatalf("part = %+v", got)
				}
			},
			open: true,
		},
		{
			name:   "conversation part of an unknown kind",
			data:   []byte(`{"kind":"future_part","data":{"text":"later"}}`),
			target: func() any { return new(ConversationPart) },
			check: func(t *testing.T, value any) {
				got := value.(*ConversationPart)
				if _, unknown := got.Data.(UnknownVariant); got.Kind != "future_part" || !unknown {
					t.Fatalf("part = %+v", got)
				}
			},
		},
		{
			name:   "update of an unknown kind",
			data:   []byte(`{"kind":"future_update","data":{"session":"s"}}`),
			target: func() any { return new(Update) },
			check: func(t *testing.T, value any) {
				got := value.(*Update)
				if _, unknown := got.Data.(UnknownVariant); got.Kind != "future_update" || !unknown {
					t.Fatalf("update = %+v", got)
				}
			},
		},
		{
			name:   "output wrapping a tolerated value",
			data:   future(t, Output{Kind: "backup", Data: &record}, set("future_verified", true), "data"),
			target: func() any { return new(Output) },
			check: func(t *testing.T, value any) {
				if got, ok := value.(*Output).Data.(*BackupRecord); !ok || got.ID != "backup" {
					t.Fatalf("output = %+v", value)
				}
			},
		},
		{
			name: "values inside a struct without a decoder",
			data: []byte(`{"error":{"code":"conflict","message":"refused","details":{"kind":"future_details"}},"connected":true,"future_state":1}`),
			target: func() any {
				return new(struct {
					Error     *Fault `json:"error"`
					Connected bool   `json:"connected"`
				})
			},
			check: func(*testing.T, any) {},
		},
		{
			name:   "compaction failure that paused, with an unknown member",
			data:   future(t, paused, set("future_resume_ms", 5)),
			target: func() any { return new(ConversationCompactionFailure) },
			check: func(t *testing.T, value any) {
				if got := value.(*ConversationCompactionFailure); !got.Paused || got.Reason != ConversationCompactionReasonRequestFailed {
					t.Fatalf("failure = %+v", got)
				}
			},
		},
		{
			// A build that does not declare the member writes none: as before.
			name:   "compaction failure without its paused member",
			data:   []byte(`{"source":"automatic","stage":"request","reason":"request_failed","continued":false,"status":null}`),
			target: func() any { return new(ConversationCompactionFailure) },
			check: func(t *testing.T, value any) {
				got := value.(*ConversationCompactionFailure)
				encoded, err := json.Marshal(got)
				if err != nil || got.Paused || strings.Contains(string(encoded), "paused") {
					t.Fatalf("failure = %+v, encoded %s: %v", got, encoded, err)
				}
			},
			open: true,
		},
		{
			name:   "unknown member of an open object",
			data:   future(t, listing, set("future_capacity", 1), "locations", 0),
			target: func() any { return new(FileBrowserListing) },
			check:  func(*testing.T, any) {},
			open:   true,
		},
		{
			name: "notification draft with target and unknown members",
			data: future(t, NotificationDraft{
				Title:   "Brief",
				Message: "Ready",
				Kind:    NotificationKindInfo,
				Key:     "brief/1",
				Target:  &NotificationTarget{Page: "page:example-assistant", Payload: json.RawMessage(`{"id":"1"}`)},
			}, set("future_priority", 2), "target"),
			target: func() any { return new(NotificationDraft) },
			check: func(t *testing.T, value any) {
				got := value.(*NotificationDraft)
				if got.Key != "brief/1" || got.Target == nil || got.Target.Page != "page:example-assistant" || string(got.Target.Payload) != `{"id":"1"}` {
					t.Fatalf("draft = %+v", got)
				}
			},
		},
		{
			name: "turn origin with an unknown member",
			data: future(t, TurnOrigin{
				Module:  "example/assistant",
				Label:   "Daily brief",
				Locales: map[string]string{"zh-CN": "每日简报"},
			}, set("future_icon", "sparkle")),
			target: func() any { return new(TurnOrigin) },
			check: func(t *testing.T, value any) {
				got := value.(*TurnOrigin)
				if got.Module != "example/assistant" || got.Label != "Daily brief" || got.Locales["zh-CN"] != "每日简报" {
					t.Fatalf("origin = %+v", got)
				}
			},
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			t.Parallel()
			value := item.target()
			if err := DecodeAs(PeerData, item.data, value); err != nil {
				t.Fatalf("a peer's report was refused: %v\n%s", err, item.data)
			}
			item.check(t, value)
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("the decoded report does not encode: %v", err)
			}
			again := item.target()
			if err := DecodeAs(PeerData, encoded, again); err != nil || !reflect.DeepEqual(value, again) {
				t.Fatalf("the report changed when it was passed on: %v\n%s", err, encoded)
			}
			if err := json.Unmarshal(item.data, item.target()); (err == nil) != item.open {
				t.Fatalf("authored decode: %v, accepted = %v, want %v", err, err == nil, item.open)
			}
		})
	}
}

// TestPeerCommandTolerance decodes what a peer asks this build to do: an
// option this build does not have is ignored, a value it cannot act on is
// refused.
func TestPeerCommandTolerance(t *testing.T) {
	t.Parallel()
	update := DefaultBackupUpdate()
	keep := PluginSettingsSecretUpdate{Kind: "keep"}
	update.Identity, update.Secret, update.SessionToken, update.Passphrase = keep, keep, keep, keep
	save := Command{Kind: "save_backup_settings", Data: &update}
	restore := Command{Kind: "restore_backup", Data: &CommandRestoreBackupPayload{ID: "backup", Location: BackupLocationLocal}}
	for _, item := range []struct {
		name     string
		data     []byte
		accepted bool
	}{
		{"a declared command", future(t, save, func(map[string]any) {}), true},
		{"an unknown member", future(t, save, set("future_retention", 7), "data"), true},
		{"an unknown enum value", future(t, restore, set("location", "future_location"), "data"), false},
		{"an unknown command", []byte(`{"kind":"future_command","data":{}}`), false},
		{"a missing required member", future(t, restore, func(object map[string]any) { delete(object, "id") }, "data"), false},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Parallel()
			var command Command
			if err := DecodeAs(PeerCommand, item.data, &command); (err == nil) != item.accepted {
				t.Fatalf("decode: %v, want accepted = %v\n%s", err, item.accepted, item.data)
			}
		})
	}
}

// TestToleranceReachesEveryObject adds an undeclared member to the objects of
// each fixture. A peer's report and a peer's command must still decode to the
// value the fixture alone decodes to, wherever the member was not kept as an
// entry of a map or part of a raw value.
func TestToleranceReachesEveryObject(t *testing.T) {
	t.Parallel()
	var widen func(value any) any
	widen = func(value any) any {
		switch value := value.(type) {
		case map[string]any:
			widened := map[string]any{}
			// An object with one member may be an externally tagged union,
			// whose form admits no second member. The added value is a
			// string so that a map of strings takes it as an entry.
			if len(value) != 1 {
				widened["future_member"] = "future"
			}
			for name, member := range value {
				widened[name] = widen(member)
			}
			return widened
		case []any:
			widened := make([]any, len(value))
			for index, item := range value {
				widened[index] = widen(item)
			}
			return widened
		}
		return value
	}
	eachFixture(t, func(t *testing.T, name string, original []byte, target func() any) {
		if name == "decision_request/questions" {
			// Its questions are a map of objects, which takes the added
			// string as a question. TestPeerTolerance covers a question.
			t.Skip("an added member would be a map entry of the wrong type")
		}
		widened, err := json.Marshal(widen(fixtureJSON(t, original)))
		if err != nil {
			t.Fatal(err)
		}
		for name, tolerance := range map[string]Tolerance{"report": PeerData, "command": PeerCommand} {
			value := target()
			if err := DecodeAs(tolerance, widened, value); err != nil {
				t.Errorf("%s with undeclared members was refused: %v", name, err)
				continue
			}
			plain := target()
			if err := DecodeAs(tolerance, original, plain); err != nil {
				t.Fatalf("%s fixture was refused: %v", name, err)
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if strings.Contains(string(encoded), "future_member") {
				continue // kept as a map entry or inside a raw value
			}
			if !reflect.DeepEqual(value, plain) {
				t.Errorf("%s decoded to a different value with undeclared members", name)
			}
		}
	})
}

// TestUndeclaredResultVariantIsAnError keeps a peer's result that is neither
// Ok nor Err from ending the process that decodes it.
func TestUndeclaredResultVariantIsAnError(t *testing.T) {
	var outcome RequestOutcome
	if err := DecodeAs(PeerData, []byte(`{"kind":"completed","data":{"Later":{}}}`), &outcome); err == nil {
		t.Fatalf("an undeclared result variant decoded to %#v", outcome)
	}
	if err := DecodeAs(PeerData, []byte(`{"kind":"completed","data":{"Err":{"code":"cancelled","message":"stopped"}}}`), &outcome); err != nil {
		t.Fatal(err)
	}
	if result := outcome.Data.(*Result[Output, Fault]); result.Ok != nil || result.Err == nil || result.Err.Code != ErrorCodeCancelled {
		t.Fatalf("declared result: %#v", result)
	}
}

// TestLeaseEndsWithItsDecode keeps a tolerant decode from loosening a later
// authored decode of the same bytes.
func TestLeaseEndsWithItsDecode(t *testing.T) {
	data := []byte(`{"kind":"future_details"}`)
	var details FaultDetails
	if err := DecodeAs(PeerData, data, &details); err != nil {
		t.Fatal(err)
	}
	if leased.Load() != 0 {
		t.Fatalf("%d slices stayed leased", leased.Load())
	}
	if err := json.Unmarshal(data, &details); err == nil {
		t.Fatal("an authored decode kept the tolerance of an earlier decode")
	}
	if _, err := json.Marshal(FaultDetails{Kind: "future_details"}); err == nil {
		t.Fatal("an undeclared variant without a peer's content was encoded")
	}
	if _, err := json.Marshal(ConversationBackgroundTask{}); err == nil {
		t.Fatal("an unset enum was encoded")
	}
}

// The enums this build added have the text form their siblings have, with
// the same exactness: an undeclared name is refused.
func TestAddedEnumText(t *testing.T) {
	t.Parallel()
	for name, value := range map[string]interface {
		encoding.TextMarshaler
	}{
		"interrupted": ConversationQueuePauseInterrupted,
		"limit":       ConversationBackgroundHoldLimit,
		"stale":       ConversationContinuationRefusalStale,
	} {
		if text, err := value.MarshalText(); err != nil || string(text) != name {
			t.Errorf("%T text = %q, %v", value, text, err)
		}
	}
	for _, target := range []encoding.TextUnmarshaler{new(ConversationQueuePause), new(ConversationBackgroundHold), new(ConversationContinuationRefusal)} {
		if err := target.UnmarshalText([]byte("future")); err == nil {
			t.Errorf("%T accepted an undeclared name", target)
		}
	}
	var hold ConversationBackgroundHold
	if err := hold.UnmarshalText([]byte("failed")); err != nil || hold != ConversationBackgroundHoldFailed {
		t.Errorf("hold from text = %q, %v", hold, err)
	}
}

// A history entry's parents are optional: a Node that sends none leaves them
// unknown (nil), and a root commit's empty list is written and read back as a
// list, so a graph can tell the two apart.
func TestGitLogEntryParents(t *testing.T) {
	t.Parallel()
	entry := DefaultGitLogEntry()
	entry.ID, entry.Message = "a1", "Root"
	for _, item := range []struct {
		name    string
		parents []string
		member  string
	}{{"unknown", nil, ""}, {"root", []string{}, `"parents":[]`}, {"merge", []string{"b2", "c3"}, `"parents":["b2","c3"]`}} {
		t.Run(item.name, func(t *testing.T) {
			entry.Parents = item.parents
			encoded, err := json.Marshal(entry)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), `"parents"`) != (item.member != "") || !strings.Contains(string(encoded), item.member) {
				t.Fatalf("encoded %s", encoded)
			}
			var decoded GitLogEntry
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatal(err)
			}
			if (decoded.Parents == nil) != (item.parents == nil) || !reflect.DeepEqual(append([]string{}, decoded.Parents...), append([]string{}, item.parents...)) {
				t.Fatalf("decoded %#v, want %#v", decoded.Parents, item.parents)
			}
		})
	}
}

func TestUsageRequestCacheWire(t *testing.T) {
	t.Parallel()
	request := DefaultUsageRequest()
	request.Session, request.Turn, request.Worktree, request.Provider = NewSessionID(), NewTurnID(), NewWorktreeID(), NewProviderID()
	request.Tokens.Input = 9_007_199_254_741_000
	for _, test := range []struct {
		name     string
		read     uint64
		reported bool
		write    *uint64
	}{
		{"unreported", 0, false, nil},
		{"reported zero", 0, true, new(uint64(0))},
		{"reported positive", 3, true, new(uint64(9_007_199_254_740_993))},
	} {
		t.Run(test.name, func(t *testing.T) {
			request.Tokens.CachedInput, request.CachedInputReported, request.CacheWrite = test.read, test.reported, test.write
			encoded, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), `"cached_input_reported"`) != test.reported || strings.Contains(string(encoded), `"cache_write"`) != (test.write != nil) {
				t.Fatalf("encoded %s", encoded)
			}
			var decoded UsageRequest
			if err := DecodeAs(PeerData, encoded, &decoded); err != nil || !reflect.DeepEqual(decoded, request) {
				t.Fatalf("request = %+v, error %v, want %+v", decoded, err, request)
			}
			var legacy struct {
				Tokens ConversationUsage `json:"tokens"`
			}
			if err := DecodeObject(encoded, &legacy, []string{"tokens"}, false); err != nil || legacy.Tokens != request.Tokens {
				t.Fatalf("legacy tokens = %+v, error %v, want %+v", legacy.Tokens, err, request.Tokens)
			}
		})
	}
}

func TestUsageTokenCoverageWire(t *testing.T) {
	t.Parallel()
	request := DefaultUsageRequest()
	request.Session, request.Turn, request.Worktree, request.Provider = NewSessionID(), NewTurnID(), NewWorktreeID(), NewProviderID()
	request.Tokens.Input = 11
	legacy, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacy), `"missing_input_tokens"`) || strings.Contains(string(legacy), `"missing_output_tokens"`) {
		t.Fatalf("measured zero changed the old wire: %s", legacy)
	}
	var decoded UsageRequest
	if err := DecodeAs(PeerData, legacy, &decoded); err != nil || decoded != request {
		t.Fatalf("old request = %+v, error %v, want %+v", decoded, err, request)
	}
	request.MissingOutputTokens = true
	partial, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := DecodeAs(PeerData, partial, &decoded); err != nil || decoded != request {
		t.Fatalf("partial request = %+v, error %v, want %+v", decoded, err, request)
	}
	var oldRequest struct {
		Tokens ConversationUsage `json:"tokens"`
	}
	if err := DecodeObject(partial, &oldRequest, []string{"tokens"}, false); err != nil || oldRequest.Tokens != request.Tokens {
		t.Fatalf("partial request did not retain the required legacy counters: %+v, %v", oldRequest, err)
	}

	var metrics UsageMetrics
	if err := DecodeAs(PeerData, []byte(`{"responses":1,"tokens":{"input":0,"output":0,"cached_input":0,"reasoning":0}}`), &metrics); err != nil ||
		metrics.Responses != 1 || metrics.IncompleteTokenResponses != 0 || metrics.Tokens == nil || *metrics.Tokens != (ConversationUsage{}) {
		t.Fatalf("old metrics = %+v, error %v", metrics, err)
	}
	metrics.Responses, metrics.IncompleteTokenResponses = 2, 1
	encoded, err := json.Marshal(metrics)
	if err != nil {
		t.Fatal(err)
	}
	var mixed UsageMetrics
	if err := DecodeAs(PeerData, encoded, &mixed); err != nil || !reflect.DeepEqual(mixed, metrics) {
		t.Fatalf("mixed metrics = %+v, error %v, want %+v", mixed, err, metrics)
	}
}

func TestUsagePricingWire(t *testing.T) {
	t.Parallel()
	query := DefaultUsageQuery()
	query.Dimension = UsageDimensionModel
	for _, pricing := range []string{"", "priced", "unpriced"} {
		query.RequestPricing = pricing
		data, err := json.Marshal(query)
		if err != nil || strings.Contains(string(data), `"request_pricing"`) != (pricing != "") {
			t.Fatalf("pricing %q on wire: %s, %v", pricing, data, err)
		}
		var got UsageQuery
		if err := DecodeAs(PeerData, data, &got); err != nil || !reflect.DeepEqual(got, query) {
			t.Fatalf("pricing %q decoded as %+v, %v", pricing, got, err)
		}
	}
	for _, count := range []*uint64{nil, new(uint64), new(uint64(42))} {
		metrics := UsageMetrics{Responses: 1, UnpricedTokens: count}
		data, err := json.Marshal(metrics)
		if err != nil || strings.Contains(string(data), `"unpriced_tokens"`) != (count != nil) {
			t.Fatalf("unpriced tokens on wire: %s, %v", data, err)
		}
		var got UsageMetrics
		if err := DecodeAs(PeerData, data, &got); err != nil || !reflect.DeepEqual(got, metrics) {
			t.Fatalf("metrics %s decoded as %+v, %v", data, got, err)
		}
	}
}

func TestUsageThroughputWire(t *testing.T) {
	t.Parallel()
	legacy := []byte(`{"turns":1,"responses":2,"generation":{"elapsed_us":100000,"output_tokens":60,"responses":1}}`)
	var stats ConversationStatistics
	var metrics UsageMetrics
	for _, target := range []any{&stats, &metrics} {
		if err := DecodeAs(PeerData, legacy, target); err != nil {
			t.Fatal(err)
		}
	}
	if stats.Throughput != nil || metrics.Throughput != nil || stats.Generation == nil || metrics.Generation == nil {
		t.Fatalf("legacy decode samples gained full request throughput: session=%+v metrics=%+v", stats, metrics)
	}
	want := &UsageGeneration{ElapsedUs: 2_000_000, OutputTokens: 100, Responses: 1}
	stats.Throughput, metrics.Throughput = want, want
	stats.Delegated = metrics
	body, err := json.Marshal(stats)
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		Generation *UsageGeneration `json:"generation"`
	}
	if err = DecodeObject(body, &old, []string{"generation"}, false); err != nil || !reflect.DeepEqual(old.Generation, metrics.Generation) {
		t.Fatalf("legacy generation = %+v, error %v", old.Generation, err)
	}
	var decoded ConversationStatistics
	if err = DecodeAs(PeerData, body, &decoded); err != nil || !reflect.DeepEqual(decoded.Throughput, want) || !reflect.DeepEqual(decoded.Delegated, metrics) {
		t.Fatalf("session rate samples from wire = %+v and %+v, error %v", decoded.Throughput, decoded.Delegated, err)
	}
}

func TestStandingApprovalsTolerance(t *testing.T) {
	t.Parallel()
	proj := NewProjectID()
	grantID := NewStandingApprovalID()
	grant := StandingApproval{
		ID:          grantID,
		Revision:    1,
		Module:      "example-assistant",
		Operation:   ToolOperationStartProjectTask,
		Scope:       StandingApprovalScope{Project: &proj},
		Uses:        2,
		CreatedAtMs: 1000,
	}
	futureGrant := future(t, grant, set("future_limit", 99))
	var peerGrant StandingApproval
	if err := DecodeAs(PeerData, futureGrant, &peerGrant); err != nil || peerGrant.ID != grantID || peerGrant.Uses != 2 {
		t.Fatalf("peer StandingApproval = %+v, err=%v", peerGrant, err)
	}
	var authoredGrant StandingApproval
	if err := DecodeAs(Authored, futureGrant, &authoredGrant); err == nil {
		t.Fatalf("authored StandingApproval accepted unknown field: %+v", authoredGrant)
	}

	approval := DefaultConversationApproval()
	approval.ID = NewApprovalID()
	approval.Session = NewSessionID()
	approval.Turn = NewTurnID()
	approval.Entry = "e1"
	approval.State = ConversationApprovalStateApproved
	approval.Source = ConversationApprovalSourceStandingGrant
	approval.StandingGrant = &grantID
	futureApproval := future(t, approval, set("future_meta", "x"))
	var peerApproval ConversationApproval
	if err := DecodeAs(PeerData, futureApproval, &peerApproval); err != nil || peerApproval.Source != ConversationApprovalSourceStandingGrant || peerApproval.StandingGrant == nil || *peerApproval.StandingGrant != grantID {
		t.Fatalf("peer ConversationApproval = %+v, err=%v", peerApproval, err)
	}

	// Legacy ConversationApproval without standing_grant still decodes with nil StandingGrant.
	legacyApproval := approval
	legacyApproval.Source = ConversationApprovalSourceUser
	legacyApproval.StandingGrant = nil
	legacyBytes, err := json.Marshal(legacyApproval)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacyBytes), `"standing_grant"`) {
		t.Fatalf("omitted standing_grant appeared on wire: %s", legacyBytes)
	}
	var decodedLegacy ConversationApproval
	if err := DecodeAs(PeerData, legacyBytes, &decodedLegacy); err != nil || decodedLegacy.StandingGrant != nil {
		t.Fatalf("legacy approval = %+v, err=%v", decodedLegacy, err)
	}
}

func TestProjectTasksFeedbackAndConnectorTolerance(t *testing.T) {
	t.Parallel()
	nodeID := NodeID{1}
	feedback := TaskFeedbackEvent{
		Key:   "task:1:delivered",
		Kind:  TaskFeedbackDelivered,
		Node:  nodeID,
		Title: "Ship feature",
		At:    1700000000000,
	}
	futureFeedback := future(t, feedback, func(object map[string]any) {
		object["kind"] = "future_feedback_kind"
		object["extra_field"] = true
	})
	if err := DecodeAs(Authored, futureFeedback, new(TaskFeedbackEvent)); err == nil {
		t.Fatal("authored decode accepted unknown feedback kind and member")
	}
	if err := DecodeAs(PeerCommand, futureFeedback, new(TaskFeedbackEvent)); err == nil {
		t.Fatal("peer command decode accepted unknown feedback kind")
	}
	var peerFeedback TaskFeedbackEvent
	if err := DecodeAs(PeerData, futureFeedback, &peerFeedback); err != nil || peerFeedback.Kind != TaskFeedbackKind("future_feedback_kind") {
		t.Fatalf("peer feedback decode = %+v, err=%v", peerFeedback, err)
	}

	work := ProjectTaskWork{
		ID:        NewRequestID(),
		Title:     "Task",
		Message:   "Run checks",
		State:     ProjectTaskWorkInProgress,
		Revision:  1,
		CreatedAt: 10,
		UpdatedAt: 20,
	}
	workPage := ProjectTaskWorkPage{Tasks: []ProjectTaskWork{work}}
	futureWorkPage := future(t, workPage, set("future_page_field", "ok"))
	futureWorkPage = future(t, fixtureJSON(t, futureWorkPage), func(object map[string]any) {
		object["state"] = "future_state"
		object["future_task_field"] = 1
	}, "tasks", 0)
	if err := DecodeAs(Authored, futureWorkPage, new(ProjectTaskWorkPage)); err == nil {
		t.Fatal("authored decode accepted unknown work state and member")
	}
	var peerWorkPage ProjectTaskWorkPage
	if err := DecodeAs(PeerData, futureWorkPage, &peerWorkPage); err != nil || len(peerWorkPage.Tasks) != 1 || peerWorkPage.Tasks[0].State != ProjectTaskWorkState("future_state") {
		t.Fatalf("peer work page = %+v, err=%v", peerWorkPage, err)
	}

	nilWorkPageBytes, err := json.Marshal(ProjectTaskWorkPage{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(nilWorkPageBytes), `"tasks":[]`) {
		t.Fatalf("expected non-null empty tasks in ProjectTaskWorkPage JSON, got %s", nilWorkPageBytes)
	}

	summary := ConnectorAccountSummary{
		ID:        NewConnectorAccountID(),
		Kind:      ConnectorKindGitHub,
		Package:   "github",
		Connector: "github",
		Label:     "GitHub",
		Method:    PluginConnectorKindSecret,
		Enabled:   true,
		State:     PluginConnectorStateConnected,
		Revision:  1,
	}
	futureSummary := future(t, summary, func(object map[string]any) {
		object["kind"] = " linear_custom"
		object["future_summary_field"] = "v2"
	})
	if err := DecodeAs(Authored, futureSummary, new(ConnectorAccountSummary)); err == nil {
		t.Fatal("authored decode accepted unknown ConnectorAccountSummary member")
	}
	var peerSummary ConnectorAccountSummary
	if err := DecodeAs(PeerData, futureSummary, &peerSummary); err != nil || peerSummary.Kind != ConnectorKind(" linear_custom") {
		t.Fatalf("peer summary = %+v, err=%v", peerSummary, err)
	}
}
