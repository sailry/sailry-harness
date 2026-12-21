package conversation

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestSameNameSavedReferencesOpenOnlyTheirPickedTargets(t *testing.T) {
	const text = "Typed @Research and picked @Research @Research @Research"
	var opened []string
	picked := func(id, kind string) Reference {
		return Reference{ID: id, Label: "Research", TypeKey: kind, Open: func() { opened = append(opened, id) }}
	}
	refs := []Reference{picked("p1", "reference_project"), picked("r1", "teams_roles"), picked("p2", "reference_project")}
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() {
			ui.Column().Style(style.Size(style.Fill)).Children(func() { userMessage(c, text, nil, refs, false) })
		})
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
