package model

import (
	"encoding/json"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Request carries no media bytes. The native envelope selects the authorized
// project, and the service checks the redundant IDs before dispatching.
type Request struct {
	Project     string       `json:"project"`
	Action      string       `json:"action"`
	CanvasID    string       `json:"canvas_id,omitempty"`
	Expected    uint64       `json:"expected,omitempty"`
	Canvas      *Canvas      `json:"canvas,omitempty"`
	Patch       *CanvasPatch `json:"patch,omitempty"`
	DisplayName bool         `json:"display_name,omitempty"` // get_destination: request UI label if revision changed
	ReceiptID   string       `json:"receipt_id,omitempty"`
	Limit       int          `json:"limit,omitempty"` // list: 1–200, or zero for the complete list
	After       string       `json:"after,omitempty"` // exclusive canvas ID from the previous page
	Session     string       `json:"session,omitempty"`
	Destination *Destination `json:"destination,omitempty"`
}

// OutputReceipt describes the latest delivery to a session's current link.
// Retry requests identify it by ID; the client cannot supply replacement paths.
type OutputReceipt struct {
	ID        string   `json:"id"`
	CanvasID  string   `json:"canvas_id"`
	FrameID   string   `json:"frame_id,omitempty"`
	Status    string   `json:"status"`
	Paths     []string `json:"paths"`
	SourceIDs []string `json:"source_ids,omitempty"`
}

type Result struct {
	DestinationRevision uint64         `json:"destination_revision,omitempty"`
	DestinationName     string         `json:"destination_name,omitempty"`
	Receipt             *OutputReceipt `json:"receipt,omitempty"`
	Canvases            []Summary      `json:"canvases,omitempty"`
	Next                string         `json:"next,omitempty"`
	Canvas              *Canvas        `json:"canvas,omitempty"`
	Destination         *Destination   `json:"destination,omitempty"`
}

func (r Request) ReadOnly() bool {
	return r.Action == "list" || r.Action == "read" || r.Action == "get_destination"
}

func Command(req Request) (protocol.Command, error) {
	project, err := protocol.ParseProjectID(req.Project)
	if err != nil {
		return protocol.Command{}, err
	}
	data, err := json.Marshal(req)
	if err != nil {
		return protocol.Command{}, err
	}
	call := &protocol.NativeModuleCall{Module: ModuleID, Action: req.Action, ProjectID: project, ReadOnly: req.ReadOnly(), Input: data}
	if err := call.Validate(); err != nil {
		return protocol.Command{}, err
	}
	return protocol.Command{Kind: protocol.CallNativeModule, Data: call}, nil
}

func Decode(out protocol.Output) (Result, error) {
	payload, ok := protocol.DataAs[protocol.NativeModuleResult](out.Data)
	if out.Kind != protocol.NativeModuleResultKind || !ok || payload.Validate() != nil {
		return Result{}, errors.New("invalid Creative Space response")
	}
	var result Result
	err := json.Unmarshal(payload.Output, &result)
	return result, err
}
