package composer_test

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
)

// An entity reference goes after the draft's text as a chip, once.
func TestInsertReferenceAppendsEntityChipOnce(t *testing.T) {
	s := &composer.State{Draft: "Look at"}
	task := composer.Reference{Source: "entity:tasks", ID: "task:9", Kind: composer.Entity, Label: "#T-9 Fix callback", Insert: `{"type":"task","id":"9"}`}
	if !s.InsertReference(task) {
		t.Fatal("InsertReference(task) failed")
	}
	if s.Draft != "Look at @#T-9 Fix callback " || len(s.References) != 1 || s.References[0].ID != task.ID {
		t.Fatalf("draft=%q refs=%+v", s.Draft, s.References)
	}
	if !s.InsertReference(task) || s.Draft != "Look at @#T-9 Fix callback " || len(s.References) != 1 {
		t.Fatalf("a second insert changed the draft: %q %+v", s.Draft, s.References)
	}
	if s.InsertReference(composer.Reference{ID: "team", Kind: composer.TeamReference, Label: "Dev"}) {
		t.Fatal("a recipient went in as a plain reference")
	}
}

func TestInsertReferenceReplacesStudioTemplateEntityCleanly(t *testing.T) {
	s := &composer.State{Draft: "冬季新品玻尿酸精华海报"}
	t1 := composer.Reference{Source: "entity:studio-templates", ID: "studio_template:mag", Kind: composer.Entity, Label: "杂志编辑风海报"}
	t2 := composer.Reference{Source: "entity:studio-templates", ID: "studio_template:cafe", Kind: composer.Entity, Label: "咖啡馆旅行手账"}
	if !s.InsertReference(t1) {
		t.Fatal("InsertReference(t1) failed")
	}
	if s.Draft != "冬季新品玻尿酸精华海报 @杂志编辑风海报 " || len(s.References) != 1 || s.References[0].ID != t1.ID {
		t.Fatalf("after t1: draft=%q refs=%+v", s.Draft, s.References)
	}
	if !s.InsertReference(t2) {
		t.Fatal("InsertReference(t2) failed")
	}
	if s.Draft != "冬季新品玻尿酸精华海报 @咖啡馆旅行手账 " || len(s.References) != 1 || s.References[0].ID != t2.ID {
		t.Fatalf("after t2: draft=%q refs=%+v", s.Draft, s.References)
	}
	if !s.RemoveReferencesByPrefix("studio_template:") {
		t.Fatal("RemoveReferencesByPrefix failed")
	}
	if s.Draft != "冬季新品玻尿酸精华海报 " || len(s.References) != 0 {
		t.Fatalf("after clear: draft=%q refs=%+v", s.Draft, s.References)
	}
}
