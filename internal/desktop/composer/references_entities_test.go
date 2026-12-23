package composer

import "testing"

func TestProjectEntityPickerSelectionAndDrop(t *testing.T) {
	children := []Reference{{Kind: Entity, ID: "c/one", Label: "同名", Insert: "one"}, {Kind: Entity, ID: "c/two", Label: "同名", Insert: "two"}}
	s := &State{Draft: "use @ and more"}
	s.ref.shown, s.ref.at = true, trigger{ok: true, marker: '@', start: 4}
	s.choose(nil, &Context{}, nil, Reference{Kind: Entity, Key: true, Label: "selection", Children: children})
	s.syncReferences()
	if s.ref.shown || len(s.References) != 2 || s.Draft != "use @同名 @同名  and more" || s.References[0].Insert != "one" || s.References[1].Insert != "two" {
		t.Fatalf("lost selected entities: %q %+v", s.Draft, s.References)
	}
	drop := Reference{Kind: Entity, ID: "c", Label: "Canvas", Insert: "three"}
	s.dropEntity(&Context{Readonly: true}, drop)
	s.dropEntity(&Context{Stale: func(Reference) bool { return true }}, drop)
	if len(s.References) != 2 {
		t.Fatal("accepted a stale or readonly drop")
	}
	s.dropEntity(&Context{}, drop)
	s.syncReferences()
	if len(s.References) != 3 || s.References[2].Insert != "three" || s.Draft != "use @同名 @同名  and more @Canvas " {
		t.Fatalf("lost drop or selection: %q %+v", s.Draft, s.References)
	}
}

func TestProjectEntityPickerSelectCurrent(t *testing.T) {
	const source = "entity:project/node/project/creative-space"
	root := Reference{Kind: Page, ID: "creative-space", Source: source, Label: "Creative Space"}
	canvas := Reference{Kind: Page, ID: "page:launch", Source: source, Label: "Launch"}
	current := Reference{Kind: Entity, ID: "creative_canvas:launch", Source: source, Label: "reference_select_current", Description: "Launch", Key: true, Insert: "metadata"}
	ctx := &Context{References: []Reference{root}}
	s := &State{Draft: "@"}
	s.ref.shown, s.ref.at = true, trigger{ok: true, marker: '@'}
	var pages []string
	s.AddReferenceChildren(func(r Reference) ([]Reference, bool) {
		pages = append(pages, r.ID)
		if r.ID == root.ID {
			return []Reference{canvas}, true
		}
		return []Reference{current}, true
	})
	if rows := s.rows(nil, ctx); len(rows) != 1 || len(pages) != 0 {
		t.Fatal("root triggered an eager read")
	}
	s.choose(nil, ctx, nil, root)
	rows := s.rows(nil, ctx)
	if len(rows) != 1 || !s.OnReferencePage(source, root.ID) || len(pages) != 1 {
		t.Fatal("missing canvas listing", rows)
	}
	s.choose(nil, ctx, nil, rows[0])
	rows = s.rows(nil, ctx)
	if len(rows) != 1 || !s.OnReferencePage(source, canvas.ID) || len(pages) != 2 {
		t.Fatal("missing canvas children", rows)
	}
	s.choose(nil, ctx, nil, rows[0])
	if len(s.References) != 1 || s.References[0].Label != "Launch" || s.References[0].Insert != "metadata" || s.Draft != "@Launch " || s.OnReferencePage(source, canvas.ID) {
		t.Fatalf("selection lost label or context: %q %+v", s.Draft, s.References)
	}
}

func TestWorkspaceFolderPickerSelectsAbsolutePath(t *testing.T) {
	const folder = "/Users/example/demo/New folder"
	ctx := &Context{FolderReference: func(relative string) (Reference, bool) {
		return Reference{ID: folder, Kind: Folder, Label: folder + "/"}, relative == "New folder"
	}}
	s := &State{Draft: "@"}
	s.ref.shown, s.ref.at = true, trigger{ok: true, marker: '@'}
	s.choose(nil, ctx, nil, Reference{ID: "New folder", Source: "files", Kind: Folder, Label: "New folder"})
	rows := s.rows(nil, ctx)
	if len(rows) != 1 || rows[0].Insert != folder+"/" {
		t.Fatal("missing absolute folder selection", rows)
	}
	s.choose(nil, ctx, nil, rows[0])
	message := s.message(ctx)
	if message.Text != folder+"/" || len(message.References) != 1 || message.References[0].ID != folder || len(message.Attachments) != 0 {
		t.Fatalf("wrong folder message: %+v", message)
	}
}
