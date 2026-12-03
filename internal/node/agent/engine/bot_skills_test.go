package engine

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func systemMessageText(call fantasy.Call) string {
	var parts []string
	for _, msg := range call.Prompt {
		if msg.Role != fantasy.MessageRoleSystem {
			continue
		}
		for _, part := range msg.Content {
			if text, ok := part.(fantasy.TextPart); ok {
				parts = append(parts, text.Text)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func lastUserMessageText(call fantasy.Call) string {
	for i := len(call.Prompt) - 1; i >= 0; i-- {
		msg := call.Prompt[i]
		if msg.Role != fantasy.MessageRoleUser {
			continue
		}
		var parts []string
		for _, part := range msg.Content {
			if text, ok := part.(fantasy.TextPart); ok {
				parts = append(parts, text.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func TestBotPrivateSkillsIsolationAndFixedSchemaInDiscussion(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(
			call("own", loadBotSkillTool, `{"skill":"alpha-checklist"}`),
			call("res", readBotSkillResourceTool, `{"skill":"alpha-checklist","path":"references/rules.md"}`),
			call("other", loadBotSkillTool, `{"skill":"beta-secret"}`),
			finish(),
		),
		response(text("Reviewed using alpha-checklist."), finish()),
	}}
	f := newFixture(t, m)

	var botA, botB protocol.RoleProfile
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		a := protocol.DefaultRoleProfile()
		a.ID, a.Key, a.Name, a.Instructions = protocol.NewRoleID(), "alpha-bot", "Alpha Bot", "Alpha specific instructions."
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: a}})
		if err != nil {
			return err
		}
		botA = out.Data.(protocol.RoleProfile)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role_skill", Data: &protocol.PutRoleSkill{
			Role:             botA.ID,
			ExpectedRevision: botA.Revision,
			Skill: protocol.RoleSkill{
				ID:          "alpha-checklist",
				Name:        "Alpha Checklist",
				Description: "Alpha private review steps.",
				Content:     "# Alpha Checklist\nCheck edge cases carefully.",
				Resources:   map[string]string{"references/rules.md": "Rule 1: verify invariants."},
			},
		}})
		if err != nil {
			return err
		}
		botA = out.Data.(protocol.RoleProfile)

		b := protocol.DefaultRoleProfile()
		b.ID, b.Key, b.Name, b.Instructions = protocol.NewRoleID(), "beta-bot", "Beta Bot", "Beta specific instructions."
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: b}})
		if err != nil {
			return err
		}
		botB = out.Data.(protocol.RoleProfile)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role_skill", Data: &protocol.PutRoleSkill{
			Role:             botB.ID,
			ExpectedRevision: botB.Revision,
			Skill: protocol.RoleSkill{
				ID:          "beta-secret",
				Name:        "Beta Secret",
				Description: "Private to Beta only.",
				Content:     "TOP SECRET BETA CONTENT",
			},
		}})
		if err != nil {
			return err
		}
		botB = out.Data.(protocol.RoleProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	draft := protocol.DefaultConversationStart()
	draft.Config = &f.session.Config
	draft.Execution = protocol.ConversationExecutionTeam
	draft.Association = &protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      protocol.LegacyAssistantAssociationKind,
		ID:        "role:" + botA.ID.String(),
	}
	draft.Role = &protocol.RoleReference{ID: botA.ID, Revision: botA.Revision}
	draft.Message.Text = "Please review this design."
	turn := f.command("start_session", &draft).Data.(protocol.QueuedTurn)

	f.start()
	f.waitRun(turn.ID, protocol.ConversationStatusCompleted)

	if m.count() != 2 {
		t.Fatalf("expected 2 model calls, got %d", m.count())
	}
	// Verify fixed schema (no dynamic enum) and no shell/write tools in discussion.
	names := offeredNames(m.calls[0])
	slices.Sort(names)
	if !slices.Equal(names, []string{loadBotSkillTool, readBotSkillResourceTool}) {
		t.Fatalf("expected only bot skill tools in discussion, got %v", names)
	}
	for _, tool := range m.calls[0].Tools {
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"enum"`) {
			t.Fatalf("bot skill tool schema must not contain dynamic enum (breaks Prompt Cache): %s", raw)
		}
	}
	// Single-Bot DM keeps role instructions & bot-skills catalog in stable system[].
	sys := systemMessageText(m.calls[0])
	if !strings.Contains(sys, "Alpha specific instructions.") || !strings.Contains(sys, "alpha-checklist") {
		t.Fatalf("expected single-Bot DM system[] to carry role instructions and bot-skills catalog, got: %s", sys)
	}
	if strings.Contains(sys, "beta-secret") {
		t.Fatalf("bot B private skill leaked into bot A prompt: %s", sys)
	}
	// Second model call must contain Alpha's skill + resource, and reject Beta's private skill.
	secondPrompt := promptText(m.calls[1])
	if !strings.Contains(secondPrompt, "Check edge cases carefully.") || !strings.Contains(secondPrompt, "Rule 1: verify invariants.") {
		t.Fatalf("expected Alpha skill and resource content in tool results: %s", secondPrompt)
	}
	if strings.Contains(secondPrompt, "TOP SECRET BETA CONTENT") {
		t.Fatalf("bot B private skill content leaked to bot A: %s", secondPrompt)
	}
}

func TestGroupChatSpeakerSwitchKeepsSystemAndToolsCacheInvariant(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Alpha reply."), finish()),
		response(text("Beta reply."), finish()),
	}}
	f := newFixture(t, m)

	var botA, botB protocol.RoleProfile
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		a := protocol.DefaultRoleProfile()
		a.ID, a.Key, a.Name, a.Instructions = protocol.NewRoleID(), "alpha-member", "Alpha Member", "ALPHA_ONLY_PROMPT"
		out, _, err := store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: a}})
		if err != nil {
			return err
		}
		botA = out.Data.(protocol.RoleProfile)
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role_skill", Data: &protocol.PutRoleSkill{
			Role:             botA.ID,
			ExpectedRevision: botA.Revision,
			Skill: protocol.RoleSkill{
				ID:          "alpha-only-skill",
				Name:        "Alpha Skill",
				Description: "Only belongs to Alpha.",
				Content:     "Alpha skill body.",
			},
		}})
		if err != nil {
			return err
		}
		botA = out.Data.(protocol.RoleProfile)

		// Bot B intentionally has ZERO private skills to verify tools[] stays
		// byte-identical across speaker switches in the same Group Chat!
		b := protocol.DefaultRoleProfile()
		b.ID, b.Key, b.Name, b.Instructions = protocol.NewRoleID(), "beta-member", "Beta Member", "BETA_ONLY_PROMPT"
		out, _, err = store.ExecuteTeamCommand(f.ctx, db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: b}})
		if err != nil {
			return err
		}
		botB = out.Data.(protocol.RoleProfile)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	draft := protocol.DefaultConversationStart()
	draft.Config = &f.session.Config
	draft.Execution = protocol.ConversationExecutionModel
	draft.Association = &protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      protocol.NamedGroupChatAssociationKind,
		ID:        "design-room",
		Members:   &protocol.GroupChatMembers{Roles: []protocol.RoleID{botA.ID, botB.ID}},
	}
	draft.Message = protocol.ConversationInput{
		Text: "Share thoughts.",
		References: []protocol.ConversationReference{
			{Label: "@Alpha Member", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: botA.ID, Revision: botA.Revision}}},
		},
	}
	turn1 := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
	f.start()
	f.waitRun(turn1.ID, protocol.ConversationStatusCompleted)

	var rev uint64
	if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
		sess, err := store.ReadSession(f.ctx, db, turn1.Session)
		if err == nil {
			rev = sess.Revision
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	turn2 := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
		Session:          turn1.Session,
		ExpectedRevision: rev,
		Message: protocol.ConversationInput{
			Text: "Now Beta weigh in.",
			References: []protocol.ConversationReference{
				{Label: "@Beta Member", Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: botB.ID, Revision: botB.Revision}}},
			},
		},
	}).Data.(protocol.QueuedTurn)
	f.waitRun(turn2.ID, protocol.ConversationStatusCompleted)

	if m.count() != 2 {
		t.Fatalf("expected 2 model calls, got %d", m.count())
	}
	sys1 := systemMessageText(m.calls[0])
	sys2 := systemMessageText(m.calls[1])
	if sys1 != sys2 {
		t.Fatalf("group chat system[] changed across speaker switch (breaks Prompt Cache):\n--- turn 1 ---\n%s\n--- turn 2 ---\n%s", sys1, sys2)
	}
	if strings.Contains(sys1, "ALPHA_ONLY_PROMPT") || strings.Contains(sys2, "BETA_ONLY_PROMPT") {
		t.Fatalf("per-speaker role instructions must not pollute group chat system[]: %s", sys1)
	}
	tools1, _ := json.Marshal(m.calls[0].Tools)
	tools2, _ := json.Marshal(m.calls[1].Tools)
	if string(tools1) != string(tools2) {
		t.Fatalf("group chat tools[] changed across speaker switch (breaks Prompt Cache):\n1: %s\n2: %s", tools1, tools2)
	}
	turn1User := lastUserMessageText(m.calls[0])
	turn2User := lastUserMessageText(m.calls[1])
	if !strings.Contains(turn1User, "ALPHA_ONLY_PROMPT") || !strings.Contains(turn1User, "alpha-only-skill") {
		t.Fatalf("speaker A missing own instructions or private skill in turn context: %s", turn1User)
	}
	if !strings.Contains(turn2User, "BETA_ONLY_PROMPT") || strings.Contains(turn2User, "alpha-only-skill") {
		t.Fatalf("speaker B missing own instructions or leaked speaker A skill: %s", turn2User)
	}
}
