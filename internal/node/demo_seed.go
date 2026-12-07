package node

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type (
	DemoToolCall = store.DemoToolCall
	DemoTurn     = store.DemoTurn
	DemoSession  = store.DemoSession
	DemoTaskWork = store.DemoTaskWork
)

// SeedDemoSession persists a synthetic conversation and its completed turns in
// this Node's store. Exposed exclusively to isolated desktop DemoSeed callbacks.
func (n *Node) SeedDemoSession(ctx context.Context, spec DemoSession) (protocol.Session, protocol.TurnID, error) {
	var session protocol.Session
	var lastTurn protocol.TurnID
	err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		session, lastTurn, err = store.SeedDemoSession(ctx, db, n.ID(), n.profile.Ownership.Path, spec)
		return err
	})
	return session, lastTurn, err
}

// SeedDemoProjectTaskWork persists a synthetic ProjectTaskWork record in this
// Node's store. Exposed exclusively to isolated desktop DemoSeed callbacks.
func (n *Node) SeedDemoProjectTaskWork(ctx context.Context, spec DemoTaskWork) (protocol.ProjectTaskWork, error) {
	var work protocol.ProjectTaskWork
	err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		work, err = store.SeedDemoProjectTaskWork(ctx, db, spec)
		return err
	})
	return work, err
}

// PublishDemoNotification stores one durable notification in this isolated demo
// Node without requiring a real plugin package.
func (n *Node) PublishDemoNotification(ctx context.Context, draft protocol.NotificationDraft) (protocol.NotificationNotice, error) {
	return nodeModuleHost{node: n}.PublishNotification(ctx, draft)
}
