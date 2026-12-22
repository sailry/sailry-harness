package desktop

import (
	"encoding/json"
	"testing"

	st "github.com/egoist/mygo/style"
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
		ui.Column().Style(st.Size(st.Fill)).Children(func() { ui.Box().Key("spacer").Style(st.Height(420)); render(c, scope) })
	}, 620, 500, 1, "zh-CN", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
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
