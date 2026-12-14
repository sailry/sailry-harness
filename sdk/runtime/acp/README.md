# ACP client runtime

Use `acp.New` when a separate Agent Client Protocol agent owns the conversation
history and executes tools. The host supplies a connected full-duplex stream
carrying newline-delimited ACP JSON-RPC. It chooses the agent, its isolation,
the connection mechanism and an absolute working directory on the agent.
Closing the stream must interrupt reads and writes. `New` takes ownership even
when initialization fails. The host remains responsible for any child process.

```go
package example

import (
    "context"
    "io"

    "github.com/sailry/sailry-harness/sdk/runtime"
    "github.com/sailry/sailry-harness/sdk/runtime/acp"
)

func converse(ctx context.Context, stream io.ReadWriteCloser, cwd string, emit runtime.Emit) error {
    client, err := acp.New(ctx, stream, acp.Options{Cwd: cwd})
    if err != nil {
        return err
    }
    defer client.Close()

    for _, text := range []string{"Review the changes.", "Summarize the risks."} {
        err := client.Run(ctx, runtime.Request{SessionID: "review", Text: text}, emit)
        if err != nil {
            return err
        }
    }
    return nil
}
```

The initialization context limits the handshake. The client checks the ACP
version and uses agent-managed authentication only when `Options.AuthMethod`
names an advertised method. It offers no host filesystem or terminal access
and sends no MCP server configuration. This cannot restrict the agent's own
access to files or tools. Use a separate connection per trust boundary.

Each host session ID maps to a new remote session on first use. Subsequent
turns reuse that session. Distinct IDs can run concurrently. Overlap on the
same ID returns `ErrBusy`. Set `Request.Model` to a remote ID offered by the
session's model configuration selector. An empty value keeps the agent's
current setting. Unsupported values return `ErrModel` before prompting.

`Run` calls the receiver in order. Text chunks use `runtime.Text`. Tool calls
and changes use `runtime.Tool` with the call ID. Other notifications use
`runtime.Update` with the ACP update kind in `Name`. Tool and update events
carry their JSON in `Data`. Treat those payloads as private. A successful
prompt ends in `runtime.Done` with the stop reason in `Status` and the full
response, including any usage, in `Data`. Return promptly from event receivers.
Each turn buffers a small burst, then applies backpressure to the shared stream.

Permission requests default to rejection. The optional `Options.Permission`
callback receives a context, the host session ID and the ACP permission
request. Return the exact ID of an offered choice, or an empty ID to decline.
Callbacks can overlap and must honor cancellation. The client declines
requests for unknown or idle sessions and invalid option lists.

Cancel the run context to interrupt one turn. A receiver error during streaming
also interrupts the turn. The client retires that session to isolate late
notifications, requests remote closure when supported and starts fresh on the
next run for that host ID. `Close` interrupts all sessions, releases the stream
and can be called repeatedly. Session mappings live only on this connection.
