package creativenode

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// putReceipt runs inside the producer's write transaction. Keep only the latest
// receipt per project/session. A delivery is not a persistent tool permission.
// Never accept paths, destination or source IDs from retry RPCs.
func putReceipt(ctx context.Context, db *sql.Conn, req model.Request, receipt model.OutputReceipt) error {
	if !model.ValidID(receipt.ID) || !model.ValidID(receipt.CanvasID) || receipt.FrameID != "" && !model.ValidID(receipt.FrameID) || (receipt.Status != "placed" && receipt.Status != "failed") || len(receipt.Paths) == 0 {
		return invalid("Invalid output receipt")
	}
	for _, path := range receipt.Paths {
		if !model.ValidPath(path) {
			return invalid("Invalid output receipt path")
		}
	}
	for _, source := range receipt.SourceIDs {
		if !model.ValidID(source) {
			return invalid("Invalid output source ID")
		}
	}
	if d := req.Destination; d != nil && (d.CanvasID != receipt.CanvasID || d.FrameID != receipt.FrameID) {
		return denied()
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	// Leave room for the destination and enclosing get_destination response.
	if len(data) > model.MaxCanvasBytes {
		return &protocol.Fault{Code: protocol.ErrorCodeLimitExceeded, Message: "Output receipt exceeds the native call limit"}
	}
	_, err = db.ExecContext(ctx, `INSERT INTO output_receipts(project,session,body) VALUES(?,?,?)
		ON CONFLICT(project,session) DO UPDATE SET body=excluded.body`, req.Project, req.Session, data)
	return err
}

func readReceipt(ctx context.Context, db *sql.Conn, project, session string) (*model.OutputReceipt, error) {
	var body []byte
	err := db.QueryRowContext(ctx, `SELECT body FROM output_receipts WHERE project=? AND session=?`, project, session).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var receipt model.OutputReceipt
	if err := json.Unmarshal(body, &receipt); err != nil {
		return nil, err
	}
	return &receipt, nil
}

func retryReceipt(ctx context.Context, db *sql.Conn, req model.Request) (model.Result, error) {
	if !model.ValidID(req.ReceiptID) || req.Destination != nil || req.CanvasID != "" || req.Canvas != nil || req.Expected != 0 {
		return model.Result{}, invalid("Retry requires only a session and receipt ID")
	}
	d, err := readDestination(ctx, db, req.Project, req.Session)
	if err != nil {
		return model.Result{}, err
	}
	receipt, err := readReceipt(ctx, db, req.Project, req.Session)
	if err != nil {
		return model.Result{}, err
	}
	if receipt == nil || receipt.ID != req.ReceiptID || receipt.Status != "failed" {
		return model.Result{}, &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "Output receipt changed. Refresh the destination and try again."}
	}
	// Only the Node-created receipt selects the retry target. A later
	// set_destination, unlink, delete or clear invalidates this receipt.
	req.Destination = &model.Destination{CanvasID: receipt.CanvasID, FrameID: receipt.FrameID}
	result, err := retryOutput(ctx, db, req, *receipt)
	if err != nil {
		return model.Result{}, err
	}
	receipt.Status = "placed"
	if err := putReceipt(ctx, db, req, *receipt); err != nil {
		return model.Result{}, err
	}
	result.Destination, result.Receipt = d, receipt
	return result, nil
}

// Receipts can belong to a window target, not necessarily a session link.
// Remove them before a canvas or frame ID can be reused.
func clearReceipts(ctx context.Context, db *sql.Conn, project, canvas, frame string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM output_receipts WHERE project=?
		AND json_extract(CAST(body AS TEXT),'$.canvas_id')=?
		AND (?='' OR json_extract(CAST(body AS TEXT),'$.frame_id')=?)`, project, canvas, frame, frame)
	return err
}

func unlinkCanvas(ctx context.Context, db *sql.Conn, project, canvas, frame string) error {
	if err := clearReceipts(ctx, db, project, canvas, frame); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `DELETE FROM destinations WHERE project=? AND canvas=? AND (?='' OR frame=?)`, project, canvas, frame, frame)
	return err
}
