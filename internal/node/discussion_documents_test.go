package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	briefnode "github.com/sailry/sailry-harness/modules/brief/node"
)

func TestSailryBotDiscussionDocuments(t *testing.T) {
	t.Parallel()
	script := &agentToolScript{}
	owner := startHarnessModuleNode(t, nil, func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil })
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model = seedFixtureModelProvider(t, owner).ID, "fixture"
	config.Mode, config.Permission = protocol.WorkModePlan, protocol.PermissionAsk
	start := protocol.DefaultConversationStart()
	start.Config, start.Execution, start.UseExplicitConfig = &config, protocol.ConversationExecutionModel, true
	start.Message = protocol.ConversationInput{Text: "Create an HTML document"}
	created := func(raw string) protocol.ArtifactSummary {
		var response struct {
			Data protocol.OutputArtifactWrittenPayload
		}
		if err := json.Unmarshal([]byte(raw), &response); err != nil {
			t.Errorf("decode written artifact %q: %v", raw, err)
		}
		return response.Data.Artifact
	}
	run := func() protocol.QueuedTurn {
		command := protocol.Command{Kind: "start_session", Data: start}
		wire, err := json.Marshal(command)
		if err != nil {
			t.Fatalf("encode conversation start: %v", err)
		}
		if err := json.Unmarshal(wire, new(protocol.Command)); err != nil {
			t.Fatalf("decode conversation start: %v", err)
		}
		turn := commandFixture(t, owner, command).Data.(protocol.QueuedTurn)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if run := waitDiagnosticTurn(t, ctx, owner, turn.ID); run.Status != protocol.ConversationStatusCompleted {
			t.Fatalf("conversation did not complete without confirmation: %+v", run)
		}
		return turn
	}
	script.reset(func(step int, _ map[string]string) [][3]string {
		switch step {
		case 1:
			return [][3]string{{"discover", "tool_search", `{"query":"select:write_brief"}`}}
		case 2:
			return [][3]string{{"other", "write_brief", `{"title":"Private source", "html":"<p>Other session text</p>"}`}}
		}
		return nil
	})
	source := run()
	script.mu.Lock()
	other := created(script.results["other"])
	script.mu.Unlock()
	if other.Session != source.Session || other.Revision != 1 {
		t.Fatalf("missing source document: %+v", other)
	}

	start.Association = &protocol.ConversationAssociation{Namespace: "example-product", Kind: protocol.GroupChatAssociationKind, ID: "sailry"}
	var first protocol.ArtifactSummary
	script.reset(func(step int, results map[string]string) [][3]string {
		switch step {
		case 1:
			return [][3]string{
				{"create", "write_brief", `{"title":"Original","html":"<p onclick=\"ignore()\">First draft</p><script>ignore()</script>"}`},
				{"read_other", "read_brief", fmt.Sprintf(`{"id":%q}`, other.ID.String())},
				{"write_other", "write_brief", fmt.Sprintf(`{"id":%q,"expected_revision":1,"title":"Wrong session","html":"<p>Do not write</p>"}`, other.ID.String())},
				{"list_other", "list_briefs", fmt.Sprintf(`{"after":%q}`, other.ID.String())},
				{"preview", "write_brief", `{"kind":"preview","title":"Preview","html":"<script>ignore()</script>"}`},
			}
		case 2:
			first = created(results["create"])
			return [][3]string{
				{"read", "read_brief", fmt.Sprintf(`{"id":%q}`, first.ID.String())},
				{"revise", "write_brief", fmt.Sprintf(`{"id":%q,"expected_revision":1,"kind":"document","title":"Revised","html":"<p>Latest draft</p>"}`, first.ID.String())},
			}
		case 3:
			return [][3]string{
				{"stale", "write_brief", fmt.Sprintf(`{"id":%q,"expected_revision":1,"title":"Stale","html":"<p>Do not overwrite</p>"}`, first.ID.String())},
				{"historical", "read_brief", fmt.Sprintf(`{"id":%q,"revision":1}`, first.ID.String())},
				{"latest", "read_brief", fmt.Sprintf(`{"id":%q}`, first.ID.String())},
				{"list", "list_briefs", `{}`},
			}
		}
		return nil
	})
	bot := run()
	script.mu.Lock()
	defer script.mu.Unlock()
	for _, name := range []string{"list_briefs", "read_brief", "write_brief"} {
		if len(script.offered) == 0 || !slices.Contains(script.offered[0], name) {
			t.Fatalf("Bot did not receive %s: %v", name, script.offered)
		}
	}
	for _, name := range []string{"load_skill", "read_file", "write_file", "list_sessions", "present_files"} {
		if slices.Contains(script.offered[0], name) {
			t.Errorf("unrelated tool %s in Bot document capture", name)
		}
	}
	if !strings.Contains(script.prompts[0], "The returned card already delivers the document") {
		t.Error("Bot did not receive the brief document guidance")
	}
	if first.Session != bot.Session || first.Revision != 1 || first.Kind != protocol.ArtifactKindDocument || first.Package != briefnode.ArtifactReference() {
		t.Fatalf("created artifact = %+v", first)
	}
	revised := created(script.results["revise"])
	if revised.Session != bot.Session || revised.ID != first.ID || revised.Revision != 2 || revised.Package != first.Package || revised.CreatedAt != first.CreatedAt {
		t.Fatalf("revised artifact = %+v", revised)
	}
	for _, want := range []struct {
		call, html string
		artifact   protocol.ArtifactSummary
		latest     uint32
	}{
		{"read", "<p>First draft</p>", first, 1},
		{"historical", "<p>First draft</p>", first, 2},
		{"latest", "<p>Latest draft</p>", revised, 2},
	} {
		var result struct{ Data protocol.ArtifactContent }
		if err := json.Unmarshal([]byte(script.results[want.call]), &result); err != nil || result.Data.Artifact != want.artifact || result.Data.LatestRevision != want.latest || result.Data.Html != want.html || result.Data.View != nil {
			t.Errorf("%s returned %q: %v", want.call, script.results[want.call], err)
		}
	}
	var listed struct{ Data protocol.ArtifactPage }
	if err := json.Unmarshal([]byte(script.results["list"]), &listed); err != nil || len(listed.Data.Items) != 1 || listed.Data.Items[0] != revised {
		t.Errorf("list returned %q: %v", script.results["list"], err)
	}
	for _, call := range []string{"read_other", "write_other", "list_other"} {
		if result := script.results[call]; result == "" || strings.Contains(result, "Other session text") || strings.Contains(result, "Private source") {
			t.Errorf("%s returned %q", call, result)
		}
	}
	if err := owner.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
		for session, want := range map[protocol.SessionID]protocol.ArtifactSummary{source.Session: other, bot.Session: revised} {
			page, err := store.ListArtifacts(t.Context(), db, session, nil, 32)
			if err != nil {
				return err
			}
			if len(page.Items) != 1 || page.Items[0] != want {
				t.Errorf("stored artifacts in %s = %+v", session, page.Items)
			}
		}
		history, err := store.ReadConversation(t.Context(), db, bot.Session, nil, 100)
		if err != nil {
			return err
		}
		if len(history.Page.Approvals) != 4 {
			t.Errorf("expected four admitted writes, got %+v", history.Page.Approvals)
		}
		for _, approval := range history.Page.Approvals {
			if approval.State != protocol.ConversationApprovalStateApproved || approval.Source != protocol.ConversationApprovalSourceStorage || approval.CanRemember {
				t.Errorf("document write did not use automatic storage approval: %+v", approval)
			}
		}
		cards := make(map[string]protocol.ArtifactSummary)
		failures := make(map[string]protocol.ErrorCode)
		for _, entry := range history.Page.Entries {
			for _, part := range entry.Parts {
				result, ok := part.Data.(*protocol.ConversationPartToolResultPayload)
				if !ok || result.ID == nil || result.Summary == nil {
					continue
				}
				if result.Summary.Failure != nil && result.Summary.Failure.Code != nil {
					failures[*result.ID] = *result.Summary.Failure.Code
				}
				for _, publication := range result.Summary.Publications {
					if artifact, ok := publication.Block.Data.(*protocol.ToolContentBlockArtifactPayload); ok {
						cards[*result.ID] = artifact.Artifact
					}
				}
			}
		}
		if len(cards) != 2 || cards["create"] != first || cards["revise"] != revised {
			t.Errorf("native artifact cards = %+v", cards)
		}
		for call, code := range map[string]protocol.ErrorCode{
			"read_other": protocol.ErrorCodePermissionDenied, "write_other": protocol.ErrorCodePermissionDenied,
			"list_other": protocol.ErrorCodePermissionDenied, "preview": protocol.ErrorCodeInvalidRequest, "stale": protocol.ErrorCodeRevisionConflict,
		} {
			if failures[call] != code {
				t.Errorf("%s recorded error %q, want %q", call, failures[call], code)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
