package node

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectTaskBoardStartsSelectedRoleAndWritesBack(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	script := &harnessToolScript{replies: []string{
		"Report delivered and verified",
	}}
	bound := make(chan model.Binding, 2)
	node, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		MCP: fixtureMCPOptions(),
		Model: func(_ context.Context, b model.Binding) (fantasy.LanguageModel, error) {
			bound <- b
			return script, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = node.Stop(context.Background()) }()
	fallback := seedFixtureModelProvider(t, node)
	executor := seedFixtureModelProvider(t, node)
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		defaults, err := store.ReadDefaults(ctx, db)
		if err != nil {
			return err
		}
		config := protocol.DefaultSessionConfig()
		config.Provider, config.Model, config.Mode, config.Permission = fallback.ID, fallback.DefaultModel, protocol.WorkModeCode, protocol.PermissionAsk
		defaults.Config = &config
		_, err = store.SaveDefaults(ctx, db, node.ID(), defaults)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name, role.Instructions = protocol.NewRoleID(), "board-reviewer", "Board Reviewer", "Check the designated configuration fixture."
	role.Model = &protocol.RoleModel{Provider: executor.ID, Model: executor.DefaultModel}
	role.ReadOnly = true
	role.Tools = new([]protocol.PluginConversationTool{}) // reporting is scoped separately from workspace tools
	role = commandFixture(t, node, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}}).Data.(protocol.RoleProfile)
	project := protocol.DefaultProjectsDraft()
	project.Name, project.Path = "Board target", t.TempDir()
	project.Source = protocol.ProjectsSource{Kind: "local"}
	target := commandFixture(t, node, protocol.Command{Kind: "create_project", Data: project}).Data.(protocol.Project)
	feed, err := node.Subscribe(ctx, node.ID(), protocol.Topic{Kind: "node"})
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()

	id := protocol.NewRequestID()
	draft := protocol.StartProjectTaskInput{Task: &id, Project: target.ID, Role: &protocol.RoleReference{ID: role.ID, Revision: role.Revision}, Title: "Check fixture", Message: "Review the configuration."}
	start := protocol.Command{Kind: "start_project_task", Data: &draft}
	first := commandFixture(t, node, start).Data.(protocol.ProjectTaskWork)
	if first.ID != id || first.State != protocol.ProjectTaskWorkQueued || first.Session == nil || first.Turn == nil || first.Source != nil || first.SourceTurn != nil ||
		first.Role == nil || *first.Role != *draft.Role || first.Team != nil || first.ModelExecutor {
		t.Fatalf("board start did not return an independent queued task: %+v", first)
	}
	replay := commandFixture(t, node, start).Data.(protocol.ProjectTaskWork)
	if replay.Session == nil || *replay.Session != *first.Session || replay.Turn == nil || *replay.Turn != *first.Turn {
		t.Fatalf("stable task ID started another conversation: %+v", replay)
	}
	for {
		page := commandFixture(t, node, protocol.Command{Kind: "list_project_task_work", Data: &protocol.ListProjectTaskWorkInput{Task: &id}}).Data.(protocol.ProjectTaskWorkPage)
		if len(page.Tasks) != 1 || page.Tasks[0].Session == nil || *page.Tasks[0].Session != *first.Session {
			t.Fatalf("board read lost its work: %+v", page)
		}
		work := page.Tasks[0]
		if work.State == protocol.ProjectTaskWorkSubmitted {
			if work.Detail != "Report delivered and verified" || work.Revision < 3 || work.ReportTurn == nil || *work.ReportTurn != *first.Turn || work.ReportTurnStartedAt <= 0 {
				t.Fatalf("turn completion report was not written cleanly: %+v", work)
			}
			break
		}
		if _, err := feed.Next(ctx); err != nil {
			t.Fatalf("last task state %+v: %v", work, err)
		}
	}
	select {
	case b := <-bound:
		if b.Provider.ID != executor.ID || b.Config.Mode != protocol.WorkModeCode || !b.Config.Silent {
			t.Fatalf("work ignored its selected read-only role: %+v", b.Config)
		}
	default:
		t.Fatal("work was not executed by a model")
	}
	script.mu.Lock()
	seenRole := strings.Contains(strings.Join(script.seenPrompts, "\n"), role.Instructions)
	offeredReportTool := false
	for _, name := range script.seenTools {
		if name == "report_project_task" {
			offeredReportTool = true
		}
	}
	script.mu.Unlock()
	if !seenRole {
		t.Fatal("selected role instructions did not reach the executor")
	}
	if offeredReportTool {
		t.Fatal("report_project_task must not be injected into execution sessions")
	}
	// Verify SessionTranscriptHost exposes the execution session's visible messages.
	host := nodeModuleHost{node: node, moduleID: "fixture"}
	transcript, err := host.ReadSessionTranscript(ctx, *first.Session, 10)
	if err != nil {
		t.Fatalf("ReadSessionTranscript failed: %v", err)
	}
	foundReply := false
	for _, entry := range transcript {
		if entry.Author == "assistant" && strings.Contains(entry.Text, "Report delivered and verified") {
			foundReply = true
		}
	}
	if !foundReply {
		t.Fatalf("ReadSessionTranscript missing assistant reply: %+v", transcript)
	}
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		sessions, err := store.ReadSessions(ctx, db)
		if err != nil {
			return err
		}
		var count int
		for _, session := range sessions {
			if session.Project == nil || *session.Project != target.ID {
				continue
			}
			count++
			origin := session.ProjectTask
			if origin == nil || origin.Task == nil || *origin.Task != id || origin.Turn != *first.Turn || origin.Source != (protocol.SessionID{}) || origin.SourceTurn != (protocol.TurnID{}) {
				t.Errorf("source-free board task lost its projection: %+v", origin)
			}
		}
		if count != 1 {
			t.Errorf("board task created %d conversations, want 1", count)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
