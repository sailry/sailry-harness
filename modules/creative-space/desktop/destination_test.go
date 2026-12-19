package desktop

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCreativeAutomaticDestinationAndReceipt(t *testing.T) {
	uitest.Parallel(t)
	p, tab := fixture(t)
	var a shell.Assembly
	Register(&a)
	catalog := i18n.New(a.Locales...)
	scope := shell.OutputContext{App: p.app, OwnerNode: p.node.String(), Project: testProject, Session: protocol.NewSessionID().String()}
	receipt := &model.OutputReceipt{ID: "failed-receipt", Status: "failed", CanvasID: tab.canvas.ID, FrameID: "cover", Paths: []string{"assets/poster.png"}}
	writes := 0
	scope.Report = func(_ *ui.Context, err error) { t.Fatal(err) }
	scope.Execute = func(cmd protocol.Command, done func(*ui.Context, protocol.Output, error)) {
		wire := cmd.Data.(*protocol.NativeModuleCall)
		var req model.Request
		if err := json.Unmarshal(wire.Input, &req); err != nil || req.Session != scope.Session || req.Project != scope.Project {
			t.Fatal(err, req)
		}
		var out model.Result
		switch req.Action {
		case "get_destination":
			out.Receipt = receipt
		case "retry_output":
			writes++
			if req.ReceiptID != "failed-receipt" || req.Canvas != nil || req.Destination != nil || req.CanvasID != "" || receipt.Status != "failed" {
				t.Fatal("client must send only the captured receipt ID", req)
			}
			receipt.Status = "placed"
			out.Receipt = receipt
		default:
			t.Fatal(req.Action)
		}
		data, _ := json.Marshal(out)
		done(nil, protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: data}}, nil)
	}
	page := a.WorkspacePages[0]
	if page.OutputDestination != nil || page.OutputRoute == nil {
		t.Fatal("expected automatic routing without a composer control")
	}
	route := page.OutputRoute(p.app, p.node, p.project)
	if route == nil || route.ID != tab.canvas.ID || route.Revision != tab.committed.Revision || route.Project != p.project || route.Module != model.ModuleID {
		t.Fatal("incorrect capture", route)
	}
	if page.OutputRoute(p.app, protocol.NodeID{1}, p.project) != nil || page.OutputRoute(p.app, p.node, "other") != nil {
		t.Fatal("cross-scope capture")
	}
	p.active = nil
	if page.OutputRoute(p.app, p.node, p.project) != nil || route.ID != "launch" {
		t.Fatal("routing followed a later selection")
	}
	render := func(c *ui.Context, scope shell.OutputContext) {
		renderOutputReceipt(c, shell.ArtifactContext{OutputContext: scope, Node: scope.OwnerNode, Paths: receipt.Paths})
	}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Dark)
		ui.Column(c).Fill().Children(func() { ui.Box(c.Key("spacer")).Height(420); render(c, scope) })
	}, 620, 500, 1, "", ui.TesterOptions{})
	tt.SetLocale("zh-CN")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
		tt.Frame()
	}
	if !tt.HasText(catalog.In("zh-CN", "creative_output_failed")) || writes != 0 {
		t.Fatal("failed delivery should be visible without automatic retry", tt.Texts())
	}
	click(catalog.In("zh-CN", "creative_output_retry"))
	if writes != 1 || !tt.HasText("poster.png") || !tt.HasText(catalog.In("zh-CN", "creative_output_added")) || tt.HasText(catalog.In("zh-CN", "creative_output_retry")) {
		t.Fatal("retry acknowledgement or single-shot behavior", tt.Texts())
	}
}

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
