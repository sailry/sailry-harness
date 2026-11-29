package client

import (
	"context"
	"slices"
	"sync"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type inboxCursor struct {
	node    protocol.NodeID
	durable bool
}

type Inbox struct {
	mu      sync.Mutex
	actions sync.Mutex
	notices []Notice
	cursors map[inboxCursor]uint64
}

func (inbox *Inbox) Merge(node protocol.NodeID, notices []Notice) []Notice {
	inbox.mu.Lock()
	defer inbox.mu.Unlock()
	if inbox.cursors == nil {
		inbox.cursors = map[inboxCursor]uint64{}
	}
	inbox.notices = slices.DeleteFunc(inbox.notices, func(current Notice) bool {
		return current.ID.Node == node && current.ID.Target.Kind == "notification" && !slices.ContainsFunc(notices, func(notice Notice) bool { return sameDurableNoticeID(notice.ID, current.ID) })
	})
	cursors := make(map[inboxCursor]uint64, len(inbox.cursors))
	for key, cursor := range inbox.cursors {
		cursors[key] = cursor
	}
	added := []Notice{}
	for index := len(notices) - 1; index >= 0; index-- {
		notice := copyValue(notices[index])
		if notice.ID.Node != node {
			continue
		}
		durable := notice.ID.Target.Kind == "notification"
		key := inboxCursor{node: node, durable: durable}
		cursor, exists := cursors[key]
		newer := !exists || notice.ID.Cursor > cursor
		current := slices.IndexFunc(inbox.notices, func(current Notice) bool {
			if durable {
				return sameDurableNoticeID(current.ID, notice.ID)
			}
			return current.ID == notice.ID
		})
		if current >= 0 {
			if durable {
				cursorChanged := inbox.notices[current].ID.Cursor != notice.ID.Cursor
				if cursorChanged && current > 0 {
					copy(inbox.notices[1:current+1], inbox.notices[:current])
					inbox.notices[0] = notice
				} else {
					inbox.notices[current] = notice
				}
			}
		} else if durable || newer {
			inbox.notices = append([]Notice{notice}, inbox.notices...)
		}
		if newer && !notice.Read && (!durable || exists) {
			added = append(added, notice)
		}
		inbox.cursors[key] = max(inbox.cursors[key], notice.ID.Cursor)
	}
	durable := inboxCursor{node: node, durable: true}
	if _, exists := inbox.cursors[durable]; !exists {
		inbox.cursors[durable] = 0
	}
	attention := 0
	inbox.notices = slices.DeleteFunc(inbox.notices, func(notice Notice) bool {
		if notice.ID.Target.Kind == "notification" {
			return false
		}
		attention++
		return attention > protocol.NotificationLimit
	})
	return added
}

// Forget drops retained notices and cursor state for a removed Node.
func (inbox *Inbox) Forget(node protocol.NodeID) {
	inbox.mu.Lock()
	defer inbox.mu.Unlock()
	delete(inbox.cursors, inboxCursor{node: node, durable: false})
	delete(inbox.cursors, inboxCursor{node: node, durable: true})
	inbox.notices = slices.DeleteFunc(inbox.notices, func(notice Notice) bool {
		return notice.ID.Node == node
	})
}

func (inbox *Inbox) Notices() []Notice {
	inbox.mu.Lock()
	defer inbox.mu.Unlock()
	return copyValue(inbox.notices)
}

// Unread counts unread notices in the inbox. With no page argument it counts
// all unread notices (durable and transient attention). With a page argument it
// counts unread durable notices targeting that page, or all unread durable
// notices when page is empty.
func (inbox *Inbox) Unread(page ...string) int {
	inbox.mu.Lock()
	defer inbox.mu.Unlock()
	if len(page) > 0 {
		return countUnreadDurable(inbox.notices, page[0])
	}
	count := 0
	for _, notice := range inbox.notices {
		if !notice.Read {
			count++
		}
	}
	return count
}

func (inbox *Inbox) MarkRead(ctx context.Context, id NoticeID, clients map[protocol.NodeID]*Client) error {
	inbox.actions.Lock()
	defer inbox.actions.Unlock()
	if id.Target.Kind == "notification" {
		controller := clients[id.Node]
		if controller == nil {
			return fault(protocol.ErrorCodeUnavailable, "notification Node is unavailable")
		}
		output, err := controller.Do(ctx, protocol.Command{Kind: "mark_notification_read", Data: protocol.CommandMarkNotificationReadPayload{ID: id.Target.Notification}})
		if err != nil {
			return err
		}
		// The Node answers a single read with the notice itself.
		if output.Kind != "notification" {
			return fault(protocol.ErrorCodeInternal, "notification update response expected")
		}
	} else if controller := clients[id.Node]; controller != nil {
		controller.MarkAttentionRead(id)
	}
	inbox.mu.Lock()
	for index := range inbox.notices {
		if inbox.notices[index].ID == id || sameDurableNoticeID(inbox.notices[index].ID, id) {
			inbox.notices[index].Read = true
		}
	}
	inbox.mu.Unlock()
	return nil
}
