package node

import (
	"context"
	"database/sql"
	"sync"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	maxNodeResumeGap = 256
	eventBatchLimit  = 64
)

type events struct {
	user        protocol.User
	node        *Node
	wake        chan struct{}
	closed      chan struct{}
	close       sync.Once
	next        sync.Mutex
	initial     *protocol.Snapshot
	batch       bool
	resumeReady bool
	resumeBatch []protocol.EventEnvelope
	cursor      uint64
	through     uint64
}

func (node *Node) subscribe(ctx context.Context, caller protocol.NodeID, topic protocol.Topic) (link.Subscription, error) {
	if topic.Kind == "status" {
		return node.subscribePluginStatus(ctx, caller, topic)
	}
	if sub, handled, err := node.subscribeModuleTopic(ctx, caller, topic); handled {
		return sub, err
	}
	if topic.Kind == "terminal" {
		return nil, moduleUnavailable("terminal")
	}
	if topic.Kind == "provider_login" || topic.Kind == "connector_login" || topic.Kind == "connections" {
		return node.subscribeAuth(ctx, caller, topic)
	}
	if topic.Kind == "installations" {
		return node.plugins.installations.Subscribe(caller), nil
	}
	if topic.Kind == "scoped_installations" {
		return node.subscribeScopedInstallations(ctx, caller, topic)
	}
	if topic.Kind == "browser" {
		return node.browsers.subscribe(caller)
	}
	if topic.Kind == "python" {
		return &pythonEvents{node: node, initial: true, closed: make(chan struct{})}, nil
	}
	if topic.Kind == "files" || topic.Kind == "repository" || topic.Kind == "commands" {
		return node.subscribeWorkspace(ctx, topic)
	}
	if topic.Kind == "conversation" {
		switch session := topic.Data.(type) {
		case protocol.SessionID:
			return node.subscribeConversation(ctx, session)
		case *protocol.SessionID:
			return node.subscribeConversation(ctx, *session)
		}
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "conversation session is required"}
	}

	if topic.Kind == "node_resume" {
		var resume protocol.NodeResumeTopic
		switch data := topic.Data.(type) {
		case protocol.NodeResumeTopic:
			resume = data
		case *protocol.NodeResumeTopic:
			if data != nil {
				resume = *data
			}
		default:
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "node resume cursor is required"}
		}
		return node.subscribeNodeResume(ctx, resume)
	}

	if topic.Kind != "node" {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "subscription is unavailable"}
	}
	return node.subscribeNodeEvents(ctx, true)
}

func (node *Node) subscribeModuleTopic(ctx context.Context, caller protocol.NodeID, topic protocol.Topic) (link.Subscription, bool, error) {
	node.profileServices.mu.RLock()
	entries := append([]profileModuleServiceEntry(nil), node.profileServices.order...)
	node.profileServices.mu.RUnlock()
	for _, entry := range entries {
		handler, ok := entry.service.(moduleapi.TopicHandler)
		if !ok {
			continue
		}
		for _, kind := range handler.RegisteredTopics() {
			if kind == topic.Kind {
				sub, err := handler.SubscribeTopic(ctx, caller, topic)
				return sub, true, err
			}
		}
	}
	return nil, false, nil
}

func (node *Node) subscribeNodeResume(ctx context.Context, resume protocol.NodeResumeTopic) (link.Subscription, error) {
	value := &events{user: userFromContext(ctx), node: node, wake: make(chan struct{}, 1), closed: make(chan struct{}), batch: true}
	node.mu.Lock()
	if node.stopped {
		node.mu.Unlock()
		return nil, unavailable()
	}
	node.subscribersMu.Lock()
	node.subscribers[value] = struct{}{}
	node.subscribersMu.Unlock()
	node.mu.Unlock()
	if err := value.pinResume(ctx, resume); err != nil {
		_ = value.Close()
		return nil, err
	}
	return value, nil
}

func (stream *events) pinResume(ctx context.Context, resume protocol.NodeResumeTopic) error {
	if resume.Cursor == 0 || (resume.User != nil && *resume.User != stream.user.ID) {
		return stream.pinStart(ctx, true)
	}
	if err := stream.node.begin(); err != nil {
		return err
	}
	var canResume bool
	var head uint64
	var initialBatch []protocol.EventEnvelope
	err := stream.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		head, canResume, err = store.CheckResumeCursor(ctx, db, resume.Cursor, maxNodeResumeGap)
		if err != nil || !canResume || resume.Cursor == head {
			return err
		}
		cursor := resume.Cursor
		for cursor < head {
			nextHead, batch, err := store.NextEvents(ctx, db, stream.node.ID(), cursor, head, eventBatchLimit)
			if err != nil || len(batch) == 0 {
				canResume = false
				return nil
			}
			head = nextHead
			for _, ev := range batch {
				if ev.Event.Kind == "projection_invalidated" {
					canResume = false
					return nil
				}
			}
			initialBatch = append(initialBatch, batch...)
			cursor = batch[len(batch)-1].Cursor
		}
		return nil
	})
	stream.node.work.Done()
	if err != nil {
		return nodeFault(err)
	}
	if !canResume {
		return stream.pinStart(ctx, true)
	}
	stream.cursor = resume.Cursor
	if len(initialBatch) > 0 {
		stream.cursor = initialBatch[len(initialBatch)-1].Cursor
	}
	stream.through = head
	stream.resumeReady = true
	stream.resumeBatch = initialBatch
	return nil
}

func (node *Node) subscribeNodeEvents(ctx context.Context, withSnapshot bool) (link.Subscription, error) {
	value := &events{user: userFromContext(ctx), node: node, wake: make(chan struct{}, 1), closed: make(chan struct{})}
	node.mu.Lock()
	if node.stopped {
		node.mu.Unlock()
		return nil, unavailable()
	}
	// Register before pinning the starting read so every concurrent commit is observed.
	node.subscribersMu.Lock()
	node.subscribers[value] = struct{}{}
	node.subscribersMu.Unlock()
	node.mu.Unlock()
	if err := value.pinStart(ctx, withSnapshot); err != nil {
		_ = value.Close()
		return nil, err
	}
	return value, nil
}

func (stream *events) pinStart(ctx context.Context, withSnapshot bool) error {
	if withSnapshot {
		snapshot, err := stream.node.Snapshot(ctx)
		if err != nil {
			return err
		}
		stream.initial = &snapshot
		stream.cursor = snapshot.Cursor
		return nil
	}
	if err := stream.node.begin(); err != nil {
		return err
	}
	defer stream.node.work.Done()
	return nodeFault(stream.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		stream.cursor, err = store.EventCursor(ctx, db)
		return err
	}))
}

// refreshInitial checks the pinned scope at delivery. A normal write leaves
// the original snapshot and its first unread delta alone. A lost project
// requires reprojection, including its descendants, at a new cursor.
func (stream *events) refreshInitial(ctx context.Context, caller protocol.NodeID, snapshot protocol.Snapshot) (protocol.Snapshot, error) {
	stream.next.Lock()
	defer stream.next.Unlock()
	node := stream.node
	if err := node.begin(); err != nil {
		return protocol.Snapshot{}, err
	}
	defer node.work.Done()
	ctx = store.WithUser(ctx, stream.user)
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		verified, err := node.authorizeTopicDB(ctx, db, caller, protocol.Topic{Kind: "node"}, true)
		if err != nil {
			return err
		}
		if snapshot.User != nil && snapshot.User.ID == userFromContext(verified).ID {
			visible, err := snapshotProjectsVisible(verified, db, snapshot.Projects)
			if err != nil || visible {
				return err
			}
		}
		verified = store.WithNativeSkills(node.pluginContext(verified), node.modules.NativeSkills)
		current, err := store.Snapshot(verified, db, node.ID())
		if err != nil {
			return err
		}
		current.ProjectSources, current.HostTools = snapshot.ProjectSources, snapshot.HostTools
		snapshot = current
		return nil
	})
	if err != nil {
		return protocol.Snapshot{}, nodeFault(err)
	}
	stream.user, stream.cursor = *snapshot.User, snapshot.Cursor
	return snapshot, nil
}

func snapshotProjectsVisible(ctx context.Context, db *sql.Conn, cached []protocol.Project) (bool, error) {
	if len(cached) == 0 {
		return true, nil
	}
	current, err := store.ReadProjects(ctx, db)
	if err != nil {
		return false, err
	}
	visible := make(map[protocol.ProjectID]struct{}, len(current))
	for _, project := range current {
		visible[project.ID] = struct{}{}
	}
	for _, project := range cached {
		if _, ok := visible[project.ID]; !ok {
			return false, nil
		}
	}
	return true, nil
}

func (stream *events) Close() error {
	stream.close.Do(func() {
		close(stream.closed)
		stream.node.subscribersMu.Lock()
		delete(stream.node.subscribers, stream)
		stream.node.subscribersMu.Unlock()
	})
	return nil
}

func (stream *events) Next(ctx context.Context) (protocol.Update, error) {
	stream.next.Lock()
	defer stream.next.Unlock()
	ctx = store.WithUser(ctx, stream.user)
	select {
	case <-stream.closed:
		return protocol.Update{}, unavailable()
	case <-stream.node.closed:
		return protocol.Update{}, unavailable()
	default:
	}
	if stream.initial != nil {
		value := *stream.initial
		stream.initial = nil
		return protocol.Update{Kind: "snapshot", Data: value}, nil
	}
	if stream.resumeReady {
		batch := stream.resumeBatch
		stream.resumeReady = false
		stream.resumeBatch = nil
		return protocol.Update{Kind: "events", Data: protocol.UpdateEventsPayload{Events: batch}}, nil
	}
	for {
		if err := stream.node.begin(); err != nil {
			return protocol.Update{}, err
		}
		through := stream.through
		limit := 1
		if stream.batch {
			limit = eventBatchLimit
		}
		var batch []protocol.EventEnvelope
		err := stream.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			through, batch, err = store.NextEvents(ctx, db, stream.node.ID(), stream.cursor, through, limit)
			return err
		})
		stream.node.work.Done()
		if err != nil {
			if ctx.Err() != nil {
				return protocol.Update{}, ctx.Err()
			}
			stream.cursor = max(stream.cursor, through)
			stream.through = 0
			return protocol.Update{Kind: "reset_required"}, nil
		}
		stream.through = through
		if len(batch) > 0 {
			if stream.batch {
				if len(batch) == 1 && batch[0].Event.Kind == "projection_invalidated" {
					stream.cursor = batch[0].Cursor
					stream.through = 0
					return protocol.Update{Kind: "reset_required"}, nil
				}
				stream.cursor = batch[len(batch)-1].Cursor
				return protocol.Update{Kind: "events", Data: protocol.UpdateEventsPayload{Events: batch}}, nil
			}
			first := batch[0]
			stream.cursor = first.Cursor
			if first.Event.Kind == "projection_invalidated" {
				stream.through = 0
				return protocol.Update{Kind: "reset_required"}, nil
			}
			return protocol.Update{Kind: "event", Data: first}, nil
		}
		select {
		case <-ctx.Done():
			return protocol.Update{}, ctx.Err()
		case <-stream.closed:
			return protocol.Update{}, unavailable()
		case <-stream.node.closed:
			return protocol.Update{}, unavailable()
		case <-stream.wake:
		}
	}
}
