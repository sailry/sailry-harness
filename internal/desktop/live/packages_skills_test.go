package live

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSkillDetailsRetainSourceErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, node := terminalTabsFixture(t)
		const id = "example/skills/office"
		r.App.Settings.MarketSkills = []viewmodel.Skill{{ID: id}}
		entry := protocol.DefaultPluginSkillcatalogEntry()
		entry.ID, entry.Name = id, "office"
		entry.Source = &protocol.PluginSkillcatalogInstallSource{Kind: "git", Data: protocol.PluginSkillsSource{Repository: "https://skills.sh/" + id}}
		r.packages.skillCatalog[id] = entry
		const discoverFailure = "skill discovery was unavailable"
		const documentFailure = "skill document was unavailable"
		failDiscovery, failDocument := true, true
		node.respond = func(request protocol.Request) link.Response {
			switch request.Command.Kind {
			case "discover_skills":
				if failDiscovery {
					failDiscovery = false
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: discoverFailure}}
				}
				value := protocol.DefaultPluginSkillsDiscovery()
				value.Source = protocol.PluginSkillsResolved{Repository: "https://github.com/example/skills", GitRef: "HEAD", Commit: strings.Repeat("a", 40)}
				candidate := protocol.DefaultPluginSkillsCandidate()
				candidate.Name, candidate.Path, candidate.Skill.Name = "skill-office", "office", "office"
				value.Skills = append(value.Skills, candidate)
				return link.Response{Output: protocol.Output{Kind: "skill_discovery", Data: value}}
			case "read_skill_document":
				if failDocument {
					failDocument = false
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: documentFailure}}
				}
				doc := protocol.DefaultPluginSkillsDocument()
				doc.Skill.Name = "office"
				doc.Content = "---\nname: office\n---\nThe skill document"
				return link.Response{Output: protocol.Output{Kind: "skill_document", Data: doc}}
			default:
				t.Errorf("unexpected skill request %q", request.Command.Kind)
				return link.Response{}
			}
		}
		tt := pluginUpdateQueueTester(r)
		tt.SetLocale("en")
		for _, want := range [][2]string{{"market_skill_document_failed", discoverFailure}, {"market_skill_document_failed", documentFailure}, {}} {
			message := [2]string{"not completed"}
			r.loadSkillDocument(id, func(failure, reason string) { message = [2]string{failure, reason} })
			for range 2 {
				synctest.Wait()
				tt.Frame()
			}
			if message != want || tt.HasText("Plugin operation failed") {
				t.Fatalf("details completed with %q, want %q, texts %q", message, want, tt.Texts())
			}
		}
		if got := r.App.Settings.MarketSkills[0].Content; got != "The skill document" {
			t.Fatalf("the retried document body was %q", got)
		}
	})
}

func TestSkillSelectionDialog(t *testing.T) {
	r := &Runtime{App: shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}), Preferences: preferences.Open(t.TempDir() + "/preferences.json")}
	r.App.Settings.PackageActions = &settings.PackageActions{}
	const internalName = "skill-762cafc99e1d6479b5ee992f81f594ef"
	const slug = "godot-2d-movement"
	const description = "Godot 4 CharacterBody2D movement in GDScript"
	display := "Unity inputs"
	r.chooseDiscoveredSkills(skillInstallation{candidates: []protocol.PluginSkillsCandidate{
		{Name: internalName, Skill: protocol.PluginSkill{Name: slug, Description: description}},
		{Name: "skill-other", Skill: protocol.PluginSkill{Name: "unity-input-system", DisplayName: &display, Description: "Bind actions"}},
	}}, func(ok bool) {
		if !ok {
			t.Fatal("selection failed")
		}
	})
	selection := r.App.Settings.PackageActions.Selection
	var installed []int
	selection.Install = func(indices []int, done func(bool)) { installed = indices; done(true) }
	tt := ui.NewTesterWith(r.skillSelectionDialog, 850, 680, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	tt.SetLocale("en")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v %v", label, err, tt.Texts())
		}
		tt.Frame()
	}
	if !tt.HasText(slug) || !tt.HasText(display) || tt.HasText(internalName) || tt.HasText(description) {
		t.Fatalf("initial list: %q", tt.Texts())
	}
	click("Expand " + slug)
	if !tt.HasText(description) || selection.Candidates[0].Selected {
		t.Fatalf("expanded: %q", tt.Texts())
	}
	click("Collapse " + slug)
	if tt.HasText(description) {
		t.Fatal("description still expanded")
	}
	selection.Query = "INPUT-system"
	tt.Frame()
	if tt.HasText(slug) || !tt.HasText(display) {
		t.Fatalf("filtered: %q", tt.Texts())
	}
	click("Select All")
	selection.Query = ""
	tt.Frame()
	click("Install")
	if len(installed) != 1 || installed[0] != 1 {
		t.Fatalf("wrong source indices: %v", installed)
	}
}
