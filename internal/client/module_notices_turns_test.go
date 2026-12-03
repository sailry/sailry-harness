package client

import (
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDurableNoticeInPlaceUpdateAndUnreadByPage(t *testing.T) {
	t.Parallel()
	node := protocol.NodeID{7}
	nid1 := protocol.NewNotificationID()
	nid2 := protocol.NewNotificationID()

	controller := New(&clientTransport{})
	t.Cleanup(func() { _ = controller.Close() })

	// Observe initial snapshot with two durable notices targeting different pages.
	snap1 := protocol.DefaultSnapshot()
	snap1.Node = node
	snap1.Cursor = 1
	snap1.Notifications = []protocol.NotificationNotice{
		{
			ID:          nid2,
			Sequence:    2,
			TimestampMs: 2000,
			Content: protocol.NotificationDraft{
				Title:   "Other notice",
				Message: "Info",
				Kind:    protocol.NotificationKindInfo,
				Target:  &protocol.NotificationTarget{Page: "page:other"},
			},
		},
		{
			ID:          nid1,
			Sequence:    1,
			TimestampMs: 1000,
			Read:        true,
			Content: protocol.NotificationDraft{
				Title:   "Old brief",
				Message: "Initial",
				Kind:    protocol.NotificationKindInfo,
				Key:     "brief/p1",
				Target:  &protocol.NotificationTarget{Page: "page:example-assistant", Payload: json.RawMessage(`{"v":1}`)},
			},
		},
	}
	controller.feed.observe(snap1)

	if got := controller.Unread(""); got != 1 {
		t.Fatalf("Unread(\"\") = %d, want 1", got)
	}
	if got := controller.Unread("page:example-assistant"); got != 0 {
		t.Fatalf("Unread(example-assistant) = %d, want 0 (already read)", got)
	}
	if got := controller.Unread("page:other"); got != 1 {
		t.Fatalf("Unread(other) = %d, want 1", got)
	}

	var inbox Inbox
	inbox.Merge(node, controller.Notices())
	if inbox.Unread() != 1 || inbox.Unread("") != 1 || inbox.Unread("page:example-assistant") != 0 || inbox.Unread("page:other") != 1 {
		t.Fatalf("unexpected initial inbox unread counts: all=%d durable=%d assistant=%d other=%d",
			inbox.Unread(), inbox.Unread(""), inbox.Unread("page:example-assistant"), inbox.Unread("page:other"))
	}

	// Republish nid1 under the same ID with a new sequence, refreshed content, new payload, and Read=false.
	snap2 := snap1
	snap2.Cursor = 3
	snap2.Notifications = []protocol.NotificationNotice{
		{
			ID:          nid1,
			Sequence:    3,
			TimestampMs: 3000,
			Read:        false,
			Content: protocol.NotificationDraft{
				Title:   "Updated brief",
				Message: "Refreshed body",
				Kind:    protocol.NotificationKindWarning,
				Key:     "brief/p1",
				Target:  &protocol.NotificationTarget{Page: "page:example-assistant", Payload: json.RawMessage(`{"v":2}`)},
			},
		},
		snap1.Notifications[0],
	}
	revBefore := controller.NoticesRevision()
	controller.feed.observe(snap2)
	if controller.NoticesRevision() == revBefore {
		t.Fatal("in-place durable notice update did not advance NoticesRevision")
	}

	notices := controller.Notices()
	if len(notices) != 2 {
		t.Fatalf("in-place update duplicated notice: got %d notices (%+v)", len(notices), notices)
	}
	if notices[0].ID.Target.Notification != nid1 || notices[0].ID.Cursor != 3 || notices[0].Title != "Updated brief" || notices[0].Message != "Refreshed body" || notices[0].NotificationKind != protocol.NotificationKindWarning || notices[0].Read || notices[0].ActionTarget == nil || string(notices[0].ActionTarget.Payload) != `{"v":2}` {
		t.Fatalf("updated notice fields did not refresh in place: %+v", notices[0])
	}
	if got := controller.Unread(""); got != 2 {
		t.Fatalf("Unread(\"\") after republish = %d, want 2", got)
	}
	if got := controller.Unread("page:example-assistant"); got != 1 {
		t.Fatalf("Unread(example-assistant) after republish = %d, want 1", got)
	}

	// Inbox.Merge must also update in place without duplicates and report the republished notice as added.
	added := inbox.Merge(node, notices)
	if len(added) != 1 || added[0].ID.Target.Notification != nid1 || added[0].Title != "Updated brief" {
		t.Fatalf("inbox.Merge did not announce republished notice: %+v", added)
	}
	if merged := inbox.Notices(); len(merged) != 2 || merged[0].ID.Target.Notification != nid1 || merged[0].ID.Cursor != 3 || merged[0].Title != "Updated brief" {
		t.Fatalf("inbox.Merge duplicated or failed to update notice: %+v", merged)
	}
	if inbox.Unread("page:example-assistant") != 1 || inbox.Unread("") != 2 {
		t.Fatalf("inbox unread after republish: assistant=%d all=%d", inbox.Unread("page:example-assistant"), inbox.Unread(""))
	}

	// Resolving nid1 removes it from both Client and Inbox.
	snap3 := snap2
	snap3.Cursor = 4
	snap3.Notifications = []protocol.NotificationNotice{snap1.Notifications[0]}
	controller.feed.observe(snap3)
	if got := controller.Unread("page:example-assistant"); got != 0 {
		t.Fatalf("Unread(example-assistant) after resolve = %d, want 0", got)
	}
	inbox.Merge(node, controller.Notices())
	if inbox.Unread("page:example-assistant") != 0 || len(inbox.Notices()) != 1 {
		t.Fatalf("inbox did not drop resolved notice: %+v", inbox.Notices())
	}
}

func TestTranscriptInputsCarriesTurnOriginAndSuppressesUserBubble(t *testing.T) {
	t.Parallel()
	session := protocol.NewSessionID()
	originTurn := protocol.NewTurnID()
	guideTurn := protocol.NewTurnID()
	startedMs := int64(1_764_320_400_000)
	origin := &protocol.TurnOrigin{
		Module:  "example/assistant",
		Label:   "Daily brief",
		Locales: map[string]string{"zh-CN": "每日简报"},
	}

	// 1. Running origin turn before assistant output or canonical user entry arrives stays visible.
	page := protocol.DefaultConversationPage()
	page.Session = session
	page.Runs = []protocol.ConversationRun{
		{
			Turn:       originTurn,
			Session:    session,
			Kind:       protocol.ConversationRunKindTask,
			Status:     protocol.ConversationStatusRunning,
			Sequence:   1,
			StartedMs:  &startedMs,
			TurnOrigin: origin,
		},
	}
	snap := protocol.ConversationSnapshot{Page: page}
	timeline, _, _ := projectTranscript(snap, nil, projectGuidance(page), false)
	if len(timeline) != 1 || timeline[0] != originTurn {
		t.Fatalf("running origin turn not visible before assistant output: %+v", timeline)
	}
	inputs := TranscriptInputs(page)
	if len(inputs[originTurn]) != 1 || inputs[originTurn][0].Origin == nil || inputs[originTurn][0].Origin.Label != "Daily brief" || inputs[originTurn][0].Message.Text != "" {
		t.Fatalf("unexpected running origin TranscriptInput: %+v", inputs[originTurn])
	}

	// 2. Canonical origin entry suppresses automated prompt text while joined user guidance keeps its text.
	page.Entries = []protocol.ConversationEntry{
		{
			Sequence:    10,
			ID:          "u1",
			Turn:        originTurn,
			Author:      "user",
			TimestampMs: startedMs,
			TurnOrigin:  origin,
			Parts:       []protocol.ConversationPart{{Kind: "text", Data: "Internal wake prompt for model"}},
		},
		{
			Sequence:    11,
			ID:          "g1",
			Turn:        guideTurn,
			Author:      "user",
			TimestampMs: startedMs + 5000,
			Parts:       []protocol.ConversationPart{{Kind: "text", Data: "Also check PR #42"}},
		},
	}
	page.Runs = append(page.Runs, protocol.ConversationRun{
		Turn:     guideTurn,
		Session:  session,
		Kind:     protocol.ConversationRunKindTask,
		Status:   protocol.ConversationStatusCompleted,
		Sequence: 2,
		Guidance: &originTurn,
		Joined:   &originTurn,
	})
	inputs = TranscriptInputs(page)
	if len(inputs[originTurn]) != 2 {
		t.Fatalf("expected origin + joined guidance inputs, got %+v", inputs[originTurn])
	}
	if inputs[originTurn][0].Origin == nil || inputs[originTurn][0].Message.Text != "" || inputs[originTurn][0].OriginDetail != "Internal wake prompt for model" {
		t.Fatalf("origin entry leaked prompt text or missed OriginDetail: %+v", inputs[originTurn][0])
	}
	if inputs[originTurn][1].Origin != nil || inputs[originTurn][1].Message.Text != "Also check PR #42" {
		t.Fatalf("joined user guidance lost its message text: %+v", inputs[originTurn][1])
	}
}
