package composer

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMentionChipRemoveAndUTF16(t *testing.T) {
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
	if got := runeOffsetToUTF16("a😀b", 2); got != 3 {
		t.Fatalf("runeOffsetToUTF16 surrogate = %d, want 3", got)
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

func TestInlineChipPillsAndEntitySearch(t *testing.T) {
	uitest.Parallel(t)
	s := New("model")
	s.Draft = "check @Dev now"
	s.referenceDraft = "check @Dev now"
	s.References = []Reference{
		{ID: "role-1", Kind: Agent, Label: "Dev", chipStarts: []int{6}},
	}
	ctx := &Context{
		Activity: Activity{Connected: true},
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
		s.input(c, ctx, nil, func() bool { return false })
		matched = rootReferences(c, ctx, "t-2")
	}, 640, 240, "en")
	tt.Frame()
	if len(matched) != 1 || matched[0].ID != "task:2" {
		t.Fatalf("rootReferences('t-2') = %+v, want task:2", matched)
	}
	if _, redundant := tt.AccessByRole(ui.RoleButton, "Remove @Dev"); redundant {
		t.Fatal("redundant pill bar above textarea must not be rendered")
	}
}
