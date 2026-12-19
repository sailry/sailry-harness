package creativenode

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func toolFixture() model.Canvas {
	return model.Canvas{ID: "board", Name: "Study", Revision: 3, Nodes: []model.Node{
		{ID: "box", Kind: "frame", Name: "Drafts", W: 640, H: 480},
		{ID: "img", Kind: "image", Name: "Alpha", Parent: "box", Path: "images/sample.png", X: 20, W: 120, H: 60},
		{ID: "note", Kind: "text", Name: "Brief", Text: "Private text", X: 750, W: 120, H: 60},
	}, Edges: []model.Edge{{From: "note", To: "img", Kind: "derived"}}}
}

type canvasToolHost struct {
	moduleapi.Host
	project protocol.ProjectID
	session protocol.SessionID
	denied  bool
	calls   []model.Request
	dest    *model.Destination
}

func (h *canvasToolHost) CheckProjectAccess(_ context.Context, id protocol.ProjectID, _ bool) error {
	if id != h.project || h.denied {
		return denied()
	}
	return nil
}

func (h *canvasToolHost) ModuleService(name string) (moduleapi.ModuleService, bool) {
	return h, name == ModuleID
}

func (h *canvasToolHost) Close() error { return nil }

func (h *canvasToolHost) Call(ctx context.Context, _ protocol.NodeID, _ protocol.RequestID, call protocol.NativeModuleCall) (json.RawMessage, error) {
	var req model.Request
	if err := json.Unmarshal(call.Input, &req); err != nil {
		return nil, err
	}
	if req.Project != h.project.String() || req.Session != h.session.String() || call.ProjectID != h.project || call.ReadOnly != req.ReadOnly() || call.Module != ModuleID || call.Action != req.Action {
		return nil, denied()
	}
	h.calls = append(h.calls, req)
	c := toolFixture()
	switch req.Action {
	case "get_destination":
		return json.Marshal(model.Result{Destination: h.dest})
	case "read":
		return json.Marshal(model.Result{Canvas: &c})
	case "create", "save":
		req.Canvas.Revision = req.Expected + 1
		return json.Marshal(model.Result{Canvas: req.Canvas})
	case "list":
		return json.Marshal(model.Result{Canvases: []model.Summary{c.Summary()}})
	default:
		return nil, fmt.Errorf("unexpected action %q", req.Action)
	}
}

func canvasToolTurn() (*canvasToolHost, *contract.AgentInvocation) {
	h := &canvasToolHost{project: protocol.NewProjectID(), session: protocol.NewSessionID()}
	inv := &contract.AgentInvocation{}
	inv.Session.ID, inv.Session.Project, inv.Worktree.Project = h.session, &h.project, &h.project
	inv.Turn.Config = protocol.DefaultSessionConfig()
	inv.Turn.Config.Mode = protocol.WorkModeCode
	return h, inv
}

func TestCanvasToolRegistrationAndPermissions(t *testing.T) {
	m := &module{}
	h, inv := canvasToolTurn()
	tools, err := m.ToolsForTurn(t.Context(), h, inv)
	if err != nil || len(tools) != 5 || len(m.Catalog()) != 5 {
		t.Fatalf("catalog=%v tools=%d err=%v", m.Catalog(), len(tools), err)
	}
	for i, tool := range tools {
		if !tool.Deferred || tool.ReadOnly != (i < 3) || tool.Approval == tool.ReadOnly || tool.Binding == nil || tool.Binding.Module != ModuleID || !strings.Contains(tool.Instruction, "@") {
			t.Fatalf("incorrect policy: %s", tool.Definition.Name)
		}
		for _, in := range []string{`{"project":"another"}`, `{"session":"another"}`, `{} {}`} {
			if got := tool.Execute(t.Context(), canonical.ToolRequest{Arguments: json.RawMessage(in)}); got.Failure == nil {
				t.Errorf("%s accepted %s", tool.Definition.Name, in)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Fatal("invalid arguments reached storage")
	}
	for i, in := range []string{`{}`, `{"canvas_id":"board"}`, `{"canvas_id":"board","thumbnails":false}`, `{"name":"New"}`, `{"canvas_id":"board","expected_revision":3,"intent":"explicit","name":"Next"}`} {
		if got := tools[i].Execute(t.Context(), canonical.ToolRequest{Arguments: json.RawMessage(in)}); got.Failure != nil {
			t.Fatalf("%s: %v", tools[i].Definition.Name, got.Failure)
		}
	}
	if len(h.calls) != 6 || h.calls[3].Action != "create" || h.calls[3].Canvas.ID == "" || h.calls[5].Action != "save" || h.calls[5].Expected != 3 {
		t.Fatalf("unexpected native calls: %+v", h.calls)
	}
	inv.Turn.Config.Mode = protocol.WorkModePlan
	if got := tools[3].Execute(t.Context(), canonical.ToolRequest{Arguments: json.RawMessage(`{"name":"Blocked"}`)}); got.Failure == nil || len(h.calls) != 6 {
		t.Fatal("previously bound create bypassed plan mode")
	}
	inv.Session.ID = protocol.NewSessionID()
	if got := tools[0].Execute(t.Context(), canonical.ToolRequest{Arguments: json.RawMessage(`{}`)}); got.Failure == nil || len(h.calls) != 6 {
		t.Fatal("previously bound tool followed another session")
	}
	for _, test := range []struct {
		name   string
		change func(*canvasToolHost, *contract.AgentInvocation)
		want   int
	}{
		{"plan", func(_ *canvasToolHost, i *contract.AgentInvocation) { i.Turn.Config.Mode = protocol.WorkModePlan }, 3},
		{"read only role", func(_ *canvasToolHost, i *contract.AgentInvocation) {
			i.ChildRole = &protocol.RoleProfile{ReadOnly: true}
		}, 3},
		{"no project", func(_ *canvasToolHost, i *contract.AgentInvocation) { i.Session.Project = nil }, 0},
		{"wrong workspace", func(_ *canvasToolHost, i *contract.AgentInvocation) {
			p := protocol.NewProjectID()
			i.Worktree.Project = &p
		}, 0},
		{"denied", func(h *canvasToolHost, _ *contract.AgentInvocation) { h.denied = true }, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, inv := canvasToolTurn()
			test.change(h, inv)
			got, err := m.ToolsForTurn(t.Context(), h, inv)
			if err != nil || len(got) != test.want || slices.ContainsFunc(got, func(tool toolapi.Tool) bool { return !tool.ReadOnly }) {
				t.Fatalf("tools=%d err=%v", len(got), err)
			}
		})
	}
}

func TestCanvasToolSkillAndDestination(t *testing.T) {
	m := &module{}
	skills := m.Skills()
	if len(skills) != 1 || skills[0].Package != ModuleID || skills[0].Skill.Name != "canvas" {
		t.Fatalf("skill: %+v", skills)
	}
	data, err := fs.ReadFile(skills[0].Tree, skills[0].Skill.Path)
	if err != nil || !strings.Contains(string(data), "read-only context") {
		t.Fatalf("skill text: %v", err)
	}
	h, inv := canvasToolTurn()
	parts, err := m.ModelContextForTurn(t.Context(), h, inv)
	if err != nil || len(parts) != 0 {
		t.Fatalf("unlinked context %v, %v", parts, err)
	}
	h.dest = &model.Destination{CanvasID: "board", FrameID: "box"}
	parts, err = m.ModelContextForTurn(t.Context(), h, inv)
	if err != nil || len(parts) != 1 || !strings.Contains(parts[0], `"frame_id":"box"`) || len(h.calls) != 2 || h.calls[1].Action != "get_destination" {
		t.Fatalf("linked context %v, %v calls=%v", parts, err, h.calls)
	}
	inv.Turn.Config.Mode = protocol.WorkModePlan
	if parts, _ := m.ModelContextForTurn(t.Context(), h, inv); len(parts) != 0 || len(h.calls) != 2 {
		t.Fatal("read-only turn received a placement prompt")
	}
}
