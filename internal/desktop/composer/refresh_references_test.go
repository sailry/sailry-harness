package composer

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func BenchmarkSlashPickerDelivery(b *testing.B) {
	s := New("demo")
	s.Running = true
	s.Focus()
	ctx := &Context{Docked: true, Models: []Model{{ID: "demo"}}}
	for i := range 120 {
		name := fmt.Sprintf("skill-%03d", i)
		description := strings.Repeat("Review an application. ", 5)
		if i%3 == 0 {
			description += "Build the project."
		}
		ctx.Commands = append(ctx.Commands, Reference{ID: "tools:" + name, Kind: Skill, Label: "/" + name, Description: description})
	}
	tt := uitest.Fast(func(c *ui.Context) { View(c, s, ctx, &discussionActions{}) }, 760, 620, "en")
	defer tt.Close()
	tt.Frame()
	tt.Type("Please use /b")
	tt.Frame()
	if !tt.HasText("/skill-000") || tt.HasText("/skill-001") {
		b.Fatal("expected a filtered skill list")
	}
	b.ReportAllocs()
	for b.Loop() {
		s.Refresh()
		tt.Frame()
	}
}

func TestPickerSurvivesStreamingRefresh(t *testing.T) {
	for _, marker := range []string{"/", "@"} {
		t.Run(marker, func(t *testing.T) {
			s := New("demo")
			s.Running = true
			s.Focus()
			var opens int
			s.SetReferencePickerOpen(func() { opens++ })
			ctx := &Context{Docked: true, Models: []Model{{ID: "demo"}}}
			for i := range 26 {
				name := fmt.Sprintf("build-%02d", i)
				ctx.Commands = append(ctx.Commands, Reference{ID: "tools:" + name, Kind: Skill, Label: "/" + name})
				ctx.References = append(ctx.References, Reference{ID: name, Kind: File, Label: name})
			}
			tt := uitest.Fast(func(c *ui.Context) { View(c, s, ctx, &discussionActions{}) }, 760, 620, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Type("draft " + marker + "b")
			tt.Frame()
			label := func(i int) string {
				name := fmt.Sprintf("build-%02d", i)
				if marker == "/" {
					return marker + name
				}
				return name
			}
			mount := s.ref.selection
			first, ok := tt.Find(label(1))
			if !ok || mount == nil {
				t.Fatal("picker did not open")
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			tt.Scroll(first.Center(), 0, 260)
			tt.Frame()
			tt.Frame()
			anchor, ok := tt.Find(label(10))
			if !ok || anchor.Y >= first.Y+9*36 {
				t.Fatalf("picker did not scroll: %v, %v", first, anchor)
			}
			before := len(tt.Remakes())
			for i := range 12 {
				// A general delivery can rebuild both source slices and add
				// new rows outside the filter while an answer is streaming.
				ctx.Commands = append(slices.Clone(ctx.Commands), Reference{ID: fmt.Sprint(i), Label: "/edit"})
				ctx.References = append(slices.Clone(ctx.References), Reference{ID: fmt.Sprint(i), Kind: File, Label: "edit"})
				s.Thinking = !s.Thinking
				s.Refresh()
				tt.Frame()
				got, ok := tt.Find(label(10))
				if !ok || got != anchor || s.ref.selection != mount || opens != 1 {
					t.Fatalf("delivery %d replaced the picker or moved the scroll anchor: mounted=%v opens=%d anchor=%v got=%v", i, s.ref.selection == mount, opens, anchor, got)
				}
			}
			for _, rec := range tt.Remakes()[before:] {
				if rec.Remade() && rec.Made > 100 {
					t.Errorf("identical picker results rebuilt %d nodes at %s", rec.Made, rec.At)
				}
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if len(s.References) != 1 || s.References[0].Label != label(1) || s.ref.selection != nil {
				t.Fatalf("selection changed or picker did not close: %+v", s.References)
			}
		})
	}
}

func TestSlashPickerTracksAliasAndVisibility(t *testing.T) {
	s := New("demo")
	s.Focus()
	ctx := &Context{Docked: true, Models: []Model{{ID: "demo"}}}
	tt := uitest.Fast(func(c *ui.Context) { View(c, s, ctx, &discussionActions{}) }, 760, 620, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Type("/b")
	tt.Frame()
	mount := s.ref.selection
	if mount == nil {
		t.Fatal("empty picker did not open")
	}
	ctx.Commands = []Reference{{ID: "a", Kind: Skill, Label: "/edit"}}
	for _, alias := range []string{"", "Build", "review", "Build"} {
		ctx.Commands[0].Alias = alias
		s.Refresh(ReferencesPart)
		tt.Frame()
		if tt.HasText("/edit") != (alias == "Build") || mount != s.ref.selection {
			t.Fatalf("unexpected result for alias %q: %v", alias, tt.Texts())
		}
	}
	ctx.Readonly = true
	s.Refresh()
	tt.Frame()
	if s.ref.selection != nil || tt.HasText("/edit") {
		t.Fatal("read-only composer retained an open picker")
	}
}

func TestPickerUsesCurrentRowsWithoutLosingPressedOption(t *testing.T) {
	s := New("demo")
	s.Focus()
	ctx := &Context{Docked: true, Models: []Model{{ID: "demo"}, {ID: "latest"}}, Commands: []Reference{
		{ID: "a", Kind: ModelCommand, Label: "/build", Insert: "demo"},
		{ID: "b", Kind: ModelCommand, Label: "/bundle", Insert: "demo"},
	}}
	tt := uitest.Fast(func(c *ui.Context) { View(c, s, ctx, &discussionActions{}) }, 760, 620, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Type("/b")
	tt.Frame()
	mount := s.ref.selection
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Type("u")
	tt.Frame()
	if item, ok := tt.AccessByRole(ui.RoleListItem, "/build"); !ok || !item.Selected || mount != s.ref.selection {
		t.Fatal("query change did not reset the highlight in the same picker")
	}
	ctx.Commands[1].Label = "/button"
	s.Refresh(ReferencesPart)
	tt.Frame()
	first, ok := tt.Find("/build")
	if !ok || !tt.HasText("/button") || tt.HasText("/bundle") || mount != s.ref.selection {
		t.Fatalf("changed row did not refresh in place: %v", tt.Texts())
	}
	tt.Press(first.Center(), 0)
	ctx.Commands[0].Insert = "latest"
	ctx.Commands = append(ctx.Commands, Reference{ID: "c", Kind: Skill, Label: "/build-more"})
	s.Refresh()
	tt.Frame()
	if !tt.HasText("/build-more") {
		t.Fatal("new matching result was not shown")
	}
	tt.Release(first.Center())
	tt.Frame()
	if s.Model != "latest" || s.ref.selection != nil {
		t.Fatalf("pressed row was lost or used a stale target: model=%s open=%v", s.Model, s.ref.selection != nil)
	}
}
