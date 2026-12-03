package node

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (h nodeModuleHost) SubmitProjectTaskFollowUp(ctx context.Context, task protocol.RequestID, revision uint64, text string) (protocol.TurnID, error) {
	if h.node == nil || h.moduleID == "" {
		return protocol.TurnID{}, permissionDenied()
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return protocol.TurnID{}, err
	}
	if task == (protocol.RequestID{}) || revision == 0 || strings.TrimSpace(text) == "" {
		return protocol.TurnID{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "task, delivery revision and follow-up text are required"}
	}
	var work protocol.ProjectTaskWork
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		work, err = store.RoutedTaskDelivery(ctx, db, h.node.ID(), task, revision)
		return err
	})
	if err != nil {
		return protocol.TurnID{}, err
	}
	if h.node.network == nil {
		return protocol.TurnID{}, resourceUnavailable()
	}
	remote := h.node.network.Remote(link.EndpointAddress{ID: *work.ExecutionNode})
	input := protocol.DefaultConversationInput()
	input.Text = text
	req := protocol.NewRequest(remote.Target(), protocol.Command{Kind: "submit_task", Data: &protocol.CommandSubmitTaskPayload{
		Session: *work.Session, ExpectedDeliveryRevision: &revision, Message: input,
	}})
	queued, err := remoteTaskRequest[protocol.QueuedTurn](ctx, remote, req, "queued_turn")
	if err != nil {
		return protocol.TurnID{}, err
	}
	if queued.Session != *work.Session || queued.ID == (protocol.TurnID{}) {
		return protocol.TurnID{}, errors.New("invalid executor follow-up receipt")
	}
	return queued.ID, nil
}

func (h nodeModuleHost) QueueProjectTaskStop(ctx context.Context, task protocol.RequestID, session protocol.SessionID) error {
	if h.node == nil || h.moduleID == "" {
		return permissionDenied()
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return err
	}
	var peer protocol.NodeID
	err := h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		peer, err = store.QueueTaskRouteStop(ctx, db, task, session)
		return err
	})
	if w := h.node.syncRuntime; err == nil && w != nil {
		w.mu.Lock()
		if worker := w.workers[peer]; worker != nil {
			wakeSync(worker.work)
		}
		w.mu.Unlock()
	}
	return err
}

func (n *Node) admitRoutedProjectTask(ctx context.Context, caller protocol.NodeID, req protocol.Request, body []byte) (link.Admission, error) {
	if err := n.begin(); err != nil {
		return link.Admission{}, err
	}
	var previous *link.Response
	var rejected error
	reserved := false
	err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		previous, err = admission.Admit(ctx, db, caller, req, body)
		if err != nil {
			return err
		}
		unresolved := previous != nil && previous.Fault != nil && previous.Fault.Code == protocol.ErrorCodeOutcomeUnknown
		if previous != nil && !unresolved {
			return nil
		}
		if reserved = n.reserveForward(req.ID); reserved {
			return nil
		}
		if unresolved {
			return nil
		}
		rejected = &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "Node operation queue is unavailable"}
		return admission.Complete(ctx, db, caller, req.ID, response(protocol.Output{}, rejected))
	})
	if err != nil {
		if reserved {
			n.releaseForward(req.ID)
		}
		n.work.Done()
		return link.Admission{}, nodeFault(err)
	}
	done := make(chan link.Response, 1)
	result := link.Admission{Receipt: protocol.Receipt{ID: req.ID, Durable: true}, Completion: done}
	if !reserved {
		if previous == nil {
			res := response(protocol.Output{}, rejected)
			previous = &res
		}
		done <- *previous
		close(done)
		n.work.Done()
		return result, nil
	}
	go func() {
		defer n.work.Done()
		defer close(done)
		defer n.releaseForward(req.ID)
		owner := n.commandContext(commandJob{user: userFromContext(ctx), scope: ctx})
		input := *req.Command.Data.(*protocol.StartProjectTaskInput)
		if input.Task == nil {
			id := req.ID
			input.Task = &id
		}
		task, err := n.routeProjectTask(owner, input, nil)
		res := response(protocol.Output{Kind: "project_task_work", Data: task}, err)
		if previous == nil {
			if res.Fault != nil && res.Fault.Code == protocol.ErrorCodeOutcomeUnknown {
				done <- res
				return
			}
			done <- n.settle(caller, req.ID, res)
			return
		}
		if res.Fault != nil && res.Fault.Code == protocol.ErrorCodeOutcomeUnknown {
			done <- res
			return
		}
		if err := admission.Settle(n.ctx, n.profile.Store.Node.Write, caller, req.ID, res); errors.Is(err, admission.ErrNotAdmitted) {
			_ = admission.Resolve(n.ctx, n.profile.Store.Node.Write, caller, req.ID, res)
		}
		done <- res
	}()
	return result, nil
}

func (n *Node) routeProjectTask(ctx context.Context, input protocol.StartProjectTaskInput, origin *protocol.QueuedTurn) (protocol.ProjectTaskWork, error) {
	var empty protocol.ProjectTaskWork
	op, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var route *store.ProjectTaskRoute
	var role, team, group, name string
	err := n.profile.Store.Node.Read(op, func(db *sql.Conn) error {
		if _, err := store.SyncPeer(op, db, n.ID(), *input.ExecutionNode, "executor"); err != nil {
			return err
		}
		var err error
		route, err = store.ReadTaskRoute(op, db, input)
		if err != nil || route != nil {
			return err
		}
		if input.Item != nil || input.Revision != nil || input.Project == (protocol.ProjectID{}) || input.Team != nil && input.Role != nil {
			return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "routed work requires a project and a stable task ID"}
		}
		role, team, group, err = store.TaskRouteOwnerKeys(op, db, input)
		if err != nil {
			return err
		}
		return db.QueryRowContext(op, "SELECT name FROM identity_peer_origins WHERE peer=?", input.ExecutionNode[:]).Scan(&name)
	})
	if err != nil {
		return empty, err
	}
	if route != nil && (origin == nil) != (route.Source == nil) {
		return empty, permissionDenied()
	}
	if route != nil && origin != nil && (origin.Session != *route.Source || route.SourceTurn == nil || origin.ID != *route.SourceTurn) {
		return empty, permissionDenied()
	}
	if n.network == nil {
		return empty, resourceUnavailable()
	}
	remote := n.network.Remote(link.EndpointAddress{ID: *input.ExecutionNode})
	if route == nil {
		// A fresh dispatch to an offline executor is refused. Once the route
		// exists its request ID must survive a lost acknowledgement.
		if _, err := n.network.Inspect(op, link.EndpointAddress{ID: *input.ExecutionNode}); err != nil {
			return empty, resourceUnavailable()
		}
		out, err := resolveTaskRecipient(op, remote, input, role, team, group)
		if err != nil {
			return empty, err
		}
		task := store.ProjectTaskRoute{Input: input, Name: name}
		out.SourcePermission = store.ProjectExecutorPermission(op)
		if out.SourcePermission == nil {
			_, out.SourcePermission = n.projectWorkDefaults(op, input)
		}
		if origin != nil {
			task.Source, task.SourceTurn = &origin.Session, &origin.ID
			config := origin.Config
			out.SourceModel = &protocol.RoleModel{Provider: config.Provider, Model: config.Model, Effort: &config.Effort, Features: &config.Features}
		}
		task.Outbound = protocol.NewRequest(*input.ExecutionNode, protocol.Command{Kind: "start_project_task", Data: &out})
		err = n.profile.Store.Node.Write(op, func(db *sql.Conn) error {
			if _, err := store.SyncPeer(op, db, n.ID(), *input.ExecutionNode, "executor"); err != nil {
				return err
			}
			var err error
			task, err = store.ReserveTaskRoute(op, db, task)
			return err
		})
		if err != nil {
			return empty, err
		}
		route = &task
	}
	work, err := n.refreshRoutedTask(op, remote, *route)
	if err != nil && isTransientRoutedTaskError(err, n.ctx) {
		return empty, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "routed project task could not be confirmed; retry or wait for executor reconciliation"}
	}
	return work, err
}

func isTransientRoutedTaskError(err error, nodeCtx context.Context) bool {
	if errors.Is(err, context.DeadlineExceeded) || (nodeCtx != nil && nodeCtx.Err() != nil && errors.Is(err, context.Canceled)) {
		return true
	}
	var fault *protocol.Fault
	if errors.As(err, &fault) {
		switch fault.Code {
		case protocol.ErrorCodeUnavailable, protocol.ErrorCodeOutcomeUnknown:
			return true
		}
	}
	return false
}

func remoteTaskRequest[T any](ctx context.Context, remote link.Transport, req protocol.Request, kind string) (T, error) {
	var zero T
	admit, err := remote.Dispatch(ctx, req)
	if err != nil {
		return zero, err
	}
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case res, ok := <-admit.Completion:
		if !ok {
			return zero, resourceUnavailable()
		}
		if res.Fault != nil {
			return zero, res.Fault
		}
		value, ok := dispatchPayload[T](res.Output.Data)
		if res.Output.Kind != kind || !ok {
			return zero, errors.New("invalid executor response")
		}
		return value, nil
	}
}

func resolveTaskRecipient(ctx context.Context, remote link.Transport, out protocol.StartProjectTaskInput, role, team, group string) (protocol.StartProjectTaskInput, error) {
	if role != "" {
		profiles, err := remoteTaskRequest[[]protocol.RoleProfile](ctx, remote, protocol.NewRequest(remote.Target(), protocol.Command{Kind: "list_roles"}), "roles")
		if err != nil {
			return out, err
		}
		out.Role = nil
		for _, p := range profiles {
			if p.Key == role {
				out.Role = &protocol.RoleReference{ID: p.ID, Revision: p.Revision}
				break
			}
		}
		if out.Role == nil {
			return out, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "executor has not synchronized the selected role"}
		}
	}
	if team != "" || group != "" {
		profiles, err := remoteTaskRequest[[]protocol.TeamProfile](ctx, remote, protocol.NewRequest(remote.Target(), protocol.Command{Kind: "list_teams"}), "teams")
		if err != nil {
			return out, err
		}
		out.Team = nil
		out.SourceGroup = nil
		for _, p := range profiles {
			if p.Key == team {
				out.Team = &protocol.TeamSelection{ID: p.ID, Revision: &p.Revision}
			}
			if p.Key == group {
				out.SourceGroup = &p.ID
			}
		}
		if team != "" && out.Team == nil || group != "" && out.SourceGroup == nil {
			return out, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "executor has not synchronized the selected team"}
		}
	}
	return out, nil
}

func (n *Node) refreshRoutedTask(ctx context.Context, remote link.Transport, r store.ProjectTaskRoute) (protocol.ProjectTaskWork, error) {
	var work protocol.ProjectTaskWork
	var err error
	if r.Revision == 0 {
		work, err = remoteTaskRequest[protocol.ProjectTaskWork](ctx, remote, r.Outbound, "project_task_work")
	} else {
		query := protocol.NewRequest(remote.Target(), protocol.Command{Kind: "list_project_task_work", Data: &protocol.ListProjectTaskWorkInput{Task: r.Input.Task}})
		var page protocol.ProjectTaskWorkPage
		page, err = remoteTaskRequest[protocol.ProjectTaskWorkPage](ctx, remote, query, "project_task_work_page")
		if err == nil {
			if len(page.Tasks) != 1 {
				return work, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "executor work is unavailable"}
			}
			work = page.Tasks[0]
		}
	}
	if err != nil {
		var f *protocol.Fault
		if errors.As(err, &f) && !isTransientRoutedTaskError(err, n.ctx) && r.Revision == 0 {
			if markErr := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
				_, e := db.ExecContext(ctx, `UPDATE project_task_routes SET tracking='rejected' WHERE id=? AND peer=? AND revision=? AND tracking='active'`,
					r.Input.Task.String(), r.Outbound.Target[:], r.Revision)
				return e
			}); markErr != nil {
				return work, markErr
			}
		}
		return work, err
	}
	changed, err := n.writeEvents(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		if _, err := store.SyncPeer(ctx, db, n.ID(), remote.Target(), "executor"); err != nil {
			return nil, err
		}
		var err error
		var changed bool
		work, changed, err = store.SaveRoutedWork(ctx, db, r, work)
		if err != nil || !changed {
			return nil, err
		}
		return []protocol.Event{{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{Task: work.ID}}}, nil
	})
	if err == nil && changed {
		n.notifyProjectTaskWorkReported(ctx, work)
		n.publish()
	}
	return work, err
}

// Reconcile only task IDs this desktop actually submitted to this peer.
// Replaying a pending outbound request uses the original ledger ID and body.
func (n *Node) reconcileRoutedTasks(ctx context.Context, address link.EndpointAddress) {
	var routes []store.ProjectTaskRoute
	var actor protocol.User
	var cursor uint64
	var reports bool
	err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		peer, err := store.SyncPeer(ctx, db, n.ID(), address.ID, "executor")
		if err != nil {
			return err
		}
		actor = peer.User
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_task_routes WHERE owner=?1 AND peer=?2 AND tracking IN ('idle','active')),
			coalesce((SELECT cursor FROM project_task_report_cursors WHERE owner=?1 AND peer=?2),0)`, actor.ID.String(), address.ID[:]).Scan(&reports, &cursor); err != nil {
			return err
		}
		routes, err = store.ListTaskRoutes(store.WithUser(ctx, actor), db, address.ID)
		return err
	})
	if err != nil || !reports && len(routes) == 0 {
		return
	}
	remote := n.network.Remote(address)
	var workers sync.WaitGroup
	if reports {
		if observer := n.controllerClients()[address.ID]; observer != nil && observer.Connected() {
			snapshot, _ := observer.ReadSnapshot()
			reports = snapshot.ProjectTaskWorkCursor > cursor || snapshot.Cursor < cursor
		}
	}
	if reports {
		workers.Go(func() {
			op, cancel := context.WithTimeout(store.WithUser(ctx, actor), 5*time.Second)
			defer cancel()
			_ = n.importRoutedReports(op, remote, actor.ID, cursor)
		})
	}
	jobs := make(chan store.ProjectTaskRoute)
	for range min(4, len(routes)) {
		workers.Go(func() {
			for r := range jobs {
				op, cancel := context.WithTimeout(store.WithUser(ctx, actor), 5*time.Second)
				if r.Stop != nil {
					n.sendRoutedTaskStop(op, remote, r)
				} else {
					_, _ = n.refreshRoutedTask(op, remote, r)
				}
				cancel()
			}
		})
	}
	for _, route := range routes {
		if ctx.Err() != nil {
			break
		}
		jobs <- route
	}
	close(jobs)
	workers.Wait()
}

func (n *Node) importRoutedReports(ctx context.Context, remote link.Transport, owner protocol.UserID, cursor uint64) error {
	peer := remote.Target()
	req := protocol.NewRequest(peer, protocol.Command{Kind: "list_project_task_work", Data: &protocol.ListProjectTaskWorkInput{AfterEvent: &cursor}})
	page, err := remoteTaskRequest[protocol.ProjectTaskWorkPage](ctx, remote, req, "project_task_work_page")
	if err != nil || page.ThroughEvent == nil || *page.ThroughEvent == cursor {
		return err
	}
	var reports []protocol.ProjectTaskWork
	changed, err := n.writeEvents(ctx, func(db *sql.Conn) ([]protocol.Event, error) {
		if _, err := store.SyncPeer(ctx, db, n.ID(), peer, "executor"); err != nil {
			return nil, err
		}
		var events []protocol.Event
		for _, report := range page.Tasks {
			route, err := store.ReportRoute(ctx, db, owner, peer, report.ID)
			if err != nil {
				return nil, err
			}
			if route == nil || report.Revision <= route.Revision {
				continue
			}
			work, changed, err := store.SaveRoutedWork(ctx, db, *route, report)
			if err != nil {
				return nil, err
			}
			if changed {
				reports = append(reports, work)
				events = append(events, protocol.Event{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{Task: work.ID}})
			}
		}
		_, err := db.ExecContext(ctx, `INSERT INTO project_task_report_cursors(owner,peer,cursor) VALUES(?,?,?)
			ON CONFLICT(owner,peer) DO UPDATE SET cursor=excluded.cursor WHERE cursor=?`, owner.String(), peer[:], *page.ThroughEvent, cursor)
		return events, err
	})
	if err == nil && changed {
		for _, work := range reports {
			n.notifyProjectTaskWorkReported(ctx, work)
		}
		n.publish()
	}
	return err
}

func (n *Node) sendRoutedTaskStop(ctx context.Context, remote link.Transport, r store.ProjectTaskRoute) {
	session := r.StopSession
	req := protocol.NewRequest(remote.Target(), protocol.Command{Kind: "stop_project_task", Data: &protocol.StopProjectTaskInput{Task: *r.Input.Task, Session: session}})
	req.ID = *r.Stop
	reply, err := remoteTaskRequest[protocol.ConversationQueueUpdate](ctx, remote, req, "queue")
	tracking := "stopped"
	var fault *protocol.Fault
	if errors.As(err, &fault) && (fault.Code == protocol.ErrorCodeNotFound || fault.Code == protocol.ErrorCodePermissionDenied) {
		if fault.Code == protocol.ErrorCodePermissionDenied {
			tracking = "stop_refused"
			slog.Warn("Executor refused a project task stop", "task", r.Input.Task, "code", fault.Code)
		}
	} else if err != nil || reply.Session != session {
		return
	}
	_ = n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(ctx, `UPDATE project_task_routes SET tracking=? WHERE id=? AND stop_id=? AND tracking='stopping'`, tracking, r.Input.Task.String(), r.Stop.String())
		return err
	})
}
