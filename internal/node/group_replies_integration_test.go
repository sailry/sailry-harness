//go:build integration

package node

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type replyGroupModule struct{ serviceTestModule }

func (replyGroupModule) ProvidesDiscussionTools() bool { return true }

func (replyGroupModule) DirectoryDiscussions() []store.DirectoryDiscussion {
	return []store.DirectoryDiscussion{{Namespace: "studio", Kind: "group", Directory: store.DirectoryTeam}}
}

type groupReplyModel struct {
	harnessToolScript
	first           sync.Once
	started, resume chan struct{}
}

func (m *groupReplyModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	m.first.Do(func() {
		close(m.started)
		select {
		case <-m.resume:
		case <-ctx.Done():
		}
	})
	return m.harnessToolScript.Stream(ctx, call)
}

func TestAddressedGroupRequestReplay(t *testing.T) {
	script := &groupReplyModel{started: make(chan struct{}), resume: make(chan struct{})}
	resume := sync.OnceFunc(func() { close(script.resume) })
	defer resume()
	owner, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "node"), Options{
		MCP:      fixtureMCPOptions(),
		Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{replyGroupModule{"studio"}}},
		Model:    func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Stop(context.Background()) })
	channel := seedFixtureModelProvider(t, owner)
	group := protocol.DefaultTeamProfile()
	group.ID, group.Key, group.Name = protocol.NewTeamID(), "group", "Group"
	draft := protocol.DefaultConversationStart()
	draft.Association = &protocol.ConversationAssociation{Namespace: "studio", Kind: "group", ID: group.ID.String()}
	draft.Message.Text = "Each give your opinion"
	for _, name := range []string{"reviewer", "writer"} {
		role := protocol.DefaultRoleProfile()
		role.ID, role.Key, role.Name = protocol.NewRoleID(), name, name
		role.Model = &protocol.RoleModel{Provider: channel.ID, Model: channel.DefaultModel}
		role = acceptanceDo[protocol.RoleProfile](t, owner, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role}})
		group.Members = append(group.Members, role.ID)
		draft.Message.References = append(draft.Message.References, protocol.ConversationReference{
			Label: name, Target: protocol.ConversationReferenceTarget{Kind: "agent", Data: protocol.RoleReference{ID: role.ID, Revision: role.Revision}},
		})
	}
	group.Lead = &group.Members[1]
	acceptanceDo[protocol.TeamProfile](t, owner, protocol.Command{Kind: "put_team", Data: &protocol.CommandPutTeamPayload{Team: group}})
	caller := owner.ID()
	request := protocol.NewRequest(caller, protocol.Command{Kind: "start_session", Data: &draft})
	send := func(req protocol.Request) protocol.QueuedTurn {
		result, failure := acceptanceRequest[protocol.QueuedTurn](t, owner, req, acceptanceWait)
		if failure != nil {
			t.Fatal(failure)
		}
		return result
	}
	first := send(request)
	if replay := send(request); replay.ID != first.ID || replay.Session != first.Session {
		t.Fatalf("replayed group request returned another turn: %+v", replay)
	}
	select {
	case <-script.started:
	case <-time.After(acceptanceWait):
		t.Fatal("first speaker did not start")
	}
	msg := draft.Message
	msg.Text = "Give a second opinion"
	queued := protocol.NewRequest(caller, protocol.Command{Kind: "queue_turn", Data: &protocol.CommandQueueTurnPayload{
		Session: first.Session, ExpectedRevision: first.Revision, Message: msg, AutoStart: true,
	}})
	second := send(queued)
	if second.ID == first.ID || second.Session != first.Session || send(queued).ID != second.ID {
		t.Fatal("busy group did not admit one independent follow-up")
	}
	resume()
	lastStates := ""
	acceptanceEventually(t, "both addressed messages completed for both members", func() bool {
		var total, completed int
		var states string
		err := owner.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
			return db.QueryRowContext(t.Context(), `SELECT count(*),count(CASE WHEN json_extract(a.body,'$.status')='completed' THEN 1 END),coalesce(group_concat(json_extract(a.body,'$.status') || ':' || coalesce(json_extract(a.body,'$.error.message'),'')), '')
				FROM turns t JOIN agent_runs a ON a.turn=t.id WHERE t.request IN (?1,?2) AND t.caller=?3`, request.ID.String(), queued.ID.String(), caller[:]).Scan(&total, &completed, &states)
		})
		if err != nil {
			t.Fatal(err)
		}
		if lastStates != states {
			t.Logf("reply turns: %d %s", total, states)
			lastStates = states
		}
		return total == 4 && completed == 4
	})
	if send(request).ID != first.ID || send(queued).ID != second.ID {
		t.Fatal("replaying the completed group launched another turn")
	}
	var turns int
	if err := owner.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
		return db.QueryRowContext(t.Context(), "SELECT count(*) FROM turns WHERE request=?1 AND caller=?2", request.ID.String(), caller[:]).Scan(&turns)
	}); err != nil || turns != len(group.Members) {
		t.Fatalf("completed group replay has %d turns: %v", turns, err)
	}
}
