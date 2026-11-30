package composer

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMentionChipRemoveAndEntitySearch(t *testing.T) {
	s := &State{
		Draft:          "check @#T-2 Focus audit please",
		referenceDraft: "check @#T-2 Focus audit please",
		References: []Reference{
			{ID: "task:2", Kind: Entity, Label: "#T-2 Focus audit", chipStarts: []int{6}},
		},
	}
	spans := s.chipOccurrences()
	if len(spans) != 1 || spans[0].start != 6 || spans[0].end != 23 {
		t.Fatalf("unexpected chip spans: %+v", spans)
	}
	if sp, ok := s.chipContaining(10); !ok || sp.start != 6 || sp.end != 23 {
		t.Fatalf("expected chipContaining(10) to match chip: %+v, %v", sp, ok)
	}
	if !s.removeChipSpan(spans[0].start, spans[0].end) {
		t.Fatal("removeChipSpan returned false")
	}
	if s.Draft != "check please" {
		t.Fatalf("Draft after removeChipSpan = %q, want %q", s.Draft, "check please")
	}
	if len(s.References) != 0 {
		t.Fatalf("expected References cleared, got %+v", s.References)
	}
}

func TestMentionChipPillBarSelectAndRemove(t *testing.T) {
	uitest.Parallel(t)
	s := &State{
		Draft:          "check @Dev now",
		referenceDraft: "check @Dev now",
		References: []Reference{
			{ID: "role-1", Kind: Agent, Label: "Dev", chipStarts: []int{6}},
		},
	}
	ctx := &Context{
		References: []Reference{
			{
				ID: "tasks", Source: "entity:tasks", Kind: Page, Label: "Tasks", Alias: "task t-",
				Children: []Reference{
					{Source: "entity:tasks", ID: "task:2", Kind: Entity, Label: "#T-2 Focus audit", Badge: "Beacon"},
				},
			},
		},
	}
	var matched []Reference
	tt := uitest.Fast(func(c *ui.Context) {
		s.referenceChipsBar(c, ctx)
		matched = rootReferences(c, ctx, "t-2")
	}, 640, 240, "en")
	if len(matched) != 1 || matched[0].ID != "task:2" {
		t.Fatalf("rootReferences('t-2') = %+v, want task:2", matched)
	}
	if err := tt.Click("@Dev"); err != nil {
		t.Fatalf("clicking @Dev pill: %v", err)
	}
	tt.Frame()
	if s.pendingSelect == nil || *s.pendingSelect != [2]int{6, 10} {
		t.Fatalf("expected pendingSelect [6, 10], got %+v", s.pendingSelect)
	}
	if err := tt.Click("Remove @Dev"); err != nil {
		t.Fatalf("clicking Remove @Dev: %v", err)
	}
	tt.Frame()
	if s.Draft != "check now" || len(s.References) != 0 {
		t.Fatalf("expected direct delete to remove chip, got Draft=%q Refs=%+v", s.Draft, s.References)
	}
}
