//go:build mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConversationRendersCapturedSpeakersOnlyOnTheirReplies(t *testing.T) {
	turn := protocol.TurnID{1}
	callID := "more-work"
	page := protocol.DefaultConversationPage()
	page.Runs = []protocol.ConversationRun{{Turn: turn, Status: "running"}}
	page.Entries = []protocol.ConversationEntry{
		{ID: "question", Sequence: 1, Turn: turn, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Please review this"}}},
		{ID: "role", Sequence: 2, Turn: turn, Author: "system", Speaker: "Captured reviewer", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Role answer"}}},
		{ID: "call", Sequence: 3, Turn: turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{ID: &callID, Name: "read_file"}}}},
		{ID: "result", Sequence: 4, Turn: turn, Author: "tool", Parts: []protocol.ConversationPart{{Kind: "tool_result", Data: protocol.ConversationPartToolResultPayload{ID: &callID, Name: "read_file", Summary: &protocol.ToolDetailSummary{}}}}},
		{ID: "lead", Sequence: 5, Turn: turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Ordinary lead reply"}}},
	}
	state := client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Page: page, Drafts: []protocol.ConversationDraft{
		{ID: "stream", Turn: turn, Author: "assistant", Speaker: "Captured team", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Streaming "}, {Kind: "text", Data: "answer"}}},
	}}}
	turns, _, _, _ := Conversation(state, "en")
	for _, block := range turns[0].Reply.Blocks {
		if block.Kind != conversation.TextBlock {
			continue
		}
		want := map[string]string{"Role answer": "Captured reviewer", "Ordinary lead reply": "", "Streaming answer": "Captured team"}
		if label, ok := want[block.Text]; !ok || label != block.Label {
			t.Fatalf("text block lost its independent speaker: %+v", block)
		}
	}
	view := conversation.New()
	tester := uitest.New(func(c *ui.Context) {
		kit.SetPreferences(c, kit.Preferences{})
		ui.Column().Style(style.Size(style.Fill)).Children(func() { conversation.View(c, view, "session", turns, &conversation.Session{}, referenceViewActions{}) })
	}, 900, 1100, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tester.Close()
	tester.Frame()
	tester.Frame()
	var bottom float32
	for _, content := range []string{"Captured reviewer", "Role answer", "Ordinary lead reply", "Captured team", "Streaming answer"} {
		bounds, ok := tester.Find(content)
		if !ok || bounds.Y < bottom {
			t.Fatalf("%q was missing or out of order in the collapsed transcript: %q", content, tester.Texts())
		}
		bottom = bounds.Y + bounds.H
	}
}

func TestConversationDefaultSpeakerAppliesOnlyToPlainReplies(t *testing.T) {
	turn1 := protocol.TurnID{1}
	turn2 := protocol.TurnID{2}
	page := protocol.DefaultConversationPage()
	page.Runs = []protocol.ConversationRun{
		{Turn: turn1, Sequence: 1, Status: "completed"},
		{Turn: turn2, Sequence: 2, Status: "completed"},
	}
	page.Entries = []protocol.ConversationEntry{
		{ID: "u1", Sequence: 1, Turn: turn1, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Hello"}}},
		{ID: "a1", Sequence: 2, Turn: turn1, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Default Sailry answer"}}},
		{ID: "u2", Sequence: 3, Turn: turn2, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: "@FastDev hi"}}},
		{ID: "a2", Sequence: 4, Turn: turn2, Author: "assistant", Speaker: "FastDev", Parts: []protocol.ConversationPart{{Kind: "text", Data: "FastDev answer"}}},
	}
	state := client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Page: page}}
	turns, session, _, _ := Conversation(state, "en")
	customAvatarCalls := 0
	session.DefaultSpeaker = "Sailry"
	session.DefaultSpeakerAvatar = func(c *ui.Context, size float32) {
		customAvatarCalls++
		kit.BeamAvatar(c, "sailry-default", size)
	}
	view := conversation.New()
	tester := uitest.New(func(c *ui.Context) {
		kit.SetPreferences(c, kit.Preferences{})
		ui.Column().Style(style.Size(style.Fill)).Children(func() { conversation.View(c, view, "session", turns, &session, referenceViewActions{}) })
	}, 900, 1100, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tester.Close()
	tester.Frame()
	tester.Frame()
	if customAvatarCalls == 0 {
		t.Fatal("default speaker avatar callback was not called for unaddressed reply")
	}
	var bottom float32
	for _, content := range []string{"Sailry", "Default Sailry answer", "FastDev", "FastDev answer"} {
		bounds, ok := tester.Find(content)
		if !ok || bounds.Y < bottom {
			t.Fatalf("%q was missing or out of order: %q", content, tester.Texts())
		}
		bottom = bounds.Y + bounds.H
	}
}

func TestConversationSpeakerRoleAvatarSurvivesRename(t *testing.T) {
	roleID := protocol.NewRoleID()
	snapshot := protocol.DefaultSnapshot()
	snapshot.Roles = []protocol.RoleProfile{{
		ID:         roleID,
		Revision:   2,
		Name:       "Renamed Coder",
		Appearance: &protocol.ProjectsAppearance{Icon: "panda", Color: "green"},
	}}
	controller := client.New(&conversationTestTransport{snapshot: snapshot})
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = controller.Close() }()
	r := &Runtime{controller: controller}

	turn := protocol.TurnID{9}
	page := protocol.DefaultConversationPage()
	page.Runs = []protocol.ConversationRun{{Turn: turn, Sequence: 1, Status: "completed"}}
	page.Entries = []protocol.ConversationEntry{
		{ID: "u1", Sequence: 1, Turn: turn, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Hi"}}},
		{ID: "a1", Sequence: 2, Turn: turn, Author: "assistant", Speaker: "Old Coder Name", SpeakerRole: &roleID, Parts: []protocol.ConversationPart{{Kind: "text", Data: "Done"}}},
	}
	turns, session, _, _ := Conversation(client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Page: page}}, "en")
	session.Speakers = conversation.SpeakersAddressed
	if len(turns) != 1 || len(turns[0].Reply.Blocks) != 1 || turns[0].Reply.Blocks[0].SpeakerRole != roleID.String() {
		t.Fatalf("projected block lost SpeakerRole: %+v", turns)
	}

	resolvedByRole := 0
	view := conversation.New()
	view.SpeakerRoleAvatar = func(c *ui.Context, speaker, speakerRole string, size float32) bool {
		if speakerRole == roleID.String() && r.speakerRoleAvatar(c, speaker, speakerRole, size) {
			resolvedByRole++
			return true
		}
		return false
	}
	tester := uitest.New(func(c *ui.Context) {
		kit.SetPreferences(c, kit.Preferences{})
		ui.Column().Style(style.Size(style.Fill)).Children(func() { conversation.View(c, view, "session", turns, &session, referenceViewActions{}) })
	}, 900, 900, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tester.Close()
	tester.Frame()
	tester.Frame()
	if resolvedByRole == 0 {
		t.Fatal("speakerRoleAvatar did not resolve renamed role by immutable RoleID")
	}
}
