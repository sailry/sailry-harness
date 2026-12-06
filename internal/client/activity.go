package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type NoticeTarget struct {
	Kind         string
	Notification protocol.NotificationID
	Session      protocol.SessionID
	Terminal     protocol.TerminalID
}

type NoticeID struct {
	Node   protocol.NodeID `json:"node"`
	Cursor uint64          `json:"cursor"`
	Target NoticeTarget    `json:"target"`
}

func (target NoticeTarget) MarshalJSON() ([]byte, error) {
	switch target.Kind {
	case "notification":
		return json.Marshal(map[string]any{"Notification": target.Notification})
	case "session":
		return json.Marshal(map[string]any{"Session": target.Session})
	case "terminal":
		return json.Marshal(map[string]any{"Terminal": target.Terminal})
	default:
		return nil, fmt.Errorf("unknown notification target %q", target.Kind)
	}
}

func (target *NoticeTarget) UnmarshalJSON(body []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return err
	}
	if len(fields) != 1 {
		return fmt.Errorf("invalid notification target")
	}
	for kind, value := range fields {
		switch kind {
		case "Notification":
			target.Kind = "notification"
			return json.Unmarshal(value, &target.Notification)
		case "Session":
			target.Kind = "session"
			return json.Unmarshal(value, &target.Session)
		case "Terminal":
			target.Kind = "terminal"
			return json.Unmarshal(value, &target.Terminal)
		}
	}
	return fmt.Errorf("invalid notification target")
}

type Notice struct {
	ID               NoticeID                           `json:"id"`
	Project          *protocol.ProjectID                `json:"project"`
	Worktree         *protocol.WorktreeID               `json:"worktree"`
	Title            string                             `json:"title"`
	Message          string                             `json:"message"`
	Error            *protocol.Fault                    `json:"error"`
	Presentation     *protocol.NotificationPresentation `json:"presentation"`
	Kind             string                             `json:"-"`
	NotificationKind protocol.NotificationKind          `json:"-"`
	Read             bool                               `json:"read"`
	Package          string                             `json:"package"`
	Session          *protocol.SessionID                `json:"session"`
	TimestampMs      *int64                             `json:"timestamp_ms"`
	Details          *protocol.NotificationDetails      `json:"details"`
	ActionTarget     *protocol.NotificationTarget       `json:"target,omitempty"`
	Key              string                             `json:"key,omitempty"`
}

func (notice Notice) MarshalJSON() ([]byte, error) {
	type plain Notice
	var kind any
	switch notice.Kind {
	case "notification":
		kind = map[string]any{"Notification": notice.NotificationKind}
	case "completed":
		kind = "Completed"
	case "failed":
		kind = "Failed"
	case "approval":
		kind = "Approval"
	case "input":
		kind = "Input"
	default:
		return nil, fmt.Errorf("unknown notification kind %q", notice.Kind)
	}
	return json.Marshal(struct {
		plain
		Kind any `json:"kind"`
	}{plain(notice), kind})
}

func (notice Notice) Target() NoticeTarget {
	if notice.Session != nil {
		return NoticeTarget{Kind: "session", Session: *notice.Session}
	}
	return notice.ID.Target
}

// Notices includes the durable inbox and transient attention transitions reduced
// before UI invalidations can coalesce. It returns an independent read copy.
func (client *Client) Notices() []Notice {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return copyValue(client.feed.notices)
}

// NoticesRevision counts changes to the notice list returned by Notices and
// ReadNotices. Equal revisions mean equal notices across unrelated Node events.
func (client *Client) NoticesRevision() uint64 {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.feed.revision
}

// ReadNotices returns a shared read-only view of the current notice list and
// its revision without copying nested structs. Callers must not modify the
// returned slice or any pointer reachable from its elements.
func (client *Client) ReadNotices() ([]Notice, uint64) {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return client.feed.notices, client.feed.revision
}

// Unread counts unread durable notices targeting page. When page is empty, it
// counts all unread durable notices.
func (client *Client) Unread(page string) int {
	client.mu.RLock()
	defer client.mu.RUnlock()
	return countUnreadDurable(client.feed.notices, page)
}

func countUnreadDurable(notices []Notice, page string) int {
	count := 0
	for i := range notices {
		notice := &notices[i]
		if notice.Read || notice.ID.Target.Kind != "notification" {
			continue
		}
		if page != "" && (notice.ActionTarget == nil || notice.ActionTarget.Page != page) {
			continue
		}
		count++
	}
	return count
}

// MarkAttentionRead changes only controller-local attention. Durable notices use
// the ordinary Node notification commands and await their committed events.
func (client *Client) MarkAttentionRead(id NoticeID) {
	client.mu.Lock()
	var updated []Notice
	for index := range client.feed.notices {
		notice := client.feed.notices[index]
		if notice.ID == id && notice.ID.Target.Kind != "notification" && !notice.Read {
			if updated == nil {
				updated = slices.Clone(client.feed.notices)
			}
			updated[index].Read = true
		}
	}
	changed := updated != nil
	if changed {
		client.feed.notices = updated
		client.feed.revision++
	}
	client.mu.Unlock()
	if changed {
		client.changed()
	}
}

func (client *Client) DismissAttention(ids []NoticeID) {
	client.mu.Lock()
	before := len(client.feed.notices)
	next := cowDeleteFunc(client.feed.notices, func(notice Notice) bool {
		return notice.ID.Target.Kind != "notification" && slices.Contains(ids, notice.ID)
	})
	changed := len(next) != before
	if changed {
		client.feed.notices = next
		client.feed.revision++
	}
	client.mu.Unlock()
	if changed {
		client.changed()
	}
}

type observedSession struct {
	activity protocol.ActivitySummary
	epoch    uint64
}

type activityFeed struct {
	primed   bool
	epoch    uint64
	revision uint64
	sessions map[protocol.SessionID]observedSession
	notices  []Notice
}

func sameDurableNoticeID(a, b NoticeID) bool {
	return a.Node == b.Node && a.Target.Kind == "notification" && b.Target.Kind == "notification" && a.Target.Notification == b.Target.Notification
}

func samePtr[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func sameNotificationDetails(a, b *protocol.NotificationDetails) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Kind != b.Kind {
		return false
	}
	switch va := a.Data.(type) {
	case *protocol.NotificationDetailsTextPayload:
		vb, ok := b.Data.(*protocol.NotificationDetailsTextPayload)
		return ok && (va == vb || va != nil && vb != nil && *va == *vb)
	case *protocol.NotificationDetailsPowerPayload:
		vb, ok := b.Data.(*protocol.NotificationDetailsPowerPayload)
		return ok && (va == vb || va != nil && vb != nil && *va == *vb)
	case *protocol.PersonalKVConflict:
		vb, ok := b.Data.(*protocol.PersonalKVConflict)
		return ok && (va == vb || va != nil && vb != nil && *va == *vb)
	case *protocol.NotificationDetailsTask:
		vb, ok := b.Data.(*protocol.NotificationDetailsTask)
		return ok && (va == vb || va != nil && vb != nil &&
			va.Turn == vb.Turn && va.Status == vb.Status &&
			samePtr(va.StartedMs, vb.StartedMs) && samePtr(va.FinishedMs, vb.FinishedMs) && samePtr(va.Error, vb.Error))
	case *protocol.NotificationDetailsTerminal:
		vb, ok := b.Data.(*protocol.NotificationDetailsTerminal)
		return ok && (va == vb || va != nil && vb != nil &&
			va.ID == vb.ID && va.Failed == vb.Failed && samePtr(va.Code, vb.Code))
	case *protocol.NotificationDetailsDiagnostic:
		vb, ok := b.Data.(*protocol.NotificationDetailsDiagnostic)
		return ok && sameDiagnosticDetails(va, vb)
	case *protocol.NotificationSystemSystemDiagnostic:
		vb, ok := b.Data.(*protocol.NotificationSystemSystemDiagnostic)
		return ok && sameSystemDiagnosticDetails(va, vb)
	case json.RawMessage:
		vb, ok := b.Data.(json.RawMessage)
		return ok && bytes.Equal(va, vb)
	case nil:
		return b.Data == nil
	default:
		return false
	}
}

func sameDiagnosticDetails(a, b *protocol.NotificationDetailsDiagnostic) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Event != b.Event || a.Sequence != b.Sequence || a.Turn != b.Turn || a.Version != b.Version || a.Platform != b.Platform || a.Cause.Kind != b.Cause.Kind {
		return false
	}
	switch ca := a.Cause.Data.(type) {
	case *protocol.ConversationCompactionFailure:
		cb, ok := b.Cause.Data.(*protocol.ConversationCompactionFailure)
		return ok && (ca == cb || ca != nil && cb != nil &&
			ca.Source == cb.Source && ca.Stage == cb.Stage && ca.Reason == cb.Reason &&
			ca.Continued == cb.Continued && ca.Paused == cb.Paused &&
			samePtr(ca.Status, cb.Status) && samePtr(ca.Cause, cb.Cause))
	case *protocol.NotificationDetailsCauseExecutionPayload:
		cb, ok := b.Cause.Data.(*protocol.NotificationDetailsCauseExecutionPayload)
		return ok && (ca == cb || ca != nil && cb != nil && *ca == *cb)
	case json.RawMessage:
		cb, ok := b.Cause.Data.(json.RawMessage)
		return ok && bytes.Equal(ca, cb)
	case nil:
		return b.Cause.Data == nil
	default:
		return false
	}
}

func sameSystemDiagnosticDetails(a, b *protocol.NotificationSystemSystemDiagnostic) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Incident == b.Incident && a.Source == b.Source && a.Phase == b.Phase &&
		a.Reason == b.Reason && a.Code == b.Code &&
		samePtr(a.Cause, b.Cause) && samePtr(a.Exception, b.Exception) && samePtr(a.Plugin, b.Plugin) &&
		samePtr(a.Request, b.Request) && samePtr(a.Worktree, b.Worktree) &&
		samePtr(a.Session, b.Session) && samePtr(a.Turn, b.Turn) &&
		samePtr(a.Operation, b.Operation) && samePtr(a.BudgetMs, b.BudgetMs) && samePtr(a.ElapsedMs, b.ElapsedMs) &&
		a.Version == b.Version && a.Platform == b.Platform
}

func sameNotificationTarget(a, b *protocol.NotificationTarget) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Page == b.Page && bytes.Equal(a.Payload, b.Payload)
}

func sameNotificationPresentation(a, b *protocol.NotificationPresentation) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Heading == b.Heading && a.Persistent == b.Persistent && maps.Equal(a.Locales, b.Locales)
}

func sameOptionalSessionID(a, b *protocol.SessionID) bool {
	return samePtr(a, b)
}

// sameNoticeEntry checks whether an existing durable Notice still matches the
// snapshot's NotificationNotice without allocating on unchanged frames.
func sameNoticeEntry(existing *Notice, entry *protocol.NotificationNotice) bool {
	return existing.ID.Cursor == entry.Sequence &&
		existing.Title == entry.Content.Title &&
		existing.Message == entry.Content.Message &&
		existing.NotificationKind == entry.Content.Kind &&
		existing.Read == entry.Read &&
		existing.Package == entry.Package &&
		existing.Key == entry.Content.Key &&
		sameOptionalSessionID(existing.Session, entry.Content.Session) &&
		existing.TimestampMs != nil && *existing.TimestampMs == entry.TimestampMs &&
		sameNotificationPresentation(existing.Presentation, entry.Content.Presentation) &&
		sameNotificationDetails(existing.Details, entry.Content.Details) &&
		sameNotificationTarget(existing.ActionTarget, entry.Content.Target)
}

func buildDurableNotice(snapshot protocol.Snapshot, entry protocol.NotificationNotice) Notice {
	ts := entry.TimestampMs
	notice := Notice{
		ID:               NoticeID{Node: snapshot.Node, Cursor: entry.Sequence, Target: NoticeTarget{Kind: "notification", Notification: entry.ID}},
		Title:            entry.Content.Title,
		Message:          entry.Content.Message,
		Presentation:     entry.Content.Presentation,
		Kind:             "notification",
		NotificationKind: entry.Content.Kind,
		Read:             entry.Read,
		Package:          entry.Package,
		Session:          entry.Content.Session,
		TimestampMs:      &ts,
		Details:          entry.Content.Details,
		ActionTarget:     entry.Content.Target,
		Key:              entry.Content.Key,
	}
	if entry.Content.Session != nil {
		for i := range snapshot.Sessions {
			session := &snapshot.Sessions[i]
			if session.ID == *entry.Content.Session {
				wt := session.Worktree
				notice.Project, notice.Worktree = session.Project, &wt
				break
			}
		}
	}
	applyNotificationDetails(&notice, entry)
	if notice.Project == nil && notice.Worktree != nil {
		for i := range snapshot.Worktrees {
			if snapshot.Worktrees[i].ID == *notice.Worktree {
				notice.Project = snapshot.Worktrees[i].Project
				break
			}
		}
	}
	return notice
}

func (feed *activityFeed) observe(snapshot protocol.Snapshot) {
	notices := feed.notices
	detached := false
	// Drop durable notices no longer present in the Node snapshot without
	// allocating closures or slices when nothing was removed.
	removeFirst := -1
	for i := range notices {
		if notices[i].ID.Target.Kind != "notification" {
			continue
		}
		target := notices[i].ID.Target.Notification
		present := false
		for j := range snapshot.Notifications {
			if snapshot.Notifications[j].ID == target {
				present = true
				break
			}
		}
		if !present {
			removeFirst = i
			break
		}
	}
	if removeFirst >= 0 {
		filtered := make([]Notice, removeFirst, len(notices)-1)
		copy(filtered, notices[:removeFirst])
		for i := removeFirst + 1; i < len(notices); i++ {
			if notices[i].ID.Target.Kind == "notification" {
				target := notices[i].ID.Target.Notification
				present := false
				for j := range snapshot.Notifications {
					if snapshot.Notifications[j].ID == target {
						present = true
						break
					}
				}
				if !present {
					continue
				}
			}
			filtered = append(filtered, notices[i])
		}
		notices, detached = filtered, true
	}
	var addedDurable []Notice
	for index := range snapshot.Notifications {
		entry := &snapshot.Notifications[index]
		id := NoticeID{Node: snapshot.Node, Cursor: entry.Sequence, Target: NoticeTarget{Kind: "notification", Notification: entry.ID}}
		existing := -1
		for i := range notices {
			if sameDurableNoticeID(notices[i].ID, id) {
				existing = i
				break
			}
		}
		if existing >= 0 {
			if sameNoticeEntry(&notices[existing], entry) {
				continue
			}
			built := buildDurableNotice(snapshot, *entry)
			cursorChanged := notices[existing].ID.Cursor != built.ID.Cursor
			if !detached {
				notices = slices.Clone(notices)
				detached = true
			}
			if cursorChanged && existing > 0 {
				copy(notices[1:existing+1], notices[:existing])
				notices[0] = built
			} else {
				notices[existing] = built
			}
			continue
		}
		addedDurable = append(addedDurable, buildDurableNotice(snapshot, *entry))
	}
	if len(addedDurable) > 0 {
		next := make([]Notice, len(addedDurable)+len(notices))
		copy(next, addedDurable)
		copy(next[len(addedDurable):], notices)
		notices, detached = next, true
	}
	if feed.sessions == nil {
		feed.sessions = make(map[protocol.SessionID]observedSession, len(snapshot.Sessions))
	}
	feed.epoch++
	epoch := feed.epoch
	tracked := 0
	var addedAttention []Notice
	for i := range snapshot.Sessions {
		session := &snapshot.Sessions[i]
		if session.Delegation != nil {
			continue
		}
		activity := session.Activity
		previous, exists := feed.sessions[session.ID]
		if !exists || previous.epoch != epoch {
			tracked++
		}
		feed.sessions[session.ID] = observedSession{activity: activity, epoch: epoch}
		if !feed.primed || !exists || activity.Run == nil {
			continue
		}
		if sameAttention(previous.activity, activity) || previous.activity.Run != nil && previous.activity.Run.Sequence > activity.Run.Sequence {
			continue
		}
		if activity.Run.Status != protocol.ConversationStatusRunning || activity.Waiting == nil || session.Config.Silent {
			continue
		}
		kind := "input"
		if *activity.Waiting == protocol.ActivityWaitingApproval {
			if session.Config.Permission == protocol.PermissionSmart {
				continue
			}
			kind = "approval"
		}
		// The Node already told this wait durably; one notice per wait.
		alreadyDurable := false
		for j := range notices {
			n := &notices[j]
			if n.ID.Target.Kind != "notification" || n.Kind != kind || n.Session == nil || *n.Session != session.ID || n.Details == nil {
				continue
			}
			task, err := payload[protocol.NotificationDetailsTask](n.Details.Data)
			if err == nil && task.FinishedMs == nil {
				alreadyDurable = true
				break
			}
		}
		if alreadyDurable {
			continue
		}
		wt, sid := session.Worktree, session.ID
		addedAttention = append(addedAttention, Notice{ID: NoticeID{Node: snapshot.Node, Cursor: snapshot.Cursor, Target: NoticeTarget{Kind: "session", Session: sid}},
			Project: session.Project, Worktree: &wt, Title: activity.Title, Kind: kind, Session: &sid})
	}
	if len(addedAttention) > 0 {
		// Preserve reverse-session iteration prepend semantics (last appended ends up first).
		next := make([]Notice, len(addedAttention)+len(notices))
		for i := range addedAttention {
			next[i] = addedAttention[len(addedAttention)-1-i]
		}
		copy(next[len(addedAttention):], notices)
		notices, detached = next, true
	}
	if len(feed.sessions) > tracked {
		for id, entry := range feed.sessions {
			if entry.epoch != epoch {
				delete(feed.sessions, id)
			}
		}
	}
	attention := 0
	trimFirst := -1
	for i := range notices {
		if notices[i].ID.Target.Kind == "notification" {
			continue
		}
		attention++
		if attention > protocol.NotificationLimit {
			trimFirst = i
			break
		}
	}
	if trimFirst >= 0 {
		trimmed := make([]Notice, trimFirst, len(notices)-1)
		copy(trimmed, notices[:trimFirst])
		for i := trimFirst + 1; i < len(notices); i++ {
			if notices[i].ID.Target.Kind == "notification" {
				trimmed = append(trimmed, notices[i])
			}
		}
		notices, detached = trimmed, true
	}
	if detached {
		feed.notices = notices
		feed.revision++
	}
	feed.primed = true
}

func applyNotificationDetails(notice *Notice, entry protocol.NotificationNotice) {
	notice.Kind = "notification"
	notice.Error = nil
	if entry.Content.Details == nil || entry.Content.Details.Kind != "task" {
		return
	}
	if task, err := payload[protocol.NotificationDetailsTask](entry.Content.Details.Data); err == nil {
		notice.Kind = "failed"
		switch task.Status {
		case protocol.ConversationStatusCompleted:
			notice.Kind = "completed"
		case protocol.ConversationStatusRunning:
			// The Node's durable notice of a scheduled run that waits.
			notice.Kind = "input"
			if entry.Content.Kind == protocol.NotificationKindWarning {
				notice.Kind = "approval"
			}
		}
		if task.Error != nil {
			notice.Error = &protocol.Fault{Code: *task.Error}
		}
	}
}

func sameAttention(a, b protocol.ActivitySummary) bool {
	if a.Run == nil || b.Run == nil {
		return a.Run == nil && b.Run == nil
	}
	if a.Run.Turn != b.Run.Turn || a.Run.Status != b.Run.Status {
		return false
	}
	if a.Waiting == nil || b.Waiting == nil {
		return a.Waiting == nil && b.Waiting == nil
	}
	return *a.Waiting == *b.Waiting
}
