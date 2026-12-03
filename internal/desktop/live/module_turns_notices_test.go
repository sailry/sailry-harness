package live

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOriginTurnConversationProjectionAndQueuedTray(t *testing.T) {
	session := protocol.NewSessionID()
	runningTurn := protocol.NewTurnID()
	queuedTurn := protocol.NewTurnID()
	guideTurn := protocol.NewTurnID()
	startedMs := time.Date(2026, 11, 28, 9, 15, 0, 0, time.UTC).UnixMilli()
	origin := &protocol.TurnOrigin{
		Module:  "code/assistant",
		Label:   "Daily brief",
		Locales: map[string]string{"zh-CN": "每日简报"},
	}

	page := protocol.DefaultConversationPage()
	page.Session = session
	page.Runs = []protocol.ConversationRun{
		{
			Turn:       runningTurn,
			Session:    session,
			Kind:       protocol.ConversationRunKindTask,
			Status:     protocol.ConversationStatusRunning,
			Sequence:   1,
			StartedMs:  &startedMs,
			TurnOrigin: origin,
		},
		{
			Turn:     guideTurn,
			Session:  session,
			Kind:     protocol.ConversationRunKindTask,
			Status:   protocol.ConversationStatusCompleted,
			Sequence: 2,
			Guidance: &runningTurn,
			Joined:   &runningTurn,
		},
		{
			Turn:       queuedTurn,
			Session:    session,
			Kind:       protocol.ConversationRunKindTask,
			Status:     protocol.ConversationStatusQueued,
			Sequence:   3,
			TurnOrigin: &protocol.TurnOrigin{Module: "code/assistant"},
		},
	}
	page.Entries = []protocol.ConversationEntry{
		{
			Sequence:    1,
			ID:          "origin-input",
			Turn:        runningTurn,
			Author:      "user",
			TimestampMs: startedMs,
			TurnOrigin:  origin,
			Parts:       []protocol.ConversationPart{{Kind: "text", Data: "Hidden automated prompt"}},
		},
		{
			Sequence:    2,
			ID:          "guidance-input",
			Turn:        guideTurn,
			Author:      "user",
			TimestampMs: startedMs + 1000,
			Parts:       []protocol.ConversationPart{{Kind: "text", Data: "Check tests too"}},
		},
	}
	page.Queue.Items = []protocol.ConversationPending{
		{
			Turn:    queuedTurn,
			Kind:    protocol.ConversationRunKindTask,
			Preview: "Queued internal wake prompt",
		},
	}

	turns, _, _, queue := Conversation(client.ConversationState{
		Connected: true,
		Snapshot:  protocol.ConversationSnapshot{Page: page},
	}, "en")

	if len(turns) != 1 {
		t.Fatalf("expected 1 rendered turn, got %d (%+v)", len(turns), turns)
	}
	if turns[0].Marker == nil || turns[0].Marker.Label != "Daily brief" || turns[0].Marker.FallbackKey != "turn_origin_module" || turns[0].Marker.Time.IsZero() {
		t.Fatalf("unexpected origin marker: %+v", turns[0].Marker)
	}
	if turns[0].User != "Check tests too" {
		t.Fatalf("turn User should contain only joined user guidance, got %q", turns[0].User)
	}
	if len(queue) != 1 || !queue[0].Notice || queue[0].Text != "" || queue[0].Marker == nil || queue[0].Marker.Label != "Automated run" {
		t.Fatalf("queued origin turn not mapped cleanly: %+v", queue)
	}
}

func TestNoticesProjectionAndOpenNoticeDeepLinkRouting(t *testing.T) {
	node := protocol.NodeID{9}
	nid := protocol.NewNotificationID()
	targetPage := shell.Page("page:fixture-assistant")
	rawPayload := json.RawMessage(`{"brief":"morning-1"}`)

	projected := Notices([]client.Notice{
		{
			ID:               client.NoticeID{Node: node, Cursor: 5, Target: client.NoticeTarget{Kind: "notification", Notification: nid}},
			Kind:             "notification",
			NotificationKind: protocol.NotificationKindInfo,
			Title:            "Morning brief",
			Message:          "2 items",
			ActionTarget:     &protocol.NotificationTarget{Page: string(targetPage), Payload: rawPayload},
			Key:              "brief/morning",
		},
	})
	if len(projected) != 1 || projected[0].Target == nil || projected[0].Target.Page != string(targetPage) || string(projected[0].Target.Payload) != string(rawPayload) {
		t.Fatalf("Notices projection dropped Target: %+v", projected)
	}

	var gotTarget shell.LinkTarget
	handledCount := 0
	assembly := shell.Assemble(func(a *shell.Assembly) {
		a.WorkspacePages = append(a.WorkspacePages, shell.NativePage{
			Page:    targetPage,
			Feature: shell.Feature{ID: "assistant", Label: "notifications"},
			Render:  func(*ui.Context, *shell.App) {},
		})
		a.RegisterLinkHandler(shell.LinkRoute{Kind: shell.LinkPage, Name: string(targetPage)}, func(_ *ui.Context, target shell.LinkTarget, _ shell.LinkActions) error {
			handledCount++
			gotTarget = target
			return nil
		})
	})

	data := &viewmodel.Data{Workspace: &viewmodel.Workspace{Notices: projected}}
	app := shell.NewLiveWithAssembly(data, assembly)
	app.Page = shell.ConversationPage

	// Construct a minimal live Runtime with a local controller to verify OpenNotice routing and Unread.
	snap := protocol.DefaultSnapshot()
	snap.Node = node
	snap.Notifications = []protocol.NotificationNotice{
		{
			ID:          nid,
			Sequence:    5,
			TimestampMs: 5000,
			Content: protocol.NotificationDraft{
				Title:   "Morning brief",
				Message: "2 items",
				Kind:    protocol.NotificationKindInfo,
				Key:     "brief/morning",
				Target:  &protocol.NotificationTarget{Page: string(targetPage), Payload: rawPayload},
			},
		},
	}
	controller := client.New(&conversationTestTransport{snapshot: snap})
	t.Cleanup(func() { _ = controller.Close() })
	r := &Runtime{App: app, controller: controller}
	r.OpenNotice(projected[0].ID)
	if handledCount != 1 {
		t.Fatalf("OpenNotice did not invoke LinkPage handler: calls=%d", handledCount)
	}
	if gotTarget.Node != node || string(gotTarget.Payload) != string(rawPayload) {
		t.Fatalf("LinkPage target mismatch: node=%x payload=%s", gotTarget.Node, gotTarget.Payload)
	}
	if app.Page != targetPage {
		t.Fatalf("OpenNotice did not navigate to %q, got %q", targetPage, app.Page)
	}
}
