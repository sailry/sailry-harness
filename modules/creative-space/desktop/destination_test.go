package desktop

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestDestinationRetryScopedOnce(t *testing.T) {
	d := &model.Destination{CanvasID: "board", FrameID: "cover"}
	p := &destinationPicker{current: d, paths: []string{"out.png"}}
	p.Project, p.Session = testProject, protocol.NewSessionID().String()
	var requests []model.Request
	var reply func(*ui.Context, protocol.Output, error)
	p.Execute = func(cmd protocol.Command, done func(*ui.Context, protocol.Output, error)) {
		var req model.Request
		if err := json.Unmarshal(cmd.Data.(*protocol.NativeModuleCall).Input, &req); err != nil {
			t.Fatal(err)
		}
		requests, reply = append(requests, req), done
	}
	p.request(model.Request{Action: "get_destination"})
	r := &model.OutputReceipt{ID: "receipt", CanvasID: d.CanvasID, FrameID: d.FrameID, Status: "failed", Paths: p.paths}
	data, _ := json.Marshal(model.Result{Destination: d, DestinationName: "Renamed / Hero", Receipt: r})
	reply(nil, protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: data}}, nil)
	if len(requests) != 1 || requests[0].Action != "get_destination" || p.receipt == nil || p.receipt.ID != r.ID {
		t.Fatalf("status refresh read files or retried: %+v", requests)
	}
	p.retry("stale")
	p.current = &model.Destination{CanvasID: d.CanvasID}
	p.retry(r.ID)
	p.current = d
	p.retry(r.ID)
	p.retry(r.ID)
	if len(requests) != 2 || requests[1] != (model.Request{Action: "retry_output", Project: p.Project, Session: p.Session, ReceiptID: r.ID}) {
		t.Fatalf("unexpected retry payload: %+v", requests)
	}
	p.Session = protocol.NewSessionID().String()
	p.receipt = nil
	reply(nil, protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: data}}, nil)
	if p.receipt != nil {
		t.Fatal("received a stale result from a previous session")
	}
}
