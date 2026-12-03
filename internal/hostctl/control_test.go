package hostctl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type fixtureTransport struct {
	dispatch  func(context.Context, protocol.Request) (link.Admission, error)
	subscribe func(context.Context, protocol.Topic) (link.Subscription, error)
}

func (*fixtureTransport) Target() protocol.NodeID { return protocol.NodeID{1} }
func (*fixtureTransport) Open(context.Context, protocol.StreamID) (link.Stream, error) {
	return nil, errors.New("streams are unavailable")
}
func (transport *fixtureTransport) Dispatch(ctx context.Context, request protocol.Request) (link.Admission, error) {
	return transport.dispatch(ctx, request)
}
func (transport *fixtureTransport) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	if transport.subscribe == nil {
		return nil, errors.New("subscriptions are unavailable")
	}
	return transport.subscribe(ctx, topic)
}
func (*fixtureTransport) WatchConnection(ctx context.Context, changed func(link.ConnectionInfo)) error {
	route := link.RouteLocal
	changed(link.ConnectionInfo{Route: &route})
	<-ctx.Done()
	return ctx.Err()
}

func fixtureAdmission(request protocol.Request, output protocol.Output) link.Admission {
	completed := make(chan link.Response, 1)
	completed <- link.Response{Output: output}
	close(completed)
	return link.Admission{Receipt: protocol.Receipt{ID: request.ID, Durable: request.Command.Durable()}, Completion: completed}
}

func TestHostControlContract(t *testing.T) {
	t.Parallel()
	transport := &fixtureTransport{dispatch: func(_ context.Context, request protocol.Request) (link.Admission, error) {
		return fixtureAdmission(request, protocol.Output{Kind: "power_settings", Data: protocol.DefaultPowerSettings()}), nil
	}}
	request := protocol.Request{Version: protocol.VERSION, ID: protocol.RequestID{2}, Target: transport.Target(), Command: protocol.Command{Kind: "read_power_settings"}}
	frame, err := json.Marshal(requestFrame{Command: "node_request", Version: 1, Request: request})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name  string
		input string
		kinds []string
	}{
		{"hello", "{\"command\":\"node_hello\",\"version\":1}\n", []string{"hello"}},
		{"wrong_version", "{\"command\":\"node_hello\",\"version\":2}\n", []string{"failed"}},
		{"unknown_field", "{\"command\":\"node_hello\",\"version\":1,\"ignored\":true}\n", []string{"failed"}},
		{"request", string(frame) + "\n", []string{"admitted", "completed"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			var output bytes.Buffer
			if err := serveTransport(t.Context(), []byte(row.input), &output, transport); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(&output)
			for _, expected := range row.kinds {
				line, err := readLine(reader, protocol.MAX_FRAME_BYTES)
				if err != nil {
					t.Fatal(err)
				}
				var response struct {
					Version uint8           `json:"version"`
					Node    protocol.NodeID `json:"node"`
					Body    struct {
						Kind string          `json:"kind"`
						Data json.RawMessage `json:"data"`
					} `json:"body"`
				}
				if err := json.Unmarshal(line, &response); err != nil {
					t.Fatal(err)
				}
				if response.Version != 1 || response.Node != transport.Target() || response.Body.Kind != expected {
					t.Fatalf("unexpected control response: %s", line)
				}
				if expected == "hello" && len(response.Body.Data) != 0 {
					t.Fatal("unit replies must omit data")
				}
				if expected == "admitted" {
					var receipt protocol.Receipt
					if json.Unmarshal(response.Body.Data, &receipt) != nil || receipt.ID != request.ID {
						t.Fatal("admission did not retain the real receipt")
					}
				}
				if expected == "completed" {
					var completed protocol.Result[protocol.Output, protocol.Fault]
					if json.Unmarshal(response.Body.Data, &completed) != nil || completed.Ok == nil || completed.Ok.Kind != "power_settings" {
						t.Fatal("completion lost the Rust-compatible result envelope")
					}
				}
			}
			if _, err := reader.ReadByte(); !errors.Is(err, io.EOF) {
				t.Fatal("unexpected extra control result")
			}
		})
	}
	for _, line := range []string{"{}", "{}\n", "{\"x\":\"" + strings.Repeat("x", 64) + "\"}\n"} {
		_, err := readLine(bufio.NewReader(strings.NewReader(line)), 32)
		valid := line == "{}\n"
		if (err == nil) != valid {
			t.Fatalf("NDJSON limit/newline contract: line=%q err=%v", line, err)
		}
	}
}
