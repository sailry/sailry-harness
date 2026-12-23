package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

var testCatalog = i18n.New(Locales)

func TestBrandCatalogKeepsPressedFilterAndOpenMenu(t *testing.T) {
	s := settings.NewLive()
	m := For(s)
	view := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		theme.Apply(c, "", theme.Dark)
		Page().Render(c, s)
	}, 1100, 900, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer view.Close()
	defer uitest.CheckSignals(t, view)
	view.Frame()
	button, ok := view.AccessByRole(ui.RoleMenuButton, testCatalog.In("en", "provider_type"))
	if !ok {
		t.Fatal("missing provider filter")
	}
	view.Press(button.Bounds.Center(), 0)
	view.Frame()
	before := len(view.Remakes())
	m.Brands = []preview.Brand{{ID: "first", Name: "First brand"}}
	m.Refresh()
	view.Frame()
	for _, r := range view.Remakes()[before:] {
		if r.Remade() && r.Retired > 0 {
			t.Errorf("a late brand replaced the pressed filter: %+v", r)
		}
	}
	view.Release(button.Bounds.Center())
	view.Frame()
	if !view.HasText("First brand") {
		t.Fatal("catalog arrival interrupted the press")
	}
	m.Brands = append(m.Brands, preview.Brand{ID: "second", Name: "Second brand"})
	m.Refresh()
	view.Frame()
	if !view.HasText("Second brand") || !view.HasText("First brand") {
		t.Fatal("the open filter did not receive the latest brands")
	}
	if err := view.Click("Second brand"); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Second)
	view.Frame()
	if m.family != "second" || !view.HasText("Second brand") {
		t.Fatal("the late brand could not be selected")
	}
	m.Brands[1].Name = "Renamed brand"
	m.Refresh()
	view.Frame()
	if !view.HasText("Renamed brand") {
		t.Fatal("selected brand label is stale")
	}
}

func TestAddProviderRequiresUsableMetadata(t *testing.T) {
	for _, test := range []struct {
		name    string
		catalog viewmodel.Catalog
		allowed bool
	}{
		{"missing metadata", viewmodel.Catalog{}, false},
		{"bundled metadata", viewmodel.Catalog{Bundled: true}, true},
		{"downloaded metadata", viewmodel.Catalog{Updated: true}, true},
	} {
		for _, welcome := range []bool{false, true} {
			name := test.name
			if welcome {
				name += " in welcome picker"
			}
			t.Run(name, func(t *testing.T) {
				s := settings.New()
				m := For(s)
				m.Live, m.Catalog = true, test.catalog
				m.Brands = []preview.Brand{{ID: "fixture", Name: "Fixture", Methods: []preview.Method{{ID: "fixture", Keyed: true, API: "responses"}}}}
				created, chosen := 0, false
				m.ProviderActions.NewID = func() string { created++; return "new-provider" }
				var shown string
				tester := uitest.New(func(c *ui.Context) {
					i18n.Bind(c, testCatalog)
					theme.Apply(c, "", theme.Dark)
					if welcome {
						m.Picker(c, func() { chosen = true }, nil)
					} else {
						Page().Render(c, s)
					}
					ui.ToastViewportBase(func(ui.Element) {}, func(toast ui.ToastParts) { shown = toast.Title })
				}, 1100, 900, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
				t.Cleanup(tester.Close)
				tester.Frame()
				label := testCatalog.In("en", "settings_add")
				if welcome {
					label = "Fixture"
				}
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
				if test.allowed {
					if !m.provider.open || created != 1 || welcome && !chosen || shown != "" {
						t.Fatalf("usable metadata blocked adding a channel: open=%v created=%d chosen=%v toast=%q", m.provider.open, created, chosen, shown)
					}
				} else if m.provider.open || created != 0 || chosen || shown != testCatalog.In("en", "provider_catalog_required") {
					t.Fatalf("missing metadata did not stop the operation with a prompt: open=%v created=%d chosen=%v toast=%q", m.provider.open, created, chosen, shown)
				}
			})
		}
	}
}

func TestMissingProviderMetadataKeepsEditorDraft(t *testing.T) {
	m := testController()
	m.Live, m.Catalog = true, viewmodel.Catalog{}
	m.Brands = []preview.Brand{{ID: "fixture", Methods: []preview.Method{{ID: "fixture", API: "responses", Custom: true, Keyed: true}}}}
	channel := preview.Channel{ID: "saved", Revision: 3, Name: "Saved", Method: "fixture", API: "responses", Auth: preview.AuthKey, KeySet: true,
		Endpoint: "https://fixture.example/v1", Models: []preview.ChannelModel{{ID: "fixture-model", Name: "Fixture model", Context: 128000, Output: 16384, DefaultEffort: "default"}}}
	m.ProviderActions.Discover = func(settings.ProviderDraft, func([]viewmodel.ChannelModel)) {
		t.Fatal("discovery sent a request without usable metadata")
	}
	saved := false
	m.ProviderActions.Save = func(draft settings.ProviderDraft, done func(settings.ProviderSaveResult)) {
		saved = true
		done(settings.ProviderSaveResult{Failed: []string{"fixture-node"}})
	}
	e := &m.provider
	e.edit(m, &channel)
	e.name = "Keep this draft"
	var shown string
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		theme.Apply(c, "", theme.Dark)
		providerEditorDialog(c, m)
		ui.ToastViewportBase(func(ui.Element) {}, func(toast ui.ToastParts) { shown = toast.Title })
	}, 1100, 1100, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	t.Cleanup(tester.Close)
	tester.Frame()
	tester.Advance(time.Second)
	tester.Frame()
	click := func(key string) {
		t.Helper()
		if err := tester.Click(testCatalog.In("en", key)); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	for _, action := range []string{"provider_discover", "provider_add_model"} {
		click(action)
		if shown != testCatalog.In("en", "provider_catalog_required") || e.probing || e.name != "Keep this draft" || len(e.models) != 1 || e.models[0].id != "fixture-model" {
			t.Fatalf("blocked %s replaced the draft or left it busy: %+v, toast=%q", action, e, shown)
		}
	}
	click("provider_save")
	if !saved || e.name != "Keep this draft" || !e.open {
		t.Fatal("missing metadata prevented an unrelated save or dropped a failed-save draft")
	}
	click("settings_delete")
	if len(e.models) != 0 {
		t.Fatal("missing metadata prevented deleting a model")
	}
}

func TestBundledProviderCatalogLabel(t *testing.T) {
	s := settings.New()
	m := For(s)
	m.Catalog = viewmodel.Catalog{Bundled: true}
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		Page().HeadingActions(c, s)
	}, 1000, 600, 1, "en", ui.TesterOptions{})
	t.Cleanup(tester.Close)
	defer checkProviderSignals(t, tester)
	tester.Frame()
	if !tester.HasText(testCatalog.In("en", "provider_catalog_bundled")) || tester.HasText(testCatalog.In("en", "provider_catalog_updated")) || !tester.HasText(testCatalog.In("en", "provider_catalog_never")) {
		t.Fatalf("bundled data was represented as a network refresh: %q", tester.Texts())
	}
}

func TestCatalogUpdateIsBusyUntilFinished(t *testing.T) {
	s := settings.NewLive()
	p := Page()
	s.SetNativePages([]settings.NativePage{p})
	s.Open(p.Section)
	requests := 0
	s.ProviderActions.RefreshCatalog = func() {
		requests++
		s.SetBusy(settings.BusyCatalog, true)
	}
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		theme.Apply(c, "", theme.Dark)
		settings.Page(c, s, nil, settings.Look{})
	}, 1100, 900, 1, "en", ui.TesterOptions{})
	t.Cleanup(tester.Close)
	tester.Frame()
	label := testCatalog.In("en", "provider_catalog_update")
	button := func() ui.AccessInfo {
		t.Helper()
		b, ok := tester.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("no %q button: %q", label, tester.Texts())
		}
		return b
	}
	press := func() {
		b := button()
		tester.ClickAt(b.Bounds.Center())
		tester.Frame()
	}
	press()
	if b := button(); !b.Busy || !b.Disabled || requests != 1 {
		t.Fatalf("refresh busy=%v, disabled=%v, requests=%d", b.Busy, b.Disabled, requests)
	}
	press()
	if requests != 1 {
		t.Fatalf("busy refresh started %d requests", requests)
	}
	s.SetBusy(settings.BusyCatalog, false)
	tester.Frame()
	if b := button(); b.Busy || b.Disabled {
		t.Fatalf("finished refresh busy=%v, disabled=%v", b.Busy, b.Disabled)
	}
}

func TestCatalogOmitsConversationLimits(t *testing.T) {
	s := settings.New()
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		Page().HeadingActions(c, s)
	}, 1000, 600, 1, "en", ui.TesterOptions{})
	t.Cleanup(tester.Close)
	defer checkProviderSignals(t, tester)
	tester.Frame()
	for _, key := range []string{"settings_compaction_threshold", "teams_concurrency"} {
		if tester.HasText(testCatalog.In("en", key)) {
			t.Fatalf("the model catalog still displays %s", key)
		}
	}
}

func TestChannelCardsFilterAndOpenEditor(t *testing.T) {
	m := For(settings.New())
	m.Channels = []preview.Channel{
		{ID: "one", Name: "Other"},
		{ID: "two", Name: "Sample", Models: []preview.ChannelModel{{ID: "default-model"}, {ID: "model-xyz"}}},
	}
	m.query = "xyz"
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		m.render(c)
	}, 1080, 810, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	for _, key := range []string{"directory_list", "directory_grid"} {
		if _, found := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", key)); found {
			t.Fatal("channel cards should have no view switch")
		}
	}
	count := testCatalog.In("en", "provider_model_count", "count", 2)
	if !tt.HasText(count) || !tt.HasText("default-model") || tt.HasText("model-xyz") {
		t.Fatalf("filtered card should keep its summary: %v", tt.Texts())
	}
	if _, found := tt.AccessByRole(ui.RoleButton, "Sample "+count); found {
		t.Fatal("model count must not expand the card")
	}
	if err := tt.Click("Sample"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !m.provider.open || m.provider.editing != "two" || m.query != "xyz" {
		t.Fatal("card did not edit the filtered channel")
	}
	if _, found := tt.AccessByRole(ui.RoleButton, "Other"); found {
		t.Fatal("grid dropped the model filter")
	}
}

func TestChannelCardsKeepEqualHeightAcrossRows(t *testing.T) {
	state := settings.New()
	m := For(state)
	m.Live = true
	m.Channels = nil
	for _, name := range []string{"First", "Second", "Third", "Fourth", "Fifth", "Sixth"} {
		m.Channels = append(m.Channels, preview.Channel{ID: name, Name: name, API: "responses", Brand: "base", Enabled: true, KeySet: true})
	}
	m.Channels[0].Auth, m.Channels[0].SignedIn = preview.AuthOAuth, true
	m.Channels[3].Brand = "extra"
	usage := map[string]*settings.ChannelUsage{"Sixth": {}}
	m.ProviderActions.Usage = func(_ *ui.Context, _, id string) *settings.ChannelUsage { return usage[id] }
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		Page().Render(c, state)
	}, 1080, 810, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	t.Cleanup(tt.Close)
	count := testCatalog.In("en", "provider_model_count", "count", 0)
	check := func(stage string) float32 {
		t.Helper()
		m.Refresh()
		tt.Frame()
		tt.Frame()
		var top, height float32
		for i, ch := range m.Channels {
			if m.family != "" && ch.Brand != m.family {
				continue
			}
			header, ok := tt.Find(ch.Name)
			footer, found := tt.Find(ch.Name + " " + count)
			if !ok || !found || footer.Y <= header.Y {
				t.Fatalf("%s: missing card content for %s: header=%v footer=%v", stage, ch.Name, header, footer)
			}
			if i >= 3 && header.Y-top != height+16 {
				t.Fatalf("%s: expected %s in the next row after the 16 DIP grid gap, offset = %g, height = %g", stage, ch.Name, header.Y-top, height)
			}
			// Include the 16 DIP padding and 1 DIP border at both edges.
			h := footer.Y + footer.H - header.Y + 34
			if i == 0 {
				top, height = header.Y, h
			} else if h != height {
				t.Fatalf("%s: %s height = %g, first card = %g", stage, ch.Name, h, height)
			}
		}
		t.Logf("%s: height = %g", stage, height)
		return height
	}
	empty := check("no usage")
	if tt.HasText("%") || tt.HasText("7d") || tt.HasText("5h") {
		t.Fatal("empty slots must not display usage")
	}
	m.Channels[0].Quota = &preview.Quota{FiveHour: -1, SevenDay: 0}
	if check("one window") != empty || !tt.HasText("0%") || tt.HasText("5h") {
		t.Fatal("one real window should fit the blank slot")
	}
	m.Channels[0].Quota.FiveHour = 51
	two := check("two windows")
	if two <= empty || !tt.HasText("51%") {
		t.Fatal("the second OAuth window should expand all cards")
	}
	usage["Fourth"] = &settings.ChannelUsage{Lines: []settings.UsageLine{
		{Label: "5h", Value: "43%", Meter: true, Progress: 43},
		{Label: "7d", Value: "78%", Meter: true, Progress: 78},
		{Value: "12 credits"},
	}}
	if check("mixed usage") <= two || !tt.HasText("43%") || !tt.HasText("78%") || !tt.HasText("12 credits") {
		t.Fatal("all cards should grow to fit the longest usage group")
	}
	m.family = "base"
	if check("filtered") != two || tt.HasText("12 credits") {
		t.Fatal("a hidden channel must not determine the visible card height")
	}
	m.family = ""
	clear(usage)
	m.Channels[0].Quota = nil
	if check("cleared") != empty || tt.HasText("%") || tt.HasText("credits") || tt.HasText("7d") {
		t.Fatal("clearing usage should restore a blank slot without stale figures")
	}
}

func TestFilteredProviderModelDisclosure(t *testing.T) {
	m := testController()
	e := &m.provider
	e.add(m)
	v := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		providerEditorDialog(c, m)
	}, 1080, 740, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	t.Cleanup(v.Close)
	v.Frame()
	v.Frame()
	field := func(key string) ui.AccessInfo {
		t.Helper()
		x, ok := v.AccessByRole(ui.RoleTextField, testCatalog.In("en", key))
		if !ok {
			t.Fatalf("missing %s in %q", key, v.Texts())
		}
		return x
	}
	search := field("provider_picker_search")
	v.ClickAt(ui.Point{X: search.Bounds.X + 20, Y: search.Bounds.Y + 12})
	v.Type("chat completions")
	v.Frame()
	if !v.HasText("Qwen") || v.HasText("Claude") || field("provider_picker_search").Bounds.Y != search.Bounds.Y {
		t.Fatalf("protocol filter moved or missed a route: %q", v.Texts())
	}
	ch := preview.Channel{ID: "example", Name: "Example", Models: []preview.ChannelModel{{ID: "first"}, {ID: "second", Name: "Another"}}}
	e.edit(m, &ch)
	m.updateEditor()
	v.Frame()
	filter := field("model_library_query")
	v.ClickAt(filter.Bounds.Center())
	v.Type("second")
	v.Frame()
	if v.HasText("first") || !v.HasText("Another") {
		t.Fatalf("model filter: %q", v.Texts())
	}
	if err := v.Click("Another"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	id, name := field("provider_model_id"), field("settings_name")
	if !e.models[1].open || e.models[0].open || id.Value != "second" || id.Bounds.X >= name.Bounds.X {
		t.Fatalf("wrong row or form placement: %+v %+v", id, name)
	}
	if !v.HasText("Cancel") || !v.HasText("Save") {
		t.Fatal("missing text footer")
	}
	if err := v.Click(testCatalog.In("en", "provider_add_model")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if e.modelQuery != "" || len(e.models) != 3 || !e.models[2].open {
		t.Fatal("new model hidden by filter")
	}
}

func TestProviderDeliveriesKeepCardsAndCurrentSwitchTarget(t *testing.T) {
	s := settings.New()
	m := For(s)
	m.Live = true
	m.Channels = nil
	for _, name := range []string{"One", "Two", "Three", "Four", "Five", "Six"} {
		m.Channels = append(m.Channels, preview.Channel{ID: name, Name: name, Brand: "sample", Enabled: true, KeySet: true})
	}
	var bound uint64
	m.ProviderActions.Usage = func(_ *ui.Context, _, id string) *settings.ChannelUsage {
		if id != "One" {
			return nil
		}
		version := m.Channels[0].Revision
		return &settings.ChannelUsage{Lines: []settings.UsageLine{{Value: "12 credits"}}, Card: func(_ *ui.Context, _ ui.Element) { bound = version }}
	}
	var revision uint64
	m.ProviderActions.Enable = func(_, id string, rev uint64, enabled bool) {
		if id == "One" && !enabled {
			revision = rev
		}
	}
	tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, testCatalog); Page().Render(c, s) }, 1080, 810, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	label := testCatalog.In("en", "provider_enabled") + " One"
	sw, ok := tt.Find(label)
	if !ok {
		t.Fatal("missing switch")
	}
	tt.Press(sw.Center(), 0)
	before := len(tt.Remakes())
	for i := range 6 {
		m.Channels = append([]preview.Channel(nil), m.Channels...)
		m.Channels[0].Revision = uint64(i + 1)
		m.Refresh()
		tt.Frame()
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && r.Made != 0 {
			t.Fatalf("equivalent delivery remounted grid: %+v", r)
		}
	}
	if bound != 6 {
		t.Fatalf("stale hover card version %d", bound)
	}
	m.Channels[1].Name = "Renamed"
	m.Refresh()
	tt.Frame()
	tt.Release(sw.Center())
	tt.Frame()
	if revision != 6 || m.Channels[0].Enabled || !tt.HasText("Renamed") {
		t.Fatalf("revision %d, enabled %t, renamed %t", revision, m.Channels[0].Enabled, tt.HasText("Renamed"))
	}

	if err := tt.Focus(testCatalog.In("en", "provider_list_search")); err != nil {
		t.Fatal(err)
	}
	tt.Type("Ren")
	m.Refresh()
	tt.Frame()
	tt.Type("amed")
	if m.query != "Renamed" || !tt.HasText("Renamed") || tt.HasText("Three") {
		t.Fatalf("search after delivery: %q", m.query)
	}
	m.Channels[1].Name = "Two"
	m.Refresh()
	tt.Frame()
	if tt.HasText("Renamed " + testCatalog.In("en", "provider_model_count", "count", 0)) {
		t.Fatal("stale match after rename")
	}
}

func TestProviderActivityKeepsSwitchMounted(t *testing.T) {
	for _, field := range []string{"values", "quota", "discovering", "models"} {
		t.Run(field, func(t *testing.T) {
			s := settings.New()
			m := For(s)
			m.Live = true
			m.Channels = []preview.Channel{{ID: "test", Name: "Test", Brand: "sample", Enabled: true, KeySet: true}}
			u := &settings.ChannelUsage{Lines: []settings.UsageLine{{Value: "10 credits"}, {Label: "Daily", Value: "45%", Progress: 45, Meter: true}}}
			m.ProviderActions.Usage = func(*ui.Context, string, string) *settings.ChannelUsage { return u }
			var revision uint64
			m.ProviderActions.Enable = func(_, id string, rev uint64, enabled bool) {
				if id == "test" && !enabled {
					revision = rev
				}
			}
			tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, testCatalog); Page().Render(c, s) }, 1080, 810, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			sw, ok := tt.Find(testCatalog.In("en", "provider_enabled") + " Test")
			if !ok {
				t.Fatal("missing switch")
			}
			tt.Press(sw.Center(), 0)
			tt.Frame()
			before := len(tt.Remakes())
			m.Channels = append([]preview.Channel(nil), m.Channels...)
			ch := &m.Channels[0]
			ch.Revision = 24
			switch field {
			case "values":
				u.Lines[0].Value = "2 credits"
				u.Lines[1].Value, u.Lines[1].Progress = "9%", 9
			case "quota":
				u = nil
			case "discovering":
				ch.DiscoveringModels = true
			case "models":
				ch.Models = []preview.ChannelModel{{ID: "new", Name: "New model"}}
			}
			m.Refresh()
			tt.Frame()
			switch field {
			case "values":
				if !tt.HasText("2 credits") || !tt.HasText("9%") {
					t.Fatalf("stale usage: %v", tt.Texts())
				}
				for _, r := range tt.Remakes()[before:] {
					if r.Remade() && r.Made > 0 {
						t.Errorf("numeric change remounted usage: %+v", r)
						break
					}
				}
			case "quota":
				if tt.HasText("45%") {
					t.Fatal("stale usage")
				}
			case "discovering":
				if !tt.HasText(testCatalog.In("en", "provider_discovering_models")) {
					t.Fatalf("stale discovery: %v", tt.Texts())
				}
			case "models":
				if !tt.HasText("New model") {
					t.Fatalf("stale model: %v", tt.Texts())
				}
			}
			tt.Release(sw.Center())
			tt.Frame()
			if revision != 24 || m.Channels[0].Enabled {
				t.Fatalf("lost click on switch, revision %d enabled %t", revision, m.Channels[0].Enabled)
			}
		})
	}
}
