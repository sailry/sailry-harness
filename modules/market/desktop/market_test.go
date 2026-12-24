package desktop

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMarketPageUsesDesktop(t *testing.T) {
	s := settings.NewLive()
	s.ProviderActions.Hosts = func() []settings.ProviderHost {
		return []settings.ProviderHost{
			{Node: "local", Local: true, Connected: true},
			{Node: "remote", Name: "Build Host", Connected: true},
		}
	}
	s.MarketLoad.Loaded = true
	var installs, details []string
	s.PackageActions = &settings.PackageActions{
		MarketPlugin: func(id string) { installs = append(installs, s.ManagedNode+"/"+id) },
		LoadDetails: func(kind settings.DetailKind, id string, done func(string, string)) {
			if kind != settings.DetailPlugin {
				t.Fatalf("unexpected details kind %v", kind)
			}
			details = append(details, s.ManagedNode+"/"+id)
			done("", "")
		},
	}
	app, page := &shell.App{Settings: s}, Page()
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		id, name := "local-plugin", "Local Plugin"
		if s.ManagedNode == "remote" {
			id, name = "remote-plugin", "Remote Plugin"
		}
		s.MarketPlugins = []preview.Package{{ID: id, Name: name, Source: "market_details_source_official", Installable: true}}
		page.Render(c, app)
	}, 900, 700, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	clickButton(t, tt, "Local Plugin")
	if s.Details == nil || s.Details.ID != "local-plugin" {
		t.Fatal("the local plugin did not open its details")
	}
	if _, found := tt.AccessByRole(ui.RoleMenuButton, testCatalog.In("en", "project_host")); found {
		t.Fatal("market offered executor configuration")
	}
	clickButton(t, tt, testCatalog.In("en", "market_install"))
	if !slices.Equal(details, []string{"/local-plugin"}) || !slices.Equal(installs, []string{"/local-plugin"}) {
		t.Fatalf("market actions reached the wrong scope: details=%q installs=%q", details, installs)
	}
}

func TestMarketPageKeepsRendererStatePerWindow(t *testing.T) {
	page := Page()
	first, second := settings.NewLive(), settings.NewLive()
	first.MarketLoad.Loaded, second.MarketLoad.Loaded = true, true
	second.MarketKind = 1
	window := func(s *settings.State) *ui.Tester {
		app := &shell.App{Settings: s}
		return ui.NewTesterWith(func() {
			c := ui.Current()
			i18n.Bind(c, testCatalog)
			page.Render(c, app)
		}, 900, 700, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	}
	a, b := window(first), window(second)
	t.Cleanup(a.Close)
	t.Cleanup(b.Close)
	a.Frame()
	first.ShowDetails(settings.DetailPlugin, "example")
	b.Frame()
	a.Frame()
	if first.Details == nil || first.Details.ID != "example" {
		t.Fatal("rendering another window's catalog closed the original window's details")
	}
}

func TestLiveSkillMarketShowsNodeSearch(t *testing.T) {
	for _, width := range []int{640, 1200} {
		s := settings.NewLive()
		r := &renderer{}
		var calls []string
		s.PackageActions = &settings.PackageActions{RetryMarket: func() { calls = append(calls, "retry") }}
		s.MarketKind, s.MarketQuery, s.MarketLoad = 1, "pdf", preview.Fetch{Loaded: true}
		// The Node matched both on content the cards do not show, and ranked
		// Zeta first.
		s.MarketSkills = []preview.Skill{{ID: "hub/zeta", Name: "Zeta", Description: "Reads documents", Origin: "Hub"}, {ID: "hub/alpha", Name: "Alpha", Description: "Writes reports", Origin: "Hub"}}
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			i18n.Bind(c, testCatalog)
			r.render(c, s)
		}, float32(width), 1000, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		tt.SetLocale("en")
		tt.Frame()
		zeta, zetaShown := tt.Find("Zeta")
		alpha, alphaShown := tt.Find("Alpha")
		if !zetaShown || !alphaShown || zeta.Y > alpha.Y || zeta.Y == alpha.Y && zeta.X > alpha.X {
			t.Fatalf("%v: the live search was filtered or reordered again: %q", width, tt.Texts())
		}
		more, retry := testCatalog.In("en", "market_load_more"), testCatalog.In("en", "settings_retry")
		if _, exists := tt.AccessByRole(ui.RoleButton, retry); exists {
			t.Fatalf("%v: a search that read every source offers Retry", width)
		}
		// A source failed: its cards stay with Retry.
		s.MarketFailed = true
		s.Refresh()
		tt.Frame()
		if !tt.HasText("Zeta") {
			t.Fatalf("%v: a partial failure hid the cards read", width)
		}
		clickButton(t, tt, retry)
		// Every source failed: the failure, not an empty search, with Retry.
		s.MarketSkills, s.MarketMore = nil, false
		s.Refresh()
		tt.Frame()
		if !tt.HasText(testCatalog.In("en", "skill_catalog_load_failed")) || tt.HasText(testCatalog.In("en", "skills_no_matches")) {
			t.Fatalf("%v: a failed search reads as no matches: %q", width, tt.Texts())
		}
		if _, exists := tt.AccessByRole(ui.RoleButton, more); exists {
			t.Fatalf("%v: a failed search offers Load more", width)
		}
		clickButton(t, tt, retry)
		if !slices.Equal(calls, []string{"retry", "retry"}) {
			t.Fatalf("%v: actions ran %q", width, calls)
		}
		s.MarketFailed = false
		s.Refresh()
		tt.Frame()
		if !tt.HasText(testCatalog.In("en", "skills_no_matches")) {
			t.Fatalf("%v: an empty search does not say so: %q", width, tt.Texts())
		}
		if _, exists := tt.AccessByRole(ui.RoleButton, retry); exists {
			t.Fatalf("%v: an empty search offers Retry", width)
		}
	}
}

func TestSkillMarketKeepsLoadedPicturesAcrossRefresh(t *testing.T) {
	s := settings.NewLive()
	s.MarketKind, s.MarketLoad.Loaded = 1, true
	images := &marketImages{entries: make(map[marketImageKey]*marketImage)}
	catalog := &catalogController{model: s.Model, visible: func() bool { return true }, images: images}
	s.PackageActions = &settings.PackageActions{}
	catalog.bind(s.PackageActions)
	for _, id := range []string{"First", "Second"} {
		s.MarketSkills = append(s.MarketSkills, preview.Skill{ID: id, Name: id, Avatar: id})
		images.entries[marketImageKey{address: id}] = &marketImage{}
	}
	r := &renderer{}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		r.render(c, s)
	}, 900, 600, 1, "en", uitest.Quiet)
	defer tt.Close()
	tt.Frame()
	picture := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(picture.Pix); i += 4 {
		copy(picture.Pix[i:], []byte{255, 0, 255, 255})
	}
	loaded := func(id string) bool {
		t.Helper()
		card, ok := tt.AccessByRole(ui.RoleButton, id)
		if !ok || card.Offscreen {
			t.Fatalf("missing card %s", id)
		}
		pixel := tt.Image().RGBAAt(int(card.Bounds.X)+34, int(card.Bounds.Y)+34)
		return pixel.R > 240 && pixel.B > 240 && pixel.G < 15
	}
	for i, id := range []string{"First", "Second"} {
		if loaded(id) {
			t.Fatalf("unexpected picture before %s arrived", id)
		}
		images.entries[marketImageKey{address: id}].bitmap = ui.NewBitmap(picture)
		s.Refresh()
		for frame := range 3 {
			tt.Frame()
			if i > 0 && !loaded("First") {
				t.Fatalf("first picture disappeared when %s arrived, frame %d", id, frame)
			}
		}
		if !loaded(id) {
			t.Fatalf("missing loaded picture for %s", id)
		}
	}
	uitest.CheckSignals(t, tt)
}

func TestSkillMarketPagesAtScrollEnd(t *testing.T) {
	s := settings.NewLive()
	r := &renderer{}
	s.MarketKind, s.MarketMore, s.MarketLoad = 1, true, preview.Fetch{Loaded: true}
	for i := range 26 {
		id := fmt.Sprintf("Skill %02d", i)
		s.MarketSkills = append(s.MarketSkills, preview.Skill{ID: id, Name: id, Avatar: id})
	}
	pictures := map[string]bool{}
	calls := 0
	s.PackageActions = &settings.PackageActions{MoreMarket: func() {
		calls++
		s.MarketPaging, s.MarketPagingFailed = true, false
		s.SetBusy(settings.BusyMarket, true)
	}}
	s.PackageActions.Image = func(address string) *ui.Bitmap {
		pictures[address] = true
		return nil
	}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		r.render(c, s)
	}, 900, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Advance(time.Second)
	if !pictures["Skill 00"] || pictures["Skill 25"] {
		t.Fatalf("initial picture requests cover the wrong cards: %v", pictures)
	}
	if calls != 0 || r.scroll.MaxY() <= 320 {
		t.Fatalf("near-end load before scrolling: %d requests, scroll %+v", calls, r.scroll)
	}
	more := testCatalog.In("en", "market_load_more")
	if _, exists := tt.AccessByRole(ui.RoleButton, more); exists {
		t.Fatal("skill market still has a Load more button")
	}
	search := testCatalog.In("en", "market_search_skills")
	field, found := tt.AccessByRole(ui.RoleTextField, search)
	if !found || slices.Contains(tt.Texts(), testCatalog.In("en", "market_title")) {
		t.Fatalf("missing search field or repeated market heading: %q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: 450, Y: 400}, 0, 10_000)
	tt.Advance(time.Second)
	if now, ok := tt.AccessByRole(ui.RoleTextField, search); !ok || now.Bounds != field.Bounds || now.Offscreen {
		t.Fatalf("market toolbar scrolled out of position: %+v -> %+v", field, now)
	}
	if !pictures["Skill 25"] {
		t.Fatal("scrolling to the last skill did not request its picture")
	}
	if calls != 1 {
		t.Fatalf("scrolling to the bottom requested %d pages", calls)
	}
	mark := testCatalog.In("en", "activity_running")
	if info, ok := tt.AccessByRole(ui.RoleProgress, mark); !ok || info.Offscreen || info.Bounds.W != 16 || info.Bounds.H != 16 {
		t.Fatalf("no visible list loader: %+v", info)
	}
	s.MarketPaging, s.MarketPagingFailed = false, true
	s.SetBusy(settings.BusyMarket, false)
	s.Refresh()
	tt.Frame()
	tt.Advance(time.Second)
	if calls != 1 || !tt.HasText("Skill 25") {
		t.Fatalf("failed page retried automatically or hid existing cards: %d requests", calls)
	}
	// The shorter idle footer may leave the retry below the current view.
	tt.Scroll(ui.Point{X: 450, Y: 400}, 0, 10_000)
	clickButton(t, tt, testCatalog.In("en", "settings_retry"))
	if calls != 2 {
		t.Fatalf("page retry left %d requests", calls)
	}
	s.MarketPaging, s.MarketMore = false, false
	s.SetBusy(settings.BusyMarket, false)
	s.MarketSkills = append(s.MarketSkills, preview.Skill{ID: "last", Name: "Last skill"})
	s.Refresh()
	tt.Frame()
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleProgress, mark); ok || calls != 2 {
		t.Fatalf("finished list is still loading, %d requests", calls)
	}
}

func TestSkillMarketContinuesAnEmptyPage(t *testing.T) {
	s := settings.NewLive()
	r := &renderer{}
	s.MarketKind, s.MarketMore, s.MarketLoad = 1, true, preview.Fetch{Loaded: true}
	s.PackageActions = &settings.PackageActions{MoreMarket: func() {
		s.MarketPaging = true
		s.SetBusy(settings.BusyMarket, true)
	}}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		r.render(c, s)
	}, 900, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText(testCatalog.In("en", "skills_no_matches")) {
		t.Fatal("the market reported an empty search before the last page")
	}
	if _, ok := tt.AccessByRole(ui.RoleProgress, testCatalog.In("en", "activity_running")); !ok || !s.MarketPaging {
		t.Fatal("an empty page with a continuation did not start loading")
	}
}

func TestThemeMarketHasNoHostLabel(t *testing.T) {
	s := settings.NewLive()
	s.ProviderActions.Hosts = func() []settings.ProviderHost {
		return []settings.ProviderHost{
			{Node: "local", Local: true, Connected: true},
			{Node: "remote", Name: "Build Host"},
		}
	}
	s.ManagedNode = "remote"
	s.Themes = []preview.MarketTheme{{ID: "example", Name: "Example Theme", Light: true}}
	var installed string
	s.PackageActions = &settings.PackageActions{Theme: func(id string) { installed = id }}
	r := &renderer{}
	s.MarketKind, s.MarketLoad = 2, preview.Fetch{Loaded: true}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		r.render(c, s)
	}, 900, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	_, hasSelector := tt.AccessByRole(ui.RoleMenuButton, testCatalog.In("en", "project_host"))
	if !tt.HasText(testCatalog.In("en", "market_search_themes")) || !tt.HasText("Example Theme") || hasSelector || tt.HasText(testCatalog.In("en", "market_local")) {
		t.Fatalf("unexpected theme market controls: %q", tt.Texts())
	}
	clickButton(t, tt, testCatalog.In("en", "market_install"))
	if installed != "example" || s.Details != nil {
		t.Fatalf("theme action installed %q, details: %+v", installed, s.Details)
	}
	clickButton(t, tt, "Example Theme")
	if s.Details == nil || s.Details.ID != "example" {
		t.Fatal("theme card did not open its details")
	}
}

func TestSkillMarketInstalledAndDetails(t *testing.T) {
	s := settings.NewLive()
	r := &renderer{}
	s.MarketKind, s.MarketLoad = 1, preview.Fetch{Loaded: true}
	installs, stars := uint64(1200), uint64(0)
	s.MarketSkills = []preview.Skill{{ID: "a", Name: "Available"}, {ID: "b", Name: "Local", Installs: &installs, Stars: &stars}}
	s.SkillList = []preview.Skill{{ID: "b", Name: "Local"}}
	var installed string
	s.PackageActions = &settings.PackageActions{
		MarketSkill: func(id string) { installed = id },
		LoadDetails: func(kind settings.DetailKind, id string, done func(string, string)) { done("", "") },
	}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		ui.DynamicOn(func() bool { settings.Title(c, s); return s.Details != nil }, func(details bool) {
			if details {
				settings.DetailsPanel(c, s)
			} else {
				r.render(c, s)
			}
		})
	}, 1040, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	clickButton(t, tt, testCatalog.In("en", "market_install"))
	if installed != "a" || s.Details != nil {
		t.Fatalf("skill action installed %q, details: %+v", installed, s.Details)
	}
	clickButton(t, tt, testCatalog.In("en", "market_installed_only"))
	var pages int
	s.MarketMore = true
	s.PackageActions.MoreMarket = func() { pages++ }
	s.Refresh()
	tt.Frame()
	tt.Advance(time.Second)
	if pages != 0 {
		t.Fatalf("installed filter fetched %d catalog pages without interaction", pages)
	}
	clickButton(t, tt, testCatalog.In("en", "market_load_more"))
	if pages != 1 {
		t.Fatal("installed filter did not page on request")
	}
	tt.Frame()
	if tt.HasText("Available") || !tt.HasText("Local") || tt.HasText("1.2K") {
		t.Fatalf("installed skill filter: %q", tt.Texts())
	}
	clickButton(t, tt, "Local")
	tt.Frame()
	if !tt.HasText("1.2K") || !tt.HasText("0") || !tt.HasText("Stars") {
		t.Fatalf("missing skill statistics in details: %q", tt.Texts())
	}
}

func TestMarketCatalogChangesWakeWindow(t *testing.T) {
	s := settings.NewLive()
	s.MarketLoad.Loaded = true
	var queries []string
	owner := &settings.PackageCatalogNode{
		Context: t.Context(), Run: func(work func()) bool { work(); return true },
		Locale: func() string { return "en" }, Revision: func() uint64 { return 1 },
		SearchSkills: func(_ context.Context, q protocol.CommandSearchSkillCatalogPayload) (protocol.PluginSkillcatalogPage, error) {
			queries = append(queries, q.SourceID+":"+q.Query)
			return protocol.PluginSkillcatalogPage{Entries: []protocol.PluginSkillcatalogEntry{{ID: "reader", Name: "Reader " + q.Query}}}, nil
		},
		RememberSkills: func([]protocol.PluginSkillcatalogEntry) {}, ProjectSkills: func([]viewmodel.Skill) {},
	}
	s.PackageActions = &settings.PackageActions{Catalog: &settings.PackageCatalogService{
		Node:    func() *settings.PackageCatalogNode { return owner },
		Enqueue: func(apply func(*ui.Context)) { apply(ui.Current()) },
	}}
	sync := bindCatalog(&shell.App{Settings: s}, func() bool { return true })
	r := &renderer{notify: sync}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.BindAssembly(c, testCatalog)
		r.render(c, s)
	}, 1200, 660, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	defer uitest.CheckSignals(t, tt)
	s.ShowDetails(settings.DetailPlugin, "old")
	tt.Frame()
	skills, ok := tt.AccessByRole(ui.RoleRadio, testCatalog.In("en", "market_skills"))
	if !ok {
		t.Fatal("missing skills tab")
	}
	tt.ClickAt(skills.Bounds.Center())
	tt.Frame()
	if s.Details != nil || !slices.Equal(queries, []string{"skills_sh:"}) {
		t.Fatalf("skill catalog retained details or missed navigation: %+v %q", s.Details, queries)
	}
	tt.Key(0, ui.KeySlash)
	tt.Frame()
	tt.Type("pdf")
	tt.Frame()
	if queries[len(queries)-1] != "skills_sh:pdf" || !tt.HasText("Reader pdf") {
		t.Fatalf("window missed the skill query: %q, %q", queries, tt.Texts())
	}
	count := len(queries)
	for range 8 {
		sync()
		s.Refresh()
		tt.Frame()
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, testCatalog.In("en", "market_search_skills"))
	if len(queries) != count || !ok || !field.Focused || field.Value != "pdf" {
		t.Fatalf("refresh disrupted search: %q, %+v", queries, field)
	}
	source, ok := tt.AccessByRole(ui.RoleMenuButton, testCatalog.In("en", "market_details_source"))
	if !ok {
		t.Fatal("missing skill catalog source")
	}
	tt.ClickAt(source.Bounds.Center())
	tt.Frame()
	var choice ui.AccessInfo
	for _, item := range tt.AccessAll() {
		if item.Name == "SkillHub" && (item.Role == ui.RoleMenuItem || item.Role == ui.RoleMenuItemCheckBox || item.Role == ui.RoleMenuItemRadio) {
			choice = item
		}
	}
	if choice.Bounds.W == 0 || choice.Disabled {
		t.Fatal("SkillHub is missing from the source menu")
	}
	tt.ClickAt(choice.Bounds.Center())
	tt.Frame()
	if !slices.Equal(queries[count:], []string{"skillhub:pdf"}) {
		t.Fatalf("source change did not query the new catalog: %q", queries)
	}
}

func TestMarketSearchShortcut(t *testing.T) {
	s := settings.New()
	r := &renderer{}
	s.MarketLoad = preview.Fetch{Loaded: true}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.BindAssembly(c, testCatalog)
		r.render(c, s)
	}, 1200, 660, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	defer uitest.CheckSignals(t, tt)
	tt.SetDark(true)
	if !tt.HasText("/") {
		t.Fatal("empty market search has no shortcut hint")
	}
	tt.Key(0, ui.KeySlash)
	tt.Frame()
	tt.Type("ji")
	s.Refresh()
	tt.Frame()
	tt.Type("ra")
	tt.Frame()
	if s.MarketQuery != "jira" {
		t.Fatalf("search shortcut did not focus the query: %q", s.MarketQuery)
	}
}

func TestPreviewSkillMarketFiltersLocally(t *testing.T) {
	s := settings.New()
	r := &renderer{}
	s.MarketKind, s.MarketQuery, s.MarketLoad = 1, "pdf", preview.Fetch{Loaded: true}
	s.MarketSkills = []preview.Skill{{ID: "a", Name: "PDF tools", Origin: "skills.sh/hub"}, {ID: "b", Name: "Zeta", Description: "Reads documents", Origin: "skills.sh/hub"}}
	s.MarketMore, s.MarketFailed = true, true
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		r.render(c, s)
	}, 900, 1000, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("PDF tools") || tt.HasText("Zeta") {
		t.Fatalf("the preview's market does not filter its own cards: %q", tt.Texts())
	}
	for _, name := range []string{testCatalog.In("en", "market_load_more"), testCatalog.In("en", "settings_retry")} {
		if _, exists := tt.AccessByRole(ui.RoleButton, name); exists {
			t.Fatalf("the preview offers %q", name)
		}
	}
}

func TestMarketBannerAboveToolbar(t *testing.T) {
	s := settings.New()
	s.MarketLoad = preview.Fetch{Loaded: true}
	r := &renderer{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		r.render(c, s)
	}, 1540, 780, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	title, found := tt.Find(testCatalog.In("en", "market_discover_plugins"))
	search := testCatalog.In("en", "market_search_plugins")
	field, ok := tt.AccessByRole(ui.RoleTextField, search)
	if !found || !ok || title.Y+title.H >= field.Bounds.Y {
		t.Fatalf("expected banner above search: %v, %v", title, field.Bounds)
	}
	if width := ui.Untrack(r.availableWidth); width < 4*marketCardWidth+3*marketGap {
		t.Fatalf("no room for four cards on a wide screen: %v", width)
	}
	s.MarketQuery = "jira"
	s.Refresh()
	tt.Frame()
	if after, ok := tt.AccessByRole(ui.RoleTextField, search); !ok || after.Bounds.Y != field.Bounds.Y {
		t.Fatalf("typing moved search: %v -> %v", field.Bounds, after.Bounds)
	}
}

func TestMarketToolbarAlignment(t *testing.T) {
	for _, width := range []int{380, 640, 940, 1250} {
		s := settings.New()
		r := &renderer{}
		s.MarketKind, s.MarketLoad = 1, preview.Fetch{Loaded: true}
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			i18n.Bind(c, testCatalog)
			r.render(c, s)
		}, float32(width), 480, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		tt.SetLocale("zh-CN")
		for _, q := range []string{"", "pdf"} {
			s.MarketQuery = q
			s.Refresh()
			tt.Frame()
			tt.Frame()
			label := func(key string) string { return testCatalog.In("zh-CN", key) }
			search, found := tt.AccessByRole(ui.RoleTextField, label("market_search_skills"))
			source, ok := tt.AccessByRole(ui.RoleMenuButton, label("market_details_source"))
			// SearchField exposes its inner editor. Taller fallback fonts
			// stretch both controls beyond the default minimum.
			offset := search.Bounds.Y + search.Bounds.H/2 - (source.Bounds.Y + source.Bounds.H/2)
			if !found || !ok || offset < -0.5 || offset > 0.5 || source.Bounds.H != max(32, search.Bounds.H) {
				t.Fatalf("width %d, query %q: search=%+v source=%+v", width, q, search.Bounds, source.Bounds)
			}
		}
	}
}

func TestSkillMarketSourceSelector(t *testing.T) {
	s := settings.New()
	r := &renderer{}
	s.MarketKind, s.MarketLoad = 0, preview.Fetch{Loaded: true}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		r.render(c, s)
	}, 640, 1000, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	label := func(key string) string { return testCatalog.In("en", key) }
	// Single-source plugins tab hides the source selector.
	if _, ok := tt.AccessByRole(ui.RoleMenuButton, label("market_details_source")); ok {
		t.Fatal("single-source plugins tab should hide the source selector")
	}

	// English defaults to skills.sh.
	s.MarketKind = 1
	s.Refresh()
	tt.Frame()
	if !tt.HasText("changelog") || tt.HasText("pr-describe") {
		t.Fatalf("english default skill source should show skills.sh catalog: %q", tt.Texts())
	}

	// Chinese defaults to SkillHub when the user has not manually picked a source.
	tt.SetLocale("zh-CN")
	tt.Frame()
	if !tt.HasText("pr-describe") || tt.HasText("changelog") {
		t.Fatalf("chinese default skill source should show SkillHub catalog: %q", tt.Texts())
	}

	// Switch back to English and verify manual selection between the 2 configured skill sources.
	tt.SetLocale("en")
	tt.Frame()
	search, found := tt.AccessByRole(ui.RoleTextField, label("market_search_skills"))
	if !found {
		t.Fatal("no search field in the skills market")
	}
	for _, want := range []struct {
		name   string
		shown  string
		hidden string
	}{
		{"SkillHub", "pr-describe", "changelog"},
		{"skills.sh", "changelog", "pr-describe"},
	} {
		source, ok := tt.AccessByRole(ui.RoleMenuButton, label("market_details_source"))
		if !ok {
			t.Fatal("no source selector in the skills market")
		}
		if search.Bounds.X+search.Bounds.W > source.Bounds.X ||
			search.Bounds.Y+search.Bounds.H <= source.Bounds.Y || int(source.Bounds.X+source.Bounds.W) > 640 {
			t.Fatalf("source selector is not beside the search field: search=%+v source=%+v", search.Bounds, source.Bounds)
		}
		tt.ClickAt(ui.Point{X: source.Bounds.X + source.Bounds.W/2, Y: source.Bounds.Y + source.Bounds.H/2})
		tt.Frame()
		tt.Advance(time.Second)
		var names []string
		var choice ui.AccessInfo
		for _, control := range tt.AccessAll() {
			switch control.Role {
			case ui.RoleMenuItem, ui.RoleMenuItemRadio, ui.RoleMenuItemCheckBox:
				names = append(names, control.Name)
				if control.Name == want.name {
					choice = control
				}
			}
		}
		if !slices.Equal(names, []string{"SkillHub", "skills.sh"}) {
			t.Fatalf("skill source choices: %q", names)
		}
		tt.ClickAt(ui.Point{X: choice.Bounds.X + choice.Bounds.W/2, Y: choice.Bounds.Y + choice.Bounds.H/2})
		tt.Frame()
		tt.Advance(time.Second)
		if !tt.HasText(want.shown) || tt.HasText(want.hidden) {
			t.Fatalf("source %q did not filter skills: %q", want.name, tt.Texts())
		}
	}
}

func TestMarketBotsTabAndDetails(t *testing.T) {
	s := settings.NewLive()
	s.MarketKind, s.MarketLoad = 3, preview.Fetch{Loaded: true}
	var added []string
	s.PackageActions = &settings.PackageActions{
		MarketBot: func(id string, dup bool) { added = append(added, fmt.Sprintf("%s:%v", id, dup)) },
		LoadDetails: func(kind settings.DetailKind, id string, done func(string, string)) {
			if kind != settings.DetailBot {
				t.Fatalf("expected DetailBot, got %v", kind)
			}
			done("", "")
		},
	}
	s.MarketBots = []preview.MarketBot{
		{
			ID:           "code-reviewer",
			Version:      "1.0.0",
			Category:     "review",
			Avatar:       "ow-dog-husky",
			Name:         "Code Reviewer",
			Description:  "Evidence-driven code review.",
			Instructions: "Review diffs carefully.",
			ReadOnly:     true,
			Skills:       []preview.MarketBotSkill{{ID: "evidence-review", Name: "Evidence Review", Description: "Severity-ranked findings."}},
		},
		{
			ID:          "fullstack-engineer",
			Version:     "1.0.0",
			Category:    "development",
			Avatar:      "ow-fox-orange",
			Name:        "Full-Stack Engineer",
			Description: "Ship maintainable features.",
		},
	}
	r := &renderer{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		ui.DynamicOn(func() bool { settings.Title(c, s); return s.Details != nil }, func(details bool) {
			if details {
				settings.DetailsPanel(c, s)
			} else {
				r.render(c, s)
			}
		})
	}, 960, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()

	if !tt.HasText("Code Reviewer") || !tt.HasText("Full-Stack Engineer") || tt.HasText("code-reviewer") {
		t.Fatalf("Bots tab missing expected cards: %q", tt.Texts())
	}
	// Filter by review category.
	openCategory(t, tt, "en")
	pickCategory(t, tt, testCatalog.In("en", "market_bot_category_review"))
	if !tt.HasText("Code Reviewer") || tt.HasText("Full-Stack Engineer") {
		t.Fatalf("category filter did not narrow Bot cards: %q", tt.Texts())
	}
	// Open Bot details and add Bot.
	clickButton(t, tt, "Code Reviewer")
	if s.Details == nil || s.Details.Kind != settings.DetailBot || s.Details.ID != "code-reviewer" {
		t.Fatalf("expected DetailBot open for code-reviewer, got %+v", s.Details)
	}
	tt.Frame()
	if !tt.HasText("code-reviewer") || !tt.HasText("Evidence Review") || !tt.HasText("Review diffs carefully.") {
		t.Fatalf("DetailBot missing prompt or private skills: %q", tt.Texts())
	}
	clickButton(t, tt, testCatalog.In("en", "market_bot_add"))
	if !slices.Equal(added, []string{"code-reviewer:false"}) {
		t.Fatalf("unexpected bot add calls: %v", added)
	}
}

func TestMarketDynamicCategoriesForBotsAndPlugins(t *testing.T) {
	// Bots: custom categories extracted directly from list, absent legacy categories hidden.
	sb := settings.NewLive()
	sb.MarketKind, sb.MarketLoad = 3, preview.Fetch{Loaded: true}
	sb.MarketBots = []preview.MarketBot{
		{ID: "copy-bot", Version: "1.0.0", Category: "writing", CategoryLabel: "写作", Name: "Copy Bot", Description: "Writes articles."},
		{ID: "office-bot", Version: "1.0.0", Category: "office", Name: "Office Bot", Description: "Slides and sheets."},
	}
	rb := &renderer{}
	tb := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		rb.render(c, sb)
	}, 960, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tb.Close)
	tb.SetLocale("zh-CN")
	tb.Frame()
	openCategory(t, tb, "zh-CN")

	if !tb.HasText("写作") || !tb.HasText("Office") {
		t.Fatalf("expected dynamically extracted bot categories, got: %q", tb.Texts())
	}
	if tb.HasText(testCatalog.In("zh-CN", "market_bot_category_automation")) {
		t.Fatalf("unexpected hardcoded absent bot category shown: %q", tb.Texts())
	}
	pickCategory(t, tb, "写作")
	if !tb.HasText("Copy Bot") || tb.HasText("Office Bot") {
		t.Fatalf("custom bot category filter failed: %q", tb.Texts())
	}

	// Plugins: custom categories extracted directly from list, absent legacy categories hidden.
	sp := settings.NewLive()
	sp.MarketKind, sp.MarketLoad = 0, preview.Fetch{Loaded: true}
	sp.MarketPlugins = []preview.Package{
		{ID: "writer-kit", Name: "Writer Kit", Description: "Writing tools", Category: "market_category_writing", CategoryLabel: "写作", Source: "market_details_source_official", Installable: true},
		{ID: "growth-kit", Name: "Growth Kit", Description: "Marketing tools", Category: "market_category_marketing", Source: "market_details_source_official", Installable: true},
	}
	rp := &renderer{}
	tp := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		rp.render(c, sp)
	}, 960, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tp.Close)
	tp.SetLocale("en")
	tp.Frame()
	openCategory(t, tp, "en")

	if !tp.HasText("写作") || !tp.HasText("Marketing") {
		t.Fatalf("expected dynamically extracted plugin categories, got: %q", tp.Texts())
	}
	if tp.HasText(testCatalog.In("en", "market_category_entertainment")) {
		t.Fatalf("unexpected hardcoded absent plugin category shown: %q", tp.Texts())
	}
	pickCategory(t, tp, "Marketing")
	if !tp.HasText("Growth Kit") || tp.HasText("Writer Kit") {
		t.Fatalf("custom plugin category filter failed: %q", tp.Texts())
	}
}

func openCategory(t *testing.T, tt *ui.Tester, locale string) {
	t.Helper()
	b, ok := tt.AccessByRole(ui.RoleMenuButton, testCatalog.In(locale, "market_categories"))
	if !ok {
		t.Fatalf("no category selector: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
	tt.Frame()
	tt.Advance(time.Second)
}

func pickCategory(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	for _, item := range tt.AccessAll() {
		switch item.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemRadio, ui.RoleMenuItemCheckBox:
			if item.Name == label {
				tt.ClickAt(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
				tt.Frame()
				tt.Advance(time.Second)
				return
			}
		}
	}
	t.Fatalf("no category %q in %q", label, tt.Texts())
}

func clickButton(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	b, found := tt.AccessByRole(ui.RoleButton, name)
	if !found || b.Disabled {
		t.Fatalf("no enabled %q button: %q", name, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
	tt.Frame()
}

func TestThemePreviewImageFetchLimitsAndRetry(t *testing.T) {
	// Build a noisy 800x500 PNG exceeding marketImageBytes (512 KB) to match real theme previews.
	img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
	var seed uint32 = 0x12345678
	for i := 0; i < len(img.Pix); i += 4 {
		seed = seed*1664525 + 1013904223
		img.Pix[i] = byte(seed >> 24)
		img.Pix[i+1] = byte(seed >> 16)
		img.Pix[i+2] = byte(seed >> 8)
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= marketImageBytes {
		t.Fatalf("fixture PNG too small: %d bytes <= %d", buf.Len(), marketImageBytes)
	}
	var gotHeader string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Theme-Token")
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	images := &marketImages{
		entries:     map[marketImageKey]*marketImage{},
		slots:       make(chan struct{}, 2),
		client:      srv.Client(),
		themeClient: srv.Client(),
	}
	if bmp, err := images.fetchWith(context.Background(), srv.URL+"/preview.png", false, nil); err == nil || bmp != nil {
		t.Fatalf("skill avatar fetch accepted >512KB image: bmp=%v err=%v", bmp, err)
	}
	hdrFn := func(context.Context) (http.Header, error) {
		return http.Header{"X-Theme-Token": {"secret-token"}}, nil
	}
	bmp, err := images.fetchWith(context.Background(), srv.URL+"/preview.png", true, hdrFn)
	if err != nil || bmp == nil {
		t.Fatalf("theme preview fetch failed: bmp=%v err=%v", bmp, err)
	}
	if gotHeader != "secret-token" {
		t.Fatalf("theme preview did not forward custom header: %q", gotHeader)
	}
	w, h := bmp.Size()
	if w != themeImageEdge || h <= marketImageEdge {
		t.Fatalf("theme preview decoded size = %dx%d, want %dx* (>%d)", w, h, themeImageEdge, marketImageEdge)
	}

	okKey := marketImageKey{address: "ok", sourceID: "custom", isTheme: true}
	failKey := marketImageKey{address: "failed", sourceID: "custom", isTheme: true}
	images.entries[okKey] = &marketImage{bitmap: bmp}
	images.entries[failKey] = &marketImage{failedAt: time.Now()}
	images.clearFailed()
	if _, exists := images.entries[failKey]; exists {
		t.Fatal("clearFailed did not remove failed entry")
	}
	if _, exists := images.entries[okKey]; !exists {
		t.Fatal("clearFailed evicted loaded bitmap")
	}

	// Verify marketThemeCard requests preview via ThemeImage for uninstalled themes.
	s := settings.NewLive()
	s.MarketKind, s.MarketLoad = 2, preview.Fetch{Loaded: true}
	s.Themes = []viewmodel.MarketTheme{{
		ID: "great-sage", Name: "Great Sage", Description: "Ink landscapes", SourceID: "custom",
		Light: true, Dark: true, LightPreviewURL: "https://example.test/great-sage/light.png",
	}}
	var requested []string
	var requestedSource string
	s.PackageActions = &settings.PackageActions{
		ThemeImage: func(address, sourceID string) *ui.Bitmap {
			requested = append(requested, address)
			requestedSource = sourceID
			return bmp
		},
	}
	r := &renderer{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		r.render(c, s)
	}, 960, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	if len(requested) == 0 || requested[0] != "https://example.test/great-sage/light.png" || requestedSource != "custom" {
		t.Fatalf("marketThemeCard did not request ThemeImage with sourceID: urls=%v source=%q", requested, requestedSource)
	}
}
