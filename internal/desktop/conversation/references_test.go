package conversation

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestSavedReferencePieces(t *testing.T) {
	project := Reference{ID: "project", Label: "研究", Open: func() {}}
	role := Reference{ID: "role", Label: "@研究", Open: func() {}}
	longer := Reference{ID: "longer", Label: "研究 Lab", Open: func() {}}
	session := Reference{ID: "session", Label: "讨论", Open: func() {}}
	slashSkill := Reference{ID: "slash-skill", Label: "/PDF", Open: func() {}}
	legacySkill := Reference{ID: "legacy-skill", Label: "PDF", Open: func() {}}
	for _, row := range []struct {
		name, text       string
		refs             []Reference
		inline, detached []string
	}{
		{"unique in text order", "请看\u3000@研究\n再看 @讨论", []Reference{session, project}, []string{"project", "session"}, nil},
		{"slash skill and legacy @ skill", "请用 /PDF 和 @PDF 总结", []Reference{slashSkill, legacySkill}, []string{"slash-skill", "legacy-skill"}, nil},
		{"ambiguous prefix with another occurrence", "请看 @研究\n@研究所", []Reference{project}, nil, []string{"project"}},
		{"repeated text", "输入 @研究 与 @研究", []Reference{project}, nil, []string{"project"}},
		{"two targets, one spelling", "查看 @研究", []Reference{role, project}, nil, []string{"role", "project"}},
		{"overlapping labels", "查看 @研究 Lab", []Reference{longer, project}, nil, []string{"longer", "project"}},
		{"no isolated token", "路径 @研究.md", []Reference{project}, nil, []string{"project"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			pieces, detached := referencePieces(row.text, row.refs)
			var text strings.Builder
			var inlineIDs, detachedIDs []string
			for _, piece := range pieces {
				if piece.start != text.Len() {
					t.Fatalf("piece %q starts at byte %d, want %d", piece.text, piece.start, text.Len())
				}
				text.WriteString(piece.text)
				if piece.target != nil {
					inlineIDs = append(inlineIDs, piece.target.ID)
					if piece.text != referenceToken(piece.target.Label) {
						t.Fatalf("target %q covers %q", piece.target.ID, piece.text)
					}
				}
			}
			for _, ref := range detached {
				detachedIDs = append(detachedIDs, ref.ID)
			}
			if text.String() != row.text || !slices.Equal(inlineIDs, row.inline) || !slices.Equal(detachedIDs, row.detached) {
				t.Fatalf("text=%q inline=%v detached=%v; want text=%q inline=%v detached=%v", text.String(), inlineIDs, detachedIDs, row.text, row.inline, row.detached)
			}
		})
	}
}

func TestSameNameSavedReferencesOpenOnlyTheirPickedTargets(t *testing.T) {
	const text = "Typed @Research and picked @Research @Research @Research"
	var opened []string
	picked := func(id, kind string) Reference {
		return Reference{ID: id, Label: "Research", TypeKey: kind, Open: func() { opened = append(opened, id) }}
	}
	refs := []Reference{picked("p1", "reference_project"), picked("r1", "teams_roles"), picked("p2", "reference_project")}
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column(c).Fill().Children(func() { userMessage(c, text, nil, refs, false) })
	}, 900, 400)
	tester.SetLocale("en")
	tester.Frame()
	tester.Frame()

	project := i18n.In("en", "reference_project") + ": @Research"
	role := i18n.In("en", "teams_roles") + ": @Research"
	want := []string{project + " · p1", role, project + " · p2"}
	var links []string
	for _, item := range tester.AccessAll() {
		if item.Role == ui.RoleLink {
			links = append(links, item.Name)
		}
	}
	if !slices.Equal(links, want) {
		t.Fatalf("links = %v, want only %v", links, want)
	}
	for _, name := range want {
		item, ok := tester.AccessByRole(ui.RoleLink, name)
		if !ok || item.Offscreen || item.Bounds.W <= 0 || item.Bounds.H <= 0 {
			t.Fatalf("saved reference is not visible: %q: %+v", name, item)
		}
		if err := tester.Click(name); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	if !slices.Equal(opened, []string{"p1", "r1", "p2"}) {
		t.Fatalf("clicked references opened %v", opened)
	}
}
