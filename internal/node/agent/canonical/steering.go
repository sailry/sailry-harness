package canonical

import (
	"bytes"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// SteeredBeforeStartMessage also identifies cancellation receipts written by
// older runtimes. Other cancellations may represent work that actually ran.
const SteeredBeforeStartMessage = "Tool call did not start before queued guidance redirected the turn"

// SteeredBeforeStart matches only the engine's unstarted receipt, never a
// generic cancellation, an interrupted operation or a tool's own output.
func (r *ToolResponse) SteeredBeforeStart() bool {
	if r.Status != ToolErrorStatus || r.Format != MCPError || !bytes.Contains(r.Result.Value, []byte(SteeredBeforeStartMessage)) {
		return false
	}
	var envelope ToolError
	var fault protocol.Fault
	return json.Unmarshal(r.Result.Value, &envelope) == nil && envelope.Code == -32000 &&
		envelope.Message == SteeredBeforeStartMessage && json.Unmarshal(envelope.Data, &fault) == nil &&
		fault.Code == protocol.ErrorCodeCancelled && fault.Message == SteeredBeforeStartMessage
}
