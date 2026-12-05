package node

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func followUpConflict() error {
	return &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "the project task delivery has changed"}
}
func followUpFingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (h nodeModuleHost) followUpAuthority(ctx context.Context, b protocol.ProjectTaskFollowUpBinding) (protocol.Permission, error) {
	running := h.node.runningModuleServices()
	for _, m := range h.node.registeredModules {
		if m.ID() != h.moduleID || !m.RuntimeAvailable(running) {
			continue
		}
		provider, ok := m.Module.(moduleapi.ProjectTaskFollowUpPermissionProvider)
		if !ok {
			break
		}
		return provider.ProjectTaskFollowUpPermission(ctx, h.node.moduleHostFor(m.Module), b.Task, b.Revision, b.Session)
	}
	return "", permissionDenied()
}

func (n *Node) followUpCall(ctx context.Context, peer protocol.NodeID, kind string, b protocol.ProjectTaskFollowUpBinding) (protocol.ProjectTaskFollowUpResponse, error) {
	var zero protocol.ProjectTaskFollowUpResponse
	if n.network == nil {
		return zero, resourceUnavailable()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req := protocol.NewRequest(peer, protocol.Command{Kind: kind, Data: &b})
	adm, err := n.network.Remote(link.EndpointAddress{ID: peer}).Resource(ctx, protocol.ResourceCall{Request: req})
	if err != nil {
		return zero, err
	}
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case result, ok := <-adm.Completion:
		if !ok {
			return zero, resourceUnavailable()
		}
		if result.Fault != nil {
			return zero, result.Fault
		}
		reply, ok := dispatchPayload[protocol.ProjectTaskFollowUpResponse](result.Output.Data)
		if !ok || result.Output.Kind != "project_task_follow_up" || reply.Binding != b {
			return zero, permissionDenied()
		}
		return reply, nil
	}
}

func (h nodeModuleHost) followUpDelivery(ctx context.Context, task protocol.RequestID, revision uint64) (protocol.ProjectTaskWork, error) {
	var work protocol.ProjectTaskWork
	if h.node == nil || h.moduleID == "" {
		return work, permissionDenied()
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return work, err
	}
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		local, err := store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		captured, err := store.CapturedUser(ctx, db)
		if err != nil || captured != local.ID {
			return permissionDenied()
		}
		work, err = store.RoutedTaskDelivery(ctx, db, h.node.ID(), task, revision)
		return err
	})
	return work, err
}

func (h nodeModuleHost) CheckProjectTaskFollowUp(ctx context.Context, task protocol.RequestID, revision uint64) error {
	work, err := h.followUpDelivery(ctx, task, revision)
	if err != nil {
		return err
	}
	if work.Revision != revision {
		return followUpConflict()
	}
	b := protocol.ProjectTaskFollowUpBinding{Task: task, Session: *work.Session, Revision: revision}
	b.Permission, err = h.followUpAuthority(ctx, b)
	if err != nil {
		return err
	}
	_, err = h.node.followUpCall(ctx, *work.ExecutionNode, "check_project_task_follow_up", b)
	return err
}

func (h nodeModuleHost) SubmitIsolatedProjectTaskFollowUp(ctx context.Context, task protocol.RequestID, revision uint64, text string) (protocol.TurnID, error) {
	var zero protocol.TurnID
	if strings.TrimSpace(text) == "" || len(text) > 1024*1024 {
		return zero, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid correction text"}
	}
	work, err := h.followUpDelivery(ctx, task, revision)
	if err != nil {
		return zero, err
	}
	b := protocol.ProjectTaskFollowUpBinding{Task: task, Session: *work.Session, Revision: revision, Fingerprint: followUpFingerprint(text)}
	// Lost replies can recover an immutable receipt, but never authorize another body release.
	var module, fp string
	err = h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		return db.QueryRowContext(ctx, `SELECT module,fingerprint,permission FROM project_task_followup_sources WHERE task=? AND revision=?`, task.String(), revision).Scan(&module, &fp, &b.Permission)
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return zero, err
	}
	if err == nil {
		if module != h.moduleID || fp != b.Fingerprint {
			return zero, followUpConflict()
		}
	} else {
		if work.Revision != revision {
			return zero, followUpConflict()
		}
		b.Permission, err = h.followUpAuthority(ctx, b)
		if err != nil {
			return zero, err
		}
		if _, err = h.node.followUpCall(ctx, *work.ExecutionNode, "check_project_task_follow_up", b); err != nil {
			return zero, err
		}
		err = h.node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			live, err := store.RoutedTaskDelivery(ctx, db, h.node.ID(), task, revision)
			if err != nil {
				return err
			}
			if live.Revision != revision || *live.Session != b.Session || *live.ExecutionNode != *work.ExecutionNode {
				return followUpConflict()
			}
			_, err = db.ExecContext(ctx, `INSERT INTO project_task_followup_sources(task,revision,module,permission,fingerprint,body) VALUES(?,?,?,?,?,?) ON CONFLICT(task,revision) DO NOTHING`, task.String(), revision, h.moduleID, b.Permission, b.Fingerprint, text)
			if err != nil {
				return err
			}
			var match bool
			err = db.QueryRowContext(ctx, `SELECT module=? AND fingerprint=? AND permission=? FROM project_task_followup_sources WHERE task=? AND revision=?`, h.moduleID, b.Fingerprint, b.Permission, task.String(), revision).Scan(&match)
			if err == nil && !match {
				return followUpConflict()
			}
			return err
		})
		if err != nil {
			return zero, err
		}
	}
	reply, err := h.node.followUpCall(ctx, *work.ExecutionNode, "queue_project_task_follow_up", b)
	if err != nil {
		return zero, err
	}
	if reply.Turn == zero {
		return zero, permissionDenied()
	}
	return reply.Turn, nil
}

func (n *Node) serveProjectTaskFollowUp(ctx context.Context, caller protocol.NodeID, req protocol.Request) (link.Admission, error) {
	b, ok := dispatchPayload[protocol.ProjectTaskFollowUpBinding](req.Command.Data)
	if !ok || req.Target != n.ID() || req.Version != protocol.VERSION || req.Plugin != nil || caller == n.ID() {
		return link.Admission{}, permissionDenied()
	}
	return n.resourceReadAdmission(ctx, req, func(ctx context.Context) (protocol.Output, error) {
		reply := protocol.ProjectTaskFollowUpResponse{Binding: b}
		var err error
		switch req.Command.Kind {
		case "read_project_task_follow_up":
			reply.Text, err = n.releaseFollowUpBody(ctx, caller, b)
		case "check_project_task_follow_up":
			err = n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
				_, _, err := store.FollowUpExecutor(ctx, db, n.ID(), caller, b, false, req)
				return err
			})
		case "queue_project_task_follow_up":
			err = n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
				var events []protocol.Event
				var err error
				reply.Turn, events, err = store.FollowUpExecutor(ctx, db, n.ID(), caller, b, true, req)
				if err == nil {
					_, err = store.RecordEvents(ctx, db, n.ID(), events)
				}
				return err
			})
			if err == nil {
				n.publish()
				n.agent.Committed()
			}
		default:
			err = permissionDenied()
		}
		return protocol.Output{Kind: "project_task_follow_up", Data: reply}, err
	})
}

func (n *Node) releaseFollowUpBody(ctx context.Context, peer protocol.NodeID, b protocol.ProjectTaskFollowUpBinding) (string, error) {
	var module, text string
	var owner protocol.User
	check := func(db *sql.Conn) error {
		p, err := store.SyncPeer(ctx, db, n.ID(), peer, "executor")
		if err != nil {
			return err
		}
		owner = p.User
		work, err := store.RoutedTaskDelivery(store.WithUser(ctx, owner), db, n.ID(), b.Task, b.Revision)
		if err != nil {
			return err
		}
		if *work.ExecutionNode != peer || *work.Session != b.Session || work.Revision != b.Revision {
			return permissionDenied()
		}
		return nil
	}
	err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if err := check(db); err != nil {
			return err
		}
		return db.QueryRowContext(ctx, `SELECT module FROM project_task_followup_sources WHERE task=? AND revision=? AND permission=? AND fingerprint=?`, b.Task.String(), b.Revision, b.Permission, b.Fingerprint).Scan(&module)
	})
	if err != nil {
		return "", err
	}
	h := n.moduleHostByID(module)
	cap, err := h.followUpAuthority(store.WithUser(ctx, owner), b)
	if err != nil || !store.AllowsRoutedTaskPermission(cap, b.Permission) {
		return "", permissionDenied()
	}
	err = n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if err := check(db); err != nil {
			return err
		}
		return db.QueryRowContext(ctx, `SELECT body FROM project_task_followup_sources WHERE task=? AND revision=? AND module=? AND permission=? AND fingerprint=?`, b.Task.String(), b.Revision, module, b.Permission, b.Fingerprint).Scan(&text)
	})
	if err != nil {
		return "", err
	}
	return text, nil
}

func (n *Node) loadRoutedFollowUp(ctx context.Context, inv *store.AgentInvocation) error {
	var b protocol.ProjectTaskFollowUpBinding
	check := func(db *sql.Conn) error {
		var err error
		b, err = store.FollowUpExecution(ctx, db, n.ID(), inv)
		return err
	}
	if err := n.profile.Store.Node.Read(ctx, check); err != nil {
		return err
	}
	reply, err := n.followUpCall(ctx, inv.Caller, "read_project_task_follow_up", b)
	if err != nil {
		return err
	}
	if followUpFingerprint(reply.Text) != b.Fingerprint {
		return permissionDenied()
	}
	if err = n.profile.Store.Node.Read(ctx, check); err != nil {
		return err
	}
	inv.Message = protocol.DefaultConversationInput()
	inv.Message.Text = reply.Text
	return nil
}
