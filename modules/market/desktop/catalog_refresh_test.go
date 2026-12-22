package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"testing"
)

func TestMarketCardsSurviveCatalogDeliveries(t *testing.T) {
	for kind, label := range []string{"plugins", "skills", "themes", "bots"} {
		for _, change := range []string{"other", "same", "width"} {
			t.Run(label+"/"+change, func(t *testing.T) {
				s := settings.NewLive()
				s.MarketKind, s.MarketLoad = kind, preview.Fetch{Loaded: true}
				s.PackageActions = &settings.PackageActions{}
				s.MarketPlugins = []preview.Package{{ID: "a", Name: "Keep"}, {ID: "b", Name: "Other"}}
				s.MarketSkills = []preview.Skill{{ID: "a", Name: "Keep"}, {ID: "b", Name: "Other"}}
				s.Themes = []viewmodel.MarketTheme{{ID: "a", Name: "Keep"}, {ID: "b", Name: "Other"}}
				s.MarketBots = []preview.MarketBot{{ID: "a", Name: "Keep"}, {ID: "b", Name: "Other"}}
				r := &renderer{}
				tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, testCatalog); r.render(c, s) }, 1180, 700, 1, "en", uitest.Quiet)
				defer tt.Close()
				defer uitest.CheckSignals(t, tt)
				tt.Frame()
				tt.Frame()
				b, ok := tt.AccessByRole(ui.RoleButton, "Keep")
				if !ok {
					t.Fatalf("missing card: %v", tt.Texts())
				}
				at := b.Bounds.Center()
				tt.Press(at, 0)
				tt.Frame()
				start := len(tt.Remakes())
				switch change {
				case "other":
					s.MarketPlugins[1].Name = "Changed"
					s.MarketSkills[1].Name = "Changed"
					s.Themes[1].Name = "Changed"
					s.MarketBots[1].Name = "Changed"
					s.Refresh()
				case "same":
					s.Refresh()
				case "width":
					tt.Resize(1182, 702)
				}
				tt.Frame()
				tt.Frame()
				if change == "other" && !tt.HasText("Changed") {
					t.Fatal("stale adjacent card")
				}
				if change == "same" {
					for _, ev := range tt.Remakes()[start:] {
						if ev.Remade() && ev.Made > 0 {
							t.Errorf("equivalent delivery remade nodes: %+v", ev)
							break
						}
					}
				}
				tt.Release(at)
				tt.Frame()
				if s.Details == nil || s.Details.ID != "a" {
					t.Fatal("lost card press")
				}
			})
		}
	}
}

func TestMarketResizeRetainsSearchFocus(t *testing.T) {
	s := settings.NewLive()
	s.MarketKind, s.MarketLoad = 1, preview.Fetch{Loaded: true}
	r := &renderer{}
	tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, testCatalog); r.render(c, s) }, 1180, 700, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeySlash)
	tt.Frame()
	tt.Type("cur")
	tt.Resize(1184, 704)
	tt.Frame()
	tt.Frame()
	tt.Type("rent")
	if s.MarketQuery != "current" {
		t.Fatalf("lost search focus %q", s.MarketQuery)
	}
}

func TestMarketRetainedActionResolvesCurrentHandler(t *testing.T) {
	s := settings.NewLive()
	s.MarketKind, s.MarketLoad = 1, preview.Fetch{Loaded: true}
	s.MarketSkills = []preview.Skill{{ID: "keep", Name: "Keep"}}
	var installed string
	s.PackageActions = &settings.PackageActions{MarketSkill: func(string) { installed = "old" }}
	r := &renderer{}
	tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, testCatalog); r.render(c, s) }, 1180, 700, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "market_install"))
	if !ok {
		t.Fatalf("missing action: %v", tt.Texts())
	}
	tt.Press(b.Bounds.Center(), 0)
	tt.Frame()
	s.PackageActions = &settings.PackageActions{MarketSkill: func(id string) { installed = id }}
	s.Refresh()
	tt.Frame()
	tt.Release(b.Bounds.Center())
	tt.Frame()
	if installed != "keep" {
		t.Fatalf("stale install callback %q", installed)
	}
}
