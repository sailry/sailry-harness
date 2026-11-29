package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestFlagshipDelegatesAndResumesBuiltinHelpers(t *testing.T) {
	t.Parallel()
	for _, template := range protocol.RoleTemplates() {
		t.Run(template.Key, func(t *testing.T) {
			t.Parallel()
			target := make(chan protocol.SessionID, 1)
			lead := &scriptedModel{scripts: []script{
				response(call("spawn", "spawn_agent", `{"role":"`+template.Key+`","task":"Inspect the evidence","overlap":false}`), finish()),
				response(text("Received the findings"), finish()),
				func(ctx context.Context, request fantasy.Call, yield func(fantasy.StreamPart) bool) {
					args, _ := json.Marshal(map[string]any{"session": <-target, "message": "Check the remaining evidence", "overlap": false})
					response(call("continue", "guide_agent", string(args)), finish())(ctx, request, yield)
				},
				response(text("Received the follow-up"), finish()),
			}}
			child := &scriptedModel{scripts: []script{
				response(text("First findings"), finish()),
				response(text("Remaining findings"), finish()),
			}}
			f := newFixture(t, lead)
			// Materializing a native skill requires the same private profile
			// directory that the Node creates during ordinary startup.
			if err := os.Chmod(f.r.profile, 0o700); err != nil {
				t.Fatal(err)
			}
			const skillInstructions = "Verify the provenance of each source."
			f.r.nativeSkills = []operations.NativeSkillPackage{{
				Package: "web-search",
				Skills:  []protocol.PluginSkill{{Name: "research", Description: "Investigate public sources", Path: "skills/research/SKILL.md"}},
				Tree:    fstest.MapFS{"skills/research/SKILL.md": {Data: []byte(skillInstructions)}},
			}}
			config := f.session.Config
			config.Mode = protocol.WorkModeFlagship
			draft := protocol.DefaultConversationStart()
			draft.Config, draft.Execution, draft.Message.Text = &config, protocol.ConversationExecutionModel, "Investigate this question"
			first := f.command("start_session", &draft).Data.(protocol.QueuedTurn)
			f.r.model = func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
				if binding.Session == first.Session {
					return lead, nil
				}
				return child, nil
			}
			f.start()
			f.waitRun(first.ID, protocol.ConversationStatusCompleted)
			turns := f.childTurns()
			if len(turns) != 1 {
				t.Fatalf("initial %s child turns: %v", template.Key, turns)
			}
			f.waitRun(turns[0], protocol.ConversationStatusCompleted)
			if child.count() != 1 || !strings.Contains(promptText(lead.calls[0]), template.Key+" ("+template.Name+")") {
				t.Fatalf("parent failed to offer and run %s: children %v, model calls %d", template.Key, turns, child.count())
			}
			var childSession protocol.SessionID
			var frozenRole protocol.RoleID
			if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
				bots, err := store.ReadRoles(f.ctx, db)
				if err != nil {
					return err
				}
				parent, err := store.ReadSession(f.ctx, db, first.Session)
				if err != nil {
					return err
				}
				if len(bots) != 0 || len(parent.Roles.DelegationProfiles()) != 0 || len(first.Roles.Profiles) != 0 {
					t.Fatalf("hidden helper in the configured roster: catalog %v, session %+v, turn %+v", bots, parent.Roles, first.Roles)
				}
				frozen, err := store.ReadChildRole(f.ctx, db, turns[0])
				if err != nil {
					return err
				}
				if frozen == nil || frozen.ID == (protocol.RoleID{}) || frozen.Key != template.Key || !frozen.ReadOnly || frozen.Instructions != template.Instructions {
					t.Fatalf("unexpected founding helper: %+v", frozen)
				}
				frozenRole = frozen.ID
				run, err := store.ReadAgentRun(f.ctx, db, turns[0])
				if err != nil {
					return err
				}
				childSession = run.Session
				session, err := store.ReadSession(f.ctx, db, childSession)
				if err == nil && (session.Config.Mode != protocol.WorkModePlan || session.Config.Model != config.Model || session.Config.Permission != config.Permission) {
					t.Fatalf("child configuration: %+v", session.Config)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			target <- childSession
			next := f.command("submit_turn", &protocol.CommandSubmitTurnPayload{
				Session: first.Session, ExpectedRevision: first.Revision, Message: protocol.ConversationInput{Text: "Continue the investigation"},
			}).Data.(protocol.QueuedTurn)
			f.waitRun(next.ID, protocol.ConversationStatusCompleted)
			f.r.workers.Wait()
			turns = f.childTurns()
			if len(turns) != 2 || child.count() != 2 {
				t.Fatalf("resumed %s: %d turns, %d model calls", template.Key, len(turns), child.count())
			}
			if err := f.db.Node.Read(f.ctx, func(db *sql.Conn) error {
				role, err := store.ReadChildRole(f.ctx, db, turns[1])
				if err == nil && (role == nil || role.ID != frozenRole || role.Instructions != template.Instructions) {
					t.Fatalf("resumed a different helper: %+v", role)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			for _, request := range child.calls {
				prompt := promptText(request)
				if !strings.Contains(prompt, template.Instructions) || slices.Contains(offeredNames(request), "spawn_agent") {
					t.Fatalf("child lost its policy or could delegate: %s", prompt)
				}
				if template.Key == "research" && !strings.Contains(prompt, skillInstructions) {
					t.Fatalf("Research did not receive its registered skill: %s", prompt)
				}
			}
		})
	}
}
