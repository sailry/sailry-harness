# Native Node runtime

Use this adapter with an existing embedded Node and an existing session UUID.
The Node keeps its own model, authentication, tool permissions and history.
The adapter starts no workers or connections. The host owns the Node and
provides a trusted caller identity and authenticated context.

```go
package example

import (
    "context"

    node "github.com/sailry/sailry-harness/sdk/native/node/runtime"
    "github.com/sailry/sailry-harness/sdk/native/protocol"
    "github.com/sailry/sailry-harness/sdk/runtime"
    "github.com/sailry/sailry-harness/sdk/runtime/native"
)

func review(ctx context.Context, n *node.Node, caller protocol.NodeID, session protocol.SessionID, emit runtime.Emit) error {
    client, err := native.New(n, caller)
    if err != nil {
        return err
    }
    defer client.Close()
    return client.Run(ctx, runtime.Request{
        SessionID: session.String(),
        Text: "Review the latest changes.",
    }, emit)
}
```

Reuse one client per caller. Never derive the caller ID from untrusted input.
A nonempty `Request.Model` must match the session configuration. A mismatch
returns `ErrModel` without editing the session. Concurrent runs on distinct
sessions are supported. Same-session overlap returns `ErrBusy`.

The adapter subscribes before submitting and follows the returned turn ID.
`runtime.Text` carries assistant text fragments by entry ID. A `replace_text`
update supplies corrected full text for that ID. `runtime.Tool` carries tool
calls and results. `runtime.Update` carries native run changes, entries, other
deltas, approvals and questions. Keep payloads private. The host handles
approvals and questions through existing Node controls. The adapter never
answers or grants them. A completed turn emits `runtime.Done`. Native faults
propagate as errors.

Cancellation, connection loss or a receiver error during streaming triggers
a bounded `stop_turn` request for that turn only. If a submission outcome is
unknown, inspect the supplied request ID before retrying. Closing the client
cancels its runs and leaves the Node running. Wait for those runs to return
before shutting down the Node.
