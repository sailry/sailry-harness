package desktop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
	"github.com/sailry/sailry-harness/sdk/native/protocol"
)

func registerReferences(assembly *native.Assembly) {
	assembly.RegisterEntityReferenceProvider(native.EntityReferenceProvider{
		ID: model.ModuleID, Label: "creative_space", Key: true, Icon: icons.Cards,
		Alias: "creative space canvas frame node", ProjectItems: creativeReferences,
	})
}

func creativeReferences(app *native.App, node protocol.NodeID, project, page string) native.EntityReferenceRead {
	// Capture only this window's selection. Never create a tab, save changes,
	// change an output destination or read an asset for an @ reference.
	var selected []native.EntityReferenceItem
	if page == "" {
		selected = committedSelection(app, node, project)
	}
	return func(ctx context.Context, do func(context.Context, protocol.Command) (protocol.Output, error)) ([]native.EntityReferenceItem, error) {
		req := model.Request{Action: "list", Project: project}
		if page != "" {
			if !model.ValidID(page) {
				return nil, errors.New("invalid canvas reference")
			}
			req.Action, req.CanvasID = "read", page
		}
		cmd, err := model.Command(req)
		if err != nil {
			return nil, err
		}
		out, err := do(ctx, cmd)
		if err != nil {
			return nil, err
		}
		result, err := model.Decode(out)
		if err != nil {
			return nil, err
		}
		if page == "" {
			var rows []native.EntityReferenceItem
			if len(selected) > 0 {
				rows = append(rows, native.EntityReferenceItem{Project: project, Label: "creative_reference_selection", Icon: icons.Scan,
					Badge: fmt.Sprint(len(selected)), Selection: selected})
			}
			for _, c := range result.Canvases {
				if model.ValidID(c.ID) {
					rows = append(rows, native.EntityReferenceItem{Page: c.ID, Project: project, Label: c.Name, Description: c.ID, Icon: icons.Cards})
				}
			}
			return rows, nil
		}
		c := result.Canvas
		if c == nil || c.ID != page || c.Revision == 0 {
			return nil, errors.New("missing referenced canvas")
		}
		current := canvasReference(project, c)
		current.Current = true
		rows := []native.EntityReferenceItem{current}
		frames := frameNames(c)
		for _, n := range c.Nodes {
			rows = append(rows, nodeReference(project, c, n, frames))
		}
		return rows, nil
	}
}

func committedSelection(app *native.App, node protocol.NodeID, project string) []native.EntityReferenceItem {
	if app == nil {
		return nil
	}
	value, ok := windows.Load(app.Panel)
	if !ok {
		return nil
	}
	p := value.(*workspace).projects[scope{node: node, project: project}]
	if p == nil || !referenceableTab(p.active) {
		return nil
	}
	t := p.active
	return selectionReferences(project, &t.committed, t.editor.selectedIDs(&t.canvas, t.selected))
}

func referenceableTab(t *canvasTab) bool {
	return t != nil && !t.deleting && t.committed.Revision != 0 && model.ValidID(t.committed.ID) && t.canvas.ID == t.committed.ID
}

func canvasReference(project string, c *model.Canvas) native.EntityReferenceItem {
	return native.EntityReferenceItem{Type: "creative_canvas", ID: c.ID, Project: project, Label: c.Name, Icon: icons.Cards,
		Summary: fmt.Sprintf("Creative Space canvas %s, revision %d, %d nodes, %d edges", c.ID, c.Revision, len(c.Nodes), len(c.Edges))}
}

// Match transient editor selection against the last committed snapshot. A new
// node, unsaved edit or local rename must not leak into another conversation.
func selectionReferences(project string, c *model.Canvas, ids []string) []native.EntityReferenceItem {
	if len(ids) == 0 || c.Revision == 0 || !model.ValidID(c.ID) {
		return nil
	}
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	frames := frameNames(c)
	var rows []native.EntityReferenceItem
	for _, n := range c.Nodes {
		if selected[n.ID] {
			rows = append(rows, nodeReference(project, c, n, frames))
		}
	}
	return rows
}

func frameNames(c *model.Canvas) map[string]string {
	names := make(map[string]string)
	for _, n := range c.Nodes {
		if n.Kind == "frame" {
			names[n.ID] = n.Name
		}
	}
	return names
}

func nodeReference(project string, c *model.Canvas, n model.Node, frames map[string]string) native.EntityReferenceItem {
	typ, icon := "creative_node", icons.File
	switch n.Kind {
	case "frame":
		typ, icon = "creative_frame", icons.Scan
	case "text":
		icon = icons.FileText
	case "image":
		icon = icons.Picture
	case "video":
		icon = icons.VideoPlay
	case "audio":
		icon = icons.Play
	}
	name := n.Name
	if name == "" {
		name = n.ID
	}
	label := referenceExcerpt(c.Name, 150) + " / "
	if frame := frames[n.Parent]; frame != "" {
		label += referenceExcerpt(frame, 150) + " / "
	}
	label += referenceExcerpt(name, 200)
	summary := fmt.Sprintf("Creative Space canvas %s, revision %d, %s %s", c.ID, c.Revision, n.Kind, n.ID)
	if n.Parent != "" {
		summary += ", frame " + n.Parent
	}
	if n.Text != "" {
		summary += ", text: " + n.Text
	} else if n.Path != "" {
		summary += ", path: " + n.Path
	}
	id := c.ID + "/" + n.ID
	if len(id) > 128 {
		// The entity wire limit is smaller than two maximal canvas IDs.
		// Both original keys remain available in the bounded summary.
		id = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(id)))
	}
	return native.EntityReferenceItem{Type: typ, Project: project, ID: id,
		Label: label, Description: n.ID, Alias: n.Kind, Icon: icon,
		Summary: referenceExcerpt(summary, 512)}
}

func referenceExcerpt(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	end := limit - len("…")
	for !utf8.RuneStart(s[end]) {
		end--
	}
	return strings.TrimSpace(s[:end]) + "…"
}
