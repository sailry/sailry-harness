package memorynode

import (
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
)

// A later Bot or fork can replay the tool's outcome without receiving the
// private query, summary or body. Complete reads authorize edits on this turn.
type memoryToolReceipt struct {
	Status string          `json:"status"`
	Saved  *bool           `json:"saved,omitempty"`
	Reads  []readAuthority `json:"memory_reads,omitempty"`
}

func memoryHistoryReceipt(name string, result engine.ToolResult) memoryToolReceipt {
	receipt := memoryToolReceipt{Status: "completed"}
	if result.Failure != nil || result.ReturnedError || result.Error || result.ReturnedFailure != nil {
		receipt.Status = "failed"
		return receipt
	}
	raw, err := json.Marshal(result.Value)
	if err != nil {
		return receipt
	}
	receipt.Reads = extractReads(name, raw)
	var envelope struct {
		Status  string          `json:"status"`
		Saved   *bool           `json:"saved"`
		Context json.RawMessage `json:"context"`
		Receipt struct {
			Action string `json:"action"`
		} `json:"receipt"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return receipt
	}
	if len(envelope.Context) != 0 {
		if err := json.Unmarshal(envelope.Context, &envelope); err != nil {
			return receipt
		}
	}
	if envelope.Receipt.Action != "" {
		receipt.Status, receipt.Saved = envelope.Receipt.Action, new(true)
	} else if envelope.Status != "" {
		receipt.Status, receipt.Saved = envelope.Status, envelope.Saved
	}
	return receipt
}
