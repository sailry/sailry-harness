package engine

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestParseFollowUps(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("长", 70)
	for _, row := range []struct {
		name string
		raw  string
		want []string
	}{
		{"plain array", `["How do I roll back?", "Show the script"]`, []string{"How do I roll back", "Show the script"}},
		{"code fence", "```json\n[\"部署失败怎么办？\",\"再详细一点。\"]\n```", []string{"部署失败怎么办", "再详细一点"}},
		{"prose around", `Here you go: ["One", "Two"] hope it helps`, []string{"One", "Two"}},
		{"numbering, quotes and lines", `["1. \"First\"", "- Second\nline", "• Third…"]`, []string{"First", "Second line", "Third"}},
		{"empties and duplicates", `["", "  ", "Again", "again!", 7, null, "Next"]`, []string{"Again", "Next"}},
		{"at most four", `["A", "B", "C", "D", "E"]`, []string{"A", "B", "C", "D"}},
		{"long text is cut by runes", `["` + long + `"]`, []string{strings.Repeat("长", followUpRunes)}},
		{"empty array", `[]`, nil},
		{"not JSON", `Roll back, or show the script`, nil},
		{"objects", `[{"text": "Roll back"}]`, nil},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := parseFollowUps(row.raw); !slices.Equal(got, row.want) {
				t.Fatalf("parsed %q, want %q", got, row.want)
			}
		})
	}
}

func TestFollowUpPromptBounds(t *testing.T) {
	t.Parallel()
	reply := strings.Repeat("前", 2000) + "结论：是否继续？"
	prompt := followUpPrompt(strings.Repeat("问", 1000), reply)
	if len(prompt) > followUpUserBytes+followUpReplyBytes+128 {
		t.Fatalf("the prompt is %d bytes", len(prompt))
	}
	if !strings.Contains(prompt, "结论：是否继续？") || !strings.HasPrefix(prompt, "User's last message:\n<user>\n问") {
		t.Fatalf("the prompt lost the reply's end or the user's message:\n%s", prompt)
	}
	if !utf8.ValidString(prompt) {
		t.Fatal("clipping split a rune")
	}
	if prompt := followUpPrompt("  ", "Done"); strings.Contains(prompt, "<user>") {
		t.Fatalf("an empty message still has its section:\n%s", prompt)
	}
}

func TestFollowUpTurnSkips(t *testing.T) {
	t.Parallel()
	provider := protocol.DefaultConversationProvider()
	eligible := func() (*store.AgentInvocation, protocol.ConversationRun) {
		run := protocol.DefaultConversationRun()
		run.Kind, run.Status = protocol.ConversationRunKindTask, protocol.ConversationStatusCompleted
		return &store.AgentInvocation{Provider: &provider, Run: run}, run
	}
	if inv, run := eligible(); !followUpTurn(inv, run) {
		t.Fatal("a completed user turn earns no suggestions")
	}
	origin := &protocol.TurnOrigin{Module: "reminders"}
	for _, row := range []struct {
		name   string
		change func(*store.AgentInvocation, *protocol.ConversationRun)
	}{
		{"failed", func(_ *store.AgentInvocation, run *protocol.ConversationRun) {
			run.Status = protocol.ConversationStatusFailed
		}},
		{"cancelled", func(_ *store.AgentInvocation, run *protocol.ConversationRun) {
			run.Status = protocol.ConversationStatusCancelled
		}},
		{"interrupted", func(_ *store.AgentInvocation, run *protocol.ConversationRun) {
			run.Status = protocol.ConversationStatusInterrupted
		}},
		{"compaction", func(_ *store.AgentInvocation, run *protocol.ConversationRun) {
			run.Kind = protocol.ConversationRunKindCompaction
		}},
		{"notice", func(_ *store.AgentInvocation, run *protocol.ConversationRun) { run.Notice = true }},
		{"package continuation", func(_ *store.AgentInvocation, run *protocol.ConversationRun) {
			run.Continuation = &protocol.ConversationContinuation{}
		}},
		{"module turn", func(inv *store.AgentInvocation, run *protocol.ConversationRun) {
			inv.Run.TurnOrigin, run.TurnOrigin = origin, origin
		}},
		{"channel sender", func(inv *store.AgentInvocation, _ *protocol.ConversationRun) {
			inv.Message.ExternalSender = &protocol.ConversationExternalSender{}
		}},
		{"no provider", func(inv *store.AgentInvocation, _ *protocol.ConversationRun) { inv.Provider = nil }},
	} {
		inv, run := eligible()
		row.change(inv, &run)
		if followUpTurn(inv, run) {
			t.Errorf("a %s turn earns suggestions", row.name)
		}
	}
}

// TestFollowUpSuggestions runs two turns with suggestions on: each completed
// turn makes one more request, the turn's run keeps its result, the later
// turn supersedes it, and neither model context nor history reads it.
func TestFollowUpSuggestions(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Run the release script from the main branch."), finish()),
		response(text("```json\n[\"Roll back the release\", \"1. Show the deploy script.\", \"roll back the release\"]\n```"), finish()),
	}}
	f := newFixture(t, m)
	f.r.followUps = true
	f.start()
	first := f.submit("How do I deploy?")
	f.waitRun(first, protocol.ConversationStatusCompleted)
	f.r.workers.Wait()
	want := []string{"Roll back the release", "Show the deploy script"}
	if run := f.run(first); !slices.Equal(run.Suggestions, want) {
		t.Fatalf("the run holds %q, want %q", run.Suggestions, want)
	}
	if m.count() != 2 {
		t.Fatalf("the turn made %d requests, want its reply and one suggestion request", m.count())
	}
	m.mu.Lock()
	request := m.calls[1]
	m.mu.Unlock()
	if len(request.Tools) != 0 || !strings.Contains(requestText(request, true), followUpInstruction) {
		t.Fatalf("the suggestion request offered %d tools or another instruction:\n%s", len(request.Tools), requestText(request, true))
	}
	if body := requestText(request, false); !strings.Contains(body, "How do I deploy?") || !strings.Contains(body, "Run the release script from the main branch.") {
		t.Fatalf("the suggestion request does not quote the turn:\n%s", body)
	}

	m.mu.Lock()
	m.scripts = append(m.scripts,
		response(call("load-history", "tool_search", `{"query":"select:read_session"}`), finish()),
		response(
			call("detail", callToolName, fmt.Sprintf(`{"name":"read_session","arguments":{"session":%q}}`, f.session.ID.String())),
			call("overview", callToolName, fmt.Sprintf(`{"name":"read_session","arguments":{"mode":"overview","session":%q}}`, f.session.ID.String())),
			finish(),
		),
		response(text("The history is read."), finish()),
		response(text(`["Thanks"]`), finish()),
	)
	m.mu.Unlock()
	second := f.submit("Read this conversation's history.")
	f.waitRun(second, protocol.ConversationStatusCompleted)
	f.r.workers.Wait()
	if run := f.run(second); !slices.Equal(run.Suggestions, []string{"Thanks"}) {
		t.Fatalf("the later turn holds %q", run.Suggestions)
	}
	m.mu.Lock()
	calls := slices.Clone(m.calls)
	m.mu.Unlock()
	if len(calls) != 6 {
		t.Fatalf("the turns made %d requests, want 6", len(calls))
	}
	for i, request := range calls[2:] {
		for _, suggestion := range want {
			if strings.Contains(promptText(request), suggestion) {
				t.Fatalf("request %d reads the suggestion %q:\n%s", i+2, suggestion, promptText(request))
			}
		}
	}
	records, err := json.Marshal(f.state().Records)
	if err != nil {
		t.Fatal(err)
	}
	for _, suggestion := range want {
		if strings.Contains(string(records), suggestion) {
			t.Fatalf("canonical history holds the suggestion %q", suggestion)
		}
	}
	// Saving again for the superseded turn writes nothing.
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, ok, err := store.SaveTurnSuggestions(f.ctx, db, first, []string{"Late"})
		if ok {
			t.Error("a superseded turn took new suggestions")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// TestFollowUpSuggestionsReachObservers follows the conversation feed into a
// Client projection: the completed run arrives first, its suggestions after.
func TestFollowUpSuggestionsReachObservers(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Use the release script."), finish()),
		response(text(`["Roll back the release"]`), finish()),
	}}
	f := newFixture(t, m)
	f.r.followUps = true
	unlock := f.r.LockPublication()
	reservation := f.r.feed.Reserve(f.session.ID, make(chan struct{}))
	t.Cleanup(func() { _ = reservation.Close() })
	var snapshot protocol.ConversationSnapshot
	err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		snapshot, err = store.ReadConversationSnapshot(f.ctx, db, f.session.ID, 20, reservation.Drafts)
		return err
	})
	stream := reservation.Subscribe(snapshot)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	projection := client.NewConversationProjection(f.node, f.session.ID, 1)
	f.start()
	turn := f.submit("How do I deploy?")
	completed := false
	for {
		update, err := stream.Next(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = projection.Apply(1, update); err != nil {
			t.Fatal(err)
		}
		runs := projection.Snapshot().Page.Runs
		index := slices.IndexFunc(runs, func(run protocol.ConversationRun) bool { return run.Turn == turn })
		if index < 0 {
			continue
		}
		if len(runs[index].Suggestions) > 0 {
			if !completed || runs[index].Status != protocol.ConversationStatusCompleted || !slices.Equal(runs[index].Suggestions, []string{"Roll back the release"}) {
				t.Fatalf("observers saw %+v, completed first: %v", runs[index], completed)
			}
			return
		}
		completed = completed || runs[index].Status == protocol.ConversationStatusCompleted
	}
}

func TestFollowUpSuggestionsOff(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{response(text("Done."), finish())}}
	f := newFixture(t, m)
	f.r.followUps = true
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, _, err := store.SaveSuggestionSettings(f.ctx, db, protocol.ConversationSuggestionSettings{Enabled: false})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.start()
	turn := f.submit("Finish the task.")
	f.waitRun(turn, protocol.ConversationStatusCompleted)
	f.r.workers.Wait()
	if m.count() != 1 || len(f.run(turn).Suggestions) != 0 {
		t.Fatalf("suggestions off still made %d requests and stored %q", m.count(), f.run(turn).Suggestions)
	}
}

func TestSaveTurnSuggestionsLatestActiveRun(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{response(text("First."), finish())}}
	f := newFixture(t, m)
	f.start()
	first := f.submit("First request")
	f.waitRun(first, protocol.ConversationStatusCompleted)
	f.r.Stop()
	second := f.submit("Queued request")
	save := func(turn protocol.TurnID) bool {
		t.Helper()
		var ok bool
		if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
			var err error
			_, ok, err = store.SaveTurnSuggestions(f.ctx, db, turn, []string{"Next"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if save(first) || save(second) {
		t.Fatal("suggestions saved behind a queued turn or on a turn that has not completed")
	}
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(f.ctx, "UPDATE agent_runs SET body=json_set(body,'$.joined',?1) WHERE turn=?2", first.String(), second.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !save(first) || !slices.Equal(f.run(first).Suggestions, []string{"Next"}) {
		t.Fatal("guidance the turn joined superseded its suggestions")
	}
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(f.ctx, "UPDATE sessions SET state='archived' WHERE id=?1", f.session.ID.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if save(first) {
		t.Fatal("an archived conversation took suggestions")
	}
}

func (f *engineFixture) run(turn protocol.TurnID) protocol.ConversationRun {
	f.t.Helper()
	var run protocol.ConversationRun
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		var err error
		run, err = store.ReadAgentRun(f.ctx, db, turn)
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	return run
}
