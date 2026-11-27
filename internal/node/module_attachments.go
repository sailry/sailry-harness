package node

import (
	"context"
	"database/sql"
	"slices"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ReadTurnAttachment is a native tool host operation. It is deliberately scoped
// more narrowly than the conversation-history reader used by other harness tools.
func (h *nodeModuleHost) ReadTurnAttachment(ctx context.Context, inv *store.AgentInvocation, raw string, maxBytes uint64) (string, []byte, error) {
	id, err := protocol.ParseAttachmentID(raw)
	if err != nil {
		return "", nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid attachment ID"}
	}
	missing := protocol.NewAttachmentNotFound(id)
	if inv == nil || inv.Worktree.Project == nil || !slices.Contains(inv.Message.Attachments, id) {
		return "", nil, missing
	}
	// Verify the persisted binding as well as the invocation capture. A retained
	// history attachment, a joined turn, or another controller's file is ineligible.
	var allowed bool
	err = h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		return db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM turn_attachments b
 JOIN turns t ON t.id=b.turn JOIN sessions s ON s.id=t.session JOIN worktrees w ON w.id=s.worktree
 JOIN attachments a ON a.id=b.attachment AND a.worktree=w.id AND a.caller=t.caller
 WHERE b.turn=?1 AND b.attachment=?2 AND t.caller=?3 AND s.id=?4 AND w.id=?5 AND w.project=?6)`, inv.Turn.ID.String(), id.String(), inv.Caller[:], inv.Session.ID.String(), inv.Worktree.ID.String(), inv.Worktree.Project.String()).Scan(&allowed)
	})
	if err != nil {
		return "", nil, err
	}
	if !allowed {
		return "", nil, missing
	}
	attachment, current, err := h.node.capturedAttachment(ctx, inv.Turn.ID, id)
	if err != nil {
		return "", nil, err
	}
	if !current {
		return "", nil, missing
	}
	if attachment.Spec.Size > maxBytes {
		return "", nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "attachment exceeds batch byte limit"}
	}
	data, err := h.node.transfers.AttachmentBytes(ctx, attachment)
	if err != nil {
		return "", nil, err
	}
	return attachment.Spec.Name, data, nil
}
