package live

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/link"
	nodeplugins "github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func assistantToolsClient(t *testing.T, pkg string, session protocol.SessionID, turn protocol.TurnID, result json.RawMessage) (*client.Client, func() int) {
	t.Helper()
	node := protocol.NodeID{1}
	name := nodeplugins.ToolAlias(pkg, "run_sql")
	id := "call-1"
	summary := &protocol.ToolDetailSummary{Revision: "r1", HasDetails: true}
	foreign := nodeplugins.ToolAlias("another-package", "run_sql")
	transport := &conversationTestTransport{snapshot: protocol.DefaultSnapshot()}
	transport.snapshot.Node = node
	transport.conversation = protocol.DefaultConversationSnapshot()
	transport.conversation.Node = node
	transport.conversation.Page.Session, transport.conversation.Page.Revision = session, 4
	transport.conversation.Page.Entries = []protocol.ConversationEntry{
		{Sequence: 5, ID: "e1", Turn: turn, TimestampMs: 1700, Parts: []protocol.ConversationPart{
			{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{ID: &id, Name: name, Summary: summary}},
			{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{Name: foreign, Summary: summary}},
		}},
		{Sequence: 6, ID: "e2", Turn: turn, TimestampMs: 1800, Parts: []protocol.ConversationPart{
			{Kind: "tool_result", Data: protocol.ConversationPartToolResultPayload{ID: &id, Name: name, Summary: summary}},
		}},
	}
	detail, err := json.Marshal(protocol.ToolDetail{Arguments: json.RawMessage(`{"sql":"select 1"}`), Result: &result, Images: []protocol.ConversationImage{}})
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	transport.handle = func(request protocol.Request) (link.Response, bool) {
		if request.Command.Kind != "read_tool_detail" {
			return link.Response{}, false
		}
		reads++
		input := request.Command.Data.(protocol.CommandReadToolDetailPayload)
		page := protocol.ToolDetailPage{
			Reference:  protocol.ToolDetailReference{Session: input.Session, Turn: input.Turn, Entry: input.Entry, Index: input.Index, Call: input.Call, Revision: input.ExpectedRevision},
			TotalBytes: uint64(len(detail)), Text: string(detail),
		}
		return link.Response{Output: protocol.Output{Kind: "tool_detail", Data: page}}, true
	}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	watched := make(chan struct{}, 8)
	stop, err := controller.WatchConversation(t.Context(), session, func() { watched <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	for {
		if current, exists := controller.Conversation(session); exists && current.Snapshot.Page.Session == session {
			break
		}
		<-watched
	}
	return controller, func() int {
		transport.mu.Lock()
		defer transport.mu.Unlock()
		return reads
	}
}

// TestNativeAssistantTools asserts a mounted assistant publishes the
// package's own calls, with their arguments and result from the tool detail,
// and that a waiter holding the current cursor waits for a change.
func TestNativeAssistantTools(t *testing.T) {
	session, turn := protocol.SessionID{9}, protocol.TurnID{7}
	reference := protocol.PluginReference{Name: "databases-fixture", Digest: strings.Repeat("a", 64)}
	controller, readCount := assistantToolsClient(t, reference.Name, session, turn, json.RawMessage(`{"rows":[[1]]}`))
	runtime, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	native := plugins.NewNativeBinding(t.Context())
	native.Operations = map[string]plugins.HostOperation{}
	scope := protocol.DefaultPluginContext()
	scope.Package = reference
	state := &pluginNativeState{runtime: runtime, scope: scope, native: &native, conversations: map[string]*pluginNativeConversation{
		"chat": {session: session},
	}}
	runtime.beginConversationFrame()
	runtime.watchChild(session)
	awaitConversationFeed(t, runtime, session)
	state.assistantToolOperations()
	next := native.Operations["sailry.nextAssistantTools"]
	read := func(ctx context.Context, cursor string) (string, map[string]pluginAssistantHistory, error) {
		t.Helper()
		body, err := next(ctx, []json.RawMessage{json.RawMessage(`"` + cursor + `"`)})
		if err != nil {
			return "", nil, err
		}
		var value struct {
			Cursor        string                            `json:"cursor"`
			Conversations map[string]pluginAssistantHistory `json:"conversations"`
		}
		if err := json.Unmarshal(body, &value); err != nil {
			t.Fatal(err)
		}
		return value.Cursor, value.Conversations, nil
	}
	// The detail is read on demand: until it arrives the call is left out.
	first, conversations, err := read(t.Context(), "")
	if err != nil || len(conversations["chat"].Calls) != 0 || !conversations["chat"].Connected {
		t.Fatalf("a call without its detail was published: %+v %v", conversations, err)
	}
	runtime.workers.Wait()
	if current, exists := controller.Conversation(session); !exists || current.Snapshot.Page.Revision != 4 {
		t.Fatal("loading a tool detail changed the captured conversation revision")
	}
	runtime.finishConversationFrame()
	runtime.beginConversationFrame()
	runtime.watchChild(session)
	state.refreshAssistantTools()
	if state.assistantTools.cursor == first {
		t.Fatal("a detail arriving at the same page revision was not published")
	}
	second, conversations, err := read(t.Context(), first)
	if err != nil || second == first {
		t.Fatalf("the loaded detail did not change the cursor: %q %q %v", first, second, err)
	}
	history := conversations["chat"]
	if len(history.Calls) != 1 || history.Latest == nil || *history.Latest != "6" || history.Revision != "4" ||
		history.Session == nil || *history.Session != session {
		t.Fatalf("unexpected history: %+v", history)
	}
	call := history.Calls[0]
	if call.Key != turn.String()+":e1-0" || call.Name != "run_sql" || call.State != "returned" || call.TimestampMs != 1700 ||
		string(call.Arguments) != `{"sql":"select 1"}` || string(call.Result) != `{"rows":[[1]]}` ||
		call.Sequence == nil || *call.Sequence != "6" {
		t.Fatalf("unexpected call: %+v", call)
	}
	if source := state.assistantTools.sources["chat"]; source.generation == 0 || source.session != session {
		t.Fatal("the complete assistant tool history has no observed source")
	}
	// A frame with no change keeps the cursor; a waiter on it waits.
	state.refreshAssistantTools()
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := read(cancelled, second); !errors.Is(err, context.Canceled) {
		t.Fatalf("a current cursor returned without a change: %v", err)
	}
	if reads := readCount(); reads != 1 {
		t.Fatalf("the detail was read %d times", reads)
	}
}

func TestNativeAssistantToolsResultIsolation(t *testing.T) {
	const pkg = "databases-fixture"
	const raw = `{"kind":"database_outcome","data":{"kind":"query","data":{"columns":["id"],"rows":[[{"kind":"integer","value":9223372036854775807}]],"affected_rows":18446744073709551615,"truncated":false}}}`
	session := protocol.SessionID{9}
	controller, readCount := assistantToolsClient(t, pkg, session, protocol.TurnID{7}, json.RawMessage(raw))
	current, ok := controller.Conversation(session)
	if !ok {
		t.Fatal("missing assistant conversation")
	}
	calls := client.ToolCalls(current.Snapshot.Page)
	if len(calls) == 0 || calls[0].Reference == nil {
		t.Fatal("missing assistant tool detail reference")
	}
	ref := *calls[0].Reference
	if _, err := controller.ReadConversationDetail(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	r := &Runtime{controller: controller}
	prefix := nodeplugins.ToolAlias(pkg, "")
	native, waiting := r.projectConversationTools(current, func(name string) (string, bool) {
		return strings.CutPrefix(name, prefix)
	}, 64, func(_ protocol.ToolDetailReference, loaded bool) bool { return !loaded })
	if waiting || len(native.Calls) != 1 || string(native.Calls[0].Result) != raw {
		t.Fatalf("native projection did not preserve the exact protocol result: %+v", native.Calls)
	}
	var output protocol.Output
	if err := json.Unmarshal(native.Calls[0].Result, &output); err != nil {
		t.Fatalf("native result is not a protocol output: %v", err)
	}

	state := &pluginNativeState{runtime: r}
	script, waiting := state.assistantHistory(current, prefix)
	if waiting || len(script.Calls) != 1 || script.Calls[0].Key != native.Calls[0].Key {
		t.Fatalf("script did not receive the same tool call: %+v", script.Calls)
	}
	var public struct {
		Data struct {
			Data struct {
				AffectedRows string `json:"affected_rows"`
				Rows         [][]struct {
					Value string `json:"value"`
				} `json:"rows"`
			} `json:"data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(script.Calls[0].Result, &public); err != nil {
		t.Fatalf("script result did not use public decimal strings: %v", err)
	}
	result := public.Data.Data
	if result.AffectedRows != "18446744073709551615" || len(result.Rows) != 1 || len(result.Rows[0]) != 1 || result.Rows[0][0].Value != "9223372036854775807" {
		t.Fatalf("script result lost integer precision: %s", script.Calls[0].Result)
	}

	// Both observers own their bytes; neither can rewrite the Client's detail.
	script.Calls[0].Result[0] = '!'
	if string(native.Calls[0].Result) != raw {
		t.Fatal("script projection changed the native result")
	}
	native.Calls[0].Result[0] = '!'
	cached, ok := controller.ConversationDetail(ref)
	if !ok || cached.Result == nil || string(*cached.Result) != raw || readCount() != 1 {
		t.Fatal("assistant projections changed or reloaded the cached tool result")
	}
}
