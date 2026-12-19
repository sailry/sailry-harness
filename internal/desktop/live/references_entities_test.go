package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestCreativeReferenceSelectionAndDrop(t *testing.T) {
	app := &shell.App{}
	node, project := protocol.NodeID{3}, protocol.ProjectID{7}.String()
	source := projectEntitySource(node, project) + "creative-space"
	pages := []composer.Reference{{Kind: composer.Page, Source: source}}
	items := []shell.EntityReferenceItem{{Project: project, Label: "current", Selection: []shell.EntityReferenceItem{
		{Project: project, Type: "creative_frame", ID: "c/title", Label: "Title"},
		{Project: project, Type: "creative_node", ID: "c/body", Label: "Body", Summary: "Hello"},
	}}}
	rows := entityReferenceRows(source, project, items)
	if len(rows) != 1 || len(rows[0].Children) != 2 || rows[0].Insert != "" {
		t.Fatal(rows)
	}
	drag := shell.EntityReferenceDrag{App: app, Node: node, Provider: "creative-space", Item: shell.EntityReferenceItem{Type: "creative_canvas", Project: project, ID: "c", Label: "Canvas"}}
	if droppedEntity(app, node, project, nil, drag).Insert != "" || droppedEntity(&shell.App{}, node, project, pages, drag).Insert != "" || droppedEntity(app, protocol.NodeID{4}, project, pages, drag).Insert != "" || droppedEntity(app, node, "other", pages, drag).Insert != "" {
		t.Fatal("accepted a disabled/cross-scope drop")
	}
	refs := append(rows[0].Children, droppedEntity(app, node, project, pages, drag))
	input := conversationInput(composer.Message{Text: "@Title @Body @Canvas", References: refs})
	if len(input.References) != 3 || len(input.Attachments) != 0 {
		t.Fatal(input)
	}
	for i, id := range []string{"c/title", "c/body", "c"} {
		payload := input.References[i].Target.Data.(protocol.ConversationReferenceTargetEntityPayload)
		if payload.ID != id || payload.Project != project {
			t.Fatal(payload)
		}
	}
}

func TestCreativeReferenceRoundTrip(t *testing.T) {
	project := protocol.ProjectID{7}.String()
	items := []shell.EntityReferenceItem{
		{Project: project, Page: "canvas", Label: "Launch"},
		{Project: project, Type: "creative_node", ID: "canvas/hero", Label: "Launch / Hero", Summary: "image, path: art/hero.png"},
		{Project: protocol.ProjectID{8}.String(), Type: "creative_node", ID: "canvas/hero", Label: "Other project"},
	}
	source := projectEntitySource(protocol.NodeID{1}, project) + "creative-space"
	rows := entityReferenceRows(source, project, items)
	if len(rows) != 2 || rows[0].Kind != composer.Page || rows[0].Insert != "" || rows[1].Kind != composer.Entity {
		t.Fatalf("unexpected project rows: %+v", rows)
	}
	ctx := &composer.Context{References: []composer.Reference{{Kind: composer.Page, Source: source}}}
	if staleReference(ctx, rows[1]) {
		t.Fatal("same project unexpectedly stale")
	}
	ctx.References[0].Source = projectEntitySource(protocol.NodeID{1}, protocol.ProjectID{8}.String()) + "creative-space"
	if !staleReference(ctx, rows[1]) {
		t.Fatal("selection survived project switch")
	}
	input := conversationInput(composer.Message{Text: "Use @Launch / Hero", References: rows[1:]})
	if len(input.Attachments) != 0 || len(input.References) != 1 || input.References[0].Target.Kind != "entity" {
		t.Fatalf("not a context-only reference: %+v", input)
	}
	payload := input.References[0].Target.Data.(protocol.ConversationReferenceTargetEntityPayload)
	if payload.ID != items[1].ID || payload.Project != project || payload.Summary != items[1].Summary || payload.Type != items[1].Type {
		t.Fatalf("lost reference identity: %+v", payload)
	}
	restored, ok := composerReference(input.References[0])
	if !ok || restored.Label != rows[1].Label || restored.ID != rows[1].ID || restored.Insert != rows[1].Insert {
		t.Fatalf("lost reference restoring draft: %+v", restored)
	}
}
