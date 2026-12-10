package node

import (
	"context"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestInspectWorkspaceFilesAttachmentUsesCapturedTurnWithoutPluginScope(t *testing.T) {
	t.Parallel()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	attID := protocol.NewAttachmentID()
	turnID := protocol.NewTurnID()
	req := protocol.Request{
		Command: protocol.Command{
			Kind: "read_office",
			Data: &protocol.CommandReadOfficePayload{
				Worktree: protocol.NewWorktreeID(),
				Options: protocol.OfficeRead{
					Source: protocol.OfficeSource{
						Kind: "attachment",
						Data: attID,
					},
				},
			},
		},
	}

	// Without plugin scope AND without capturedTurn: must still fail with permission_denied.
	_, err := n.inspectWorkspaceFiles(context.Background(), req, "", 0, nil)
	if !isFaultCode(err, protocol.ErrorCodePermissionDenied) || !strings.Contains(err.Error(), "attachment inspection requires a captured turn") {
		t.Fatalf("expected missing captured turn fault, got %v", err)
	}

	// With native capturedTurn (request.Plugin == nil): must pass the captured-turn gate
	// and proceed to ResolveTurnAttachment (returning not_found for unknown attachment ID,
	// never "attachment inspection requires a captured turn").
	_, err = n.inspectWorkspaceFiles(context.Background(), req, "", 0, &turnID)
	if err == nil {
		t.Fatal("expected not_found for nonexistent attachment")
	}
	if strings.Contains(err.Error(), "attachment inspection requires a captured turn") {
		t.Fatalf("native capturedTurn was ignored: %v", err)
	}
}
