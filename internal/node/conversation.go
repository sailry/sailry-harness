package node

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) conversationEvents(changes []protocol.Event) {
	node.configurationSyncChanged(changes)
	node.externalBrowserEvents(changes)
	node.processSessionEvents(changes, node.removeSessionWorkspaces)
	node.removedSessionFiles(changes)
	sessions := map[protocol.SessionID]bool{}
	refreshStatistics := false
	for _, change := range changes {
		switch change.Kind {
		case "provider_changed", "provider_removed", "compaction_settings_changed", "model_catalog_changed":
			refreshStatistics = true
		}
		switch v := change.Data.(type) {
		case protocol.Session:
			sessions[v.ID] = true
		case *protocol.Session:
			sessions[v.ID] = true
			if v.Archived && v.Association.IsDirectoryDiscussion() && v.Activity.Run != nil {
				node.agent.StopCommitted(*v.Activity.Run)
			}
		case protocol.EventConversationChangedPayload:
			sessions[v.Session] = true
		case protocol.EventTurnQueuedPayload:
			sessions[v.Turn.Session] = true
		case protocol.EventTaskStartedPayload:
			sessions[v.Turn.Session] = true
		case protocol.EventSessionRewoundPayload:
			if v.Session != nil {
				node.feed.Reset(v.Session.ID)
				sessions[v.Session.ID] = true
			}
		}
	}
	for session := range sessions {
		node.agent.RefreshCommitted(session)
	}
	if refreshStatistics {
		for _, session := range node.feed.Sessions() {
			if !sessions[session] {
				node.agent.RefreshStatisticsCommitted(session)
			}
		}
	}
}
func (node *Node) subscribeConversation(ctx context.Context, session protocol.SessionID) (link.Subscription, error) {
	return node.openConversationStream(ctx, session, store.ReadOpeningConversationSnapshot)
}

type openingSnapshotReader func(context.Context, *sql.Conn, protocol.SessionID, []protocol.ConversationDraft) (protocol.ConversationSnapshot, error)

func (node *Node) openConversationStream(ctx context.Context, session protocol.SessionID, read openingSnapshotReader) (link.Subscription, error) {
	if err := node.begin(); err != nil {
		return nil, err
	}
	defer node.work.Done()
	started := time.Now()
	unlock := sync.OnceFunc(node.agent.LockPublication())
	locked := time.Now()
	var pinned time.Time
	defer unlock() // Read can fail before pinning a snapshot.
	reservation := node.feed.Reserve(session, node.closed)
	var snapshot protocol.ConversationSnapshot
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		// Read has pinned the database at the reserved sequence. Later
		// publications queue behind the snapshot in the reservation, so
		// history queries and page fitting need not serialize other opens.
		// Fence any earlier statistics read before it can publish stale totals
		// to this reservation. Its aggregation runs asynchronously.
		node.agent.RequestStatisticsCommitted(session)
		unlock()
		pinned = time.Now()
		var err error
		snapshot, err = read(ctx, db, session, reservation.Drafts)
		return err
	})
	if err != nil {
		_ = reservation.Close()
		return nil, nodeFault(err)
	}
	if elapsed := time.Since(started); elapsed >= time.Second {
		logging.Emit(slog.LevelInfo, slog.String("area", "node"), slog.String("operation", "conversation_open"),
			slog.Int64("duration_us", elapsed.Microseconds()), slog.String("detail", fmt.Sprintf("publication_ms=%d pin_ms=%d snapshot_ms=%d",
				locked.Sub(started).Milliseconds(), pinned.Sub(locked).Milliseconds(), time.Since(pinned).Milliseconds())))
	}
	return reservation.Subscribe(snapshot), nil
}
