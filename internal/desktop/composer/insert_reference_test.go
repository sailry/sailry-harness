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
