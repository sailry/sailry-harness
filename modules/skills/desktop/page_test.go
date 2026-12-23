package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

var testCatalog = i18n.New(Locales)

func TestSkillPageAndSource(t *testing.T) {
	e := skillInstall{source: 1, link: "https://example.com/x"}
	if e.Check() != "skill_source_link_invalid" {
		t.Error("skills.sh link passed")
	}
	s := settings.New()
	s.SetNativePages([]settings.NativePage{Page()})
	s.ShowDetails(settings.DetailPlugin, "git")
	s.Open(settings.Skills)
	if s.Section != settings.Skills || s.Details != nil {
		t.Fatal("opening Skills did not replace the current page and close details")
	}
}

func TestSkillInstallCompletionAfterNodeChange(t *testing.T) {
	s := settings.NewLive()
	s.SetNativePages([]settings.NativePage{Page()})
	s.Open(settings.Skills)
	var complete func(bool)
	var draft settings.SkillSourceDraft
	s.PackageActions = &settings.PackageActions{InstallSkill: func(value settings.SkillSourceDraft, done func(bool)) {
		draft, complete = value, done
	}}
	tester := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 960, 800, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tester.Close)
	tester.SetLocale("en")
	press := func(key string) {
		t.Helper()
		if err := tester.Click(testCatalog.In("en", key)); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		tester.Advance(time.Second)
	}
	tester.Frame()
	p := pageFor(s.Model)
	press("skills_install")
	before := len(tester.Remakes())
	press("skill_source_skills")
	press("skill_source_git")
	for _, r := range tester.Remakes()[before:] {
		if r.Remade() && r.Made == 0 && r.Retired == 0 {
			t.Fatalf("changing the source remounted the install dialog: %+v", r)
		}
	}
	if sites := tester.Untracked(); len(sites) != 0 {
		t.Fatalf("untracked reads opening skill installation: %v", sites)
	}
	label := testCatalog.In("en", "skills_repository")
	field, ok := tester.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("missing Git repository field: %q", tester.Texts())
	}
	tester.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tester.Type("https://example.test/skills.git")
	s.Refresh()
	tester.Frame()
	if field, ok = tester.AccessByRole(ui.RoleTextField, label); !ok || !field.Focused || p.install.repository != "https://example.test/skills.git" {
		t.Fatalf("repository input lost the draft or focus: %+v %q", field, p.install.repository)
	}

	label = testCatalog.In("en", "skills_subdirectory")
	field, ok = tester.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatal("missing subdirectory input")
	}
	tester.ClickAt(field.Bounds.Center())
	tester.Type("docs")
	s.Refresh()
	tester.Frame()
	tester.Type("/review")
	if p.install.path != "docs/review" {
		t.Fatalf("subdirectory lost focus: %q", p.install.path)
	}

	press("plugins_install")
	if complete == nil || draft.Repository != p.install.repository || !p.install.pending {
		t.Fatal("the Skills dialog did not submit its repository")
	}
	s.CloseManagedPackageDialogs()
	s.Refresh()
	tester.Frame()
	tester.Advance(time.Second)
	press("skills_install")
	complete(true)
	if !p.install.open || p.install.repository != "" {
		t.Fatal("the previous Node's install affected the new dialog")
	}
}

func TestSkillStatusTabs(t *testing.T) {
	s := settings.New()
	s.SetNativePages([]settings.NativePage{Page()})
	s.Open(settings.Skills)
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 960, 800)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	for _, tc := range []struct {
		key               string
		enabled, disabled bool
	}{
		{"settings_filter_enabled", true, false},
		{"settings_filter_disabled", false, true},
		{"settings_filter_all", true, true},
	} {
		if err := tt.Click(testCatalog.In("en", tc.key)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("release-notes") != tc.enabled || tt.HasText("sql-style") != tc.disabled {
			t.Errorf("%s: %q", tc.key, tt.Texts())
		}
	}
}

func TestSkillSwitchSurvivesDeliveryAndResize(t *testing.T) {
	for _, change := range []string{"delivery", "other", "updates", "width"} {
		t.Run(change, func(t *testing.T) {
			s := settings.New()
			s.SkillList = []preview.Skill{{ID: "first", Name: "First", Enabled: true}, {ID: "second", Name: "Second"}}
			tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, testCatalog); Page().Render(c, s) }, 1000, 700, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			sw, ok := tt.Find(testCatalog.In("en", "plugins_enabled") + " First")
			if !ok {
				t.Fatalf("missing switch %v", tt.Texts())
			}
			tt.Press(sw.Center(), 0)
			tt.Frame()
			if change == "width" {
				tt.Resize(1002, 700)
			} else {
				s.SkillList = slices.Clone(s.SkillList)
				switch change {
				case "other":
					s.SkillList[1].Name = "Changed"
				case "updates":
					s.Busy = map[string]bool{settings.BusySkillUpdates: true}
				}
				s.Refresh()
			}
			tt.Frame()
			tt.Frame()
			if change == "other" && !tt.HasText("Changed") {
				t.Fatal("stale adjacent skill")
			}
			tt.Release(sw.Center())
			tt.Frame()
			if s.SkillList[0].Enabled {
				t.Fatal("lost toggle or stale skill")
			}
		})
	}
}
