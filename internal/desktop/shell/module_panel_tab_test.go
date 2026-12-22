package shell

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestModulePanelScrollUsesFullViewport(t *testing.T) {
	app, _ := panelLifecycleApp()
	app.OpenConversation(firstPanelChat)
	app.NavOpen = false
	tab := panel.Tab{Kind: "fixture", ID: "scroll"}
	body := panel.ModuleTab{Title: "Scroll", Icon: icons.Tasks, Render: func(c *ui.Context) {
		ui.ButtonBase().Key("viewport").Label("Viewport").Style(style.Width(style.Fill), style.Height(32))
	}}
	app.OpenModulePanelTab(tab, body)
	tt := ui.NewTesterWith(func() { app.View(ui.Current()) }, 1500, 820, opaque)
	t.Cleanup(tt.Close)
	bounds := func() ui.Rect {
		still(tt)
		button, ok := tt.AccessByRole(ui.RoleButton, "Viewport")
		if !ok {
			t.Fatal("missing module body")
		}
		return button.Bounds
	}
	inset := bounds()
	body.OwnsInset = true
	if !app.Panel.UpdateModuleTab(tab, body) {
		t.Fatal("module update failed")
	}
	app.Notify()
	full := bounds()
	if full.X+kit.PanelInset != inset.X || full.W != inset.W+2*kit.PanelInset {
		t.Fatalf("viewport %v should extend past both gutters of %v", full, inset)
	}
}

func TestPreviewsUseFullPanelWidth(t *testing.T) {
	app, project := panelLifecycleApp()
	app.OpenConversation(firstPanelChat)
	app.RevealConversationPanel()
	draw := func(c *ui.Context) {
		ui.ButtonBase().Key("preview-width").Label("Preview width").Style(style.Width(style.Fill), style.Height(32))
	}
	app.Panel.SetArtifactCallbacks(panel.ArtifactCallbacks{Render: func(c *ui.Context, f conversation.File) bool {
		if f.Kind == conversation.ImageFile {
			return false
		}
		draw(c)
		return true
	}})
	tt := ui.NewTesterWith(func() { app.View(ui.Current()) }, 1500, 820, opaque)
	t.Cleanup(tt.Close)
	bounds := func() ui.Rect {
		t.Helper()
		still(tt)
		button, ok := tt.AccessByRole(ui.RoleButton, "Preview width")
		if !ok {
			t.Fatalf("missing preview in %v", app.Panel.Active)
		}
		return button.Bounds
	}
	app.OpenModulePanelTab(panel.Tab{Kind: "fixture", ID: "ordinary"}, panel.ModuleTab{Title: "Ordinary", Icon: icons.Tasks, Render: draw})
	inset := bounds()
	checkFull := func(full ui.Rect) {
		t.Helper()
		if !near(full.X+kit.PanelInset, inset.X) || !near(full.W, inset.W+2*kit.PanelInset) {
			t.Fatalf("preview %v should extend past both gutters of %v", full, inset)
		}
	}
	for _, f := range []conversation.File{
		{ID: "notes", Path: "notes.md", Kind: conversation.MarkdownFile},
		{ID: "html", Path: "review.html", Kind: conversation.CodeFile},
		{ID: "published", Path: "Review", Document: true, Mime: "text/html"},
		{ID: "pdf", Path: "paper.pdf", Kind: conversation.DocumentFile},
	} {
		app.Panel.ShowArtifact(f)
		app.Notify()
		checkFull(bounds())
	}
	bitmap := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 80, 40)))
	defer bitmap.Update(image.NewRGBA(image.Rectangle{}))
	app.Panel.ShowArtifact(conversation.File{ID: "picture", Path: "assets/picture.png", Kind: conversation.ImageFile, State: conversation.PreviewReady,
		Image: &conversation.Image{ID: "picture", Width: 80, Height: 40, Source: bitmap}})
	still(tt)
	img, ok := tt.AccessByRole(ui.RoleButton, "assets/picture.png")
	if !ok || !near(img.Bounds.W, 2*img.Bounds.H) {
		t.Fatalf("expected a full-width 2:1 image, got %v", img.Bounds)
	}
	checkFull(img.Bounds)
	for _, path := range []string{"page.HTM", "report.pdf"} {
		project.ShowFilePreview(path, func(c *ui.Context, _ *fileview.View, _ bool) { draw(c) }, func() {})
		app.Panel.Show(panel.Tab{Kind: panel.Files, ID: path})
		app.Notify()
		checkFull(bounds())
		project.ClearFilePreview(path)
		if app.Panel.ActiveOwnsInset() {
			t.Fatal("the source editor should retain its gutter")
		}
	}
}

func TestModulePanelTabParkedStealCloseAndDrop(t *testing.T) {
	a, _ := panelLifecycleApp()
	tab := panel.Tab{Kind: panel.Kind("module:tasks"), ID: "local/42"}

	closed := 0
	a.OpenConversation(firstPanelChat)
	a.OpenModulePanelTab(tab, panel.ModuleTab{
		Title:   "#42",
		Icon:    icons.Tasks,
		OnClose: func() { closed++ },
	})
	if !a.PanelOpen || !slices.Equal(a.ConversationTabs(firstPanelChat), []panel.Tab{tab}) {
		t.Fatalf("expected module tab open on first chat, open=%v tabs=%v", a.PanelOpen, a.ConversationTabs(firstPanelChat))
	}

	// Switch to second conversation so first conversation's panel parks.
	a.OpenConversation(secondPanelChat)
	a.MountPanel()
	if a.PanelOpen || !a.HasPanelTab(tab) {
		t.Fatalf("expected parked module tab on first chat while second chat is closed, open=%v has=%v", a.PanelOpen, a.HasPanelTab(tab))
	}

	// Re-opening the same module tab on the second conversation steals it from
	// the parked first conversation and folds the first conversation's sole-tab panel.
	a.OpenModulePanelTab(tab, panel.ModuleTab{
		Title:   "#42 moved",
		Icon:    icons.Tasks,
		OnClose: func() { closed++ },
	})
	if closed != 0 {
		t.Fatalf("stealing module tab across panels must not fire OnClose, got %d", closed)
	}
	if len(a.ConversationTabs(firstPanelChat)) != 0 {
		t.Fatalf("expected stolen tab removed from parked first chat, got %v", a.ConversationTabs(firstPanelChat))
	}
	if !a.PanelOpen || !slices.Equal(a.ConversationTabs(secondPanelChat), []panel.Tab{tab}) {
		t.Fatalf("expected module tab active on second chat, open=%v tabs=%v", a.PanelOpen, a.ConversationTabs(secondPanelChat))
	}

	// Park on second chat by switching back to first, then close while parked.
	a.OpenConversation(firstPanelChat)
	a.MountPanel()
	if !a.CloseModulePanelTab(tab) {
		t.Fatal("expected CloseModulePanelTab to close parked tab")
	}
	if closed != 1 || a.HasPanelTab(tab) || a.Panel.IsModuleTab(tab) {
		t.Fatalf("expected parked close to fire OnClose once and purge tab, closed=%d has=%v isModule=%v", closed, a.HasPanelTab(tab), a.Panel.IsModuleTab(tab))
	}
	a.OpenConversation(secondPanelChat)
	a.MountPanel()
	if a.PanelOpen || len(a.Panel.Tabs) != 0 {
		t.Fatalf("expected sole-tab parked panel to fold on close, open=%v tabs=%v", a.PanelOpen, a.Panel.Tabs)
	}

	// DropPanel releases moduleTabs when no other owner holds the tab.
	dropped := 0
	a.OpenModulePanelTab(tab, panel.ModuleTab{
		Title:   "#42 drop",
		Icon:    icons.Tasks,
		OnClose: func() { dropped++ },
	})
	a.OpenConversation(firstPanelChat)
	a.MountPanel()
	a.DropPanel(secondPanelChat)
	if dropped != 1 || a.Panel.IsModuleTab(tab) {
		t.Fatalf("expected DropPanel to invoke OnClose once and release module tab, dropped=%d isModule=%v", dropped, a.Panel.IsModuleTab(tab))
	}
}

func TestPagePanelNotPersistedInPrefs(t *testing.T) {
	a, _ := panelLifecycleApp()
	if a.keepsPanel("page/work") {
		t.Fatal("keepsPanel must reject page/* owners")
	}
	a.panels.mounted = "page/work"
	a.PanelOpen = true
	a.park("page/other", &ConversationPanel{Open: true})
	prefs := a.Prefs()
	if prefs.PanelOf != "" || prefs.PanelOpen {
		t.Fatalf("expected mounted page/* panel excluded from Prefs, got PanelOf=%q PanelOpen=%v", prefs.PanelOf, prefs.PanelOpen)
	}
	if _, saved := prefs.Panels["page/other"]; saved {
		t.Fatalf("expected parked page/* panel excluded from Prefs.Panels, got %+v", prefs.Panels)
	}
}

func TestRenderOverviewLayoutSweepsOpenedLifecycleOnUnmount(t *testing.T) {
	a, _ := panelLifecycleApp()
	a.overviewFits = true
	a.MountPanel()
	var events []bool
	mounted := ui.NewSignal(true)
	o := &composer.Overview{
		Title:      "Contact Card",
		Icon:       icons.Bot,
		CustomBody: func(c *ui.Context, close func()) { ui.Text("Body") },
		Opened:     func(open bool) { events = append(events, open) },
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		kit.SetPreferences(c, kit.Preferences{})
		a.changes = ui.NewSignal(uint64(0))
		a.requests = a.changes
		ui.Show(mounted, func() {
			a.RenderOverviewButton(c, firstPanelChat, o, HeaderButton)
			a.PublishOverview(c, firstPanelChat, o)
			ui.Text("Transcript")
		})
		ui.Show(func() bool { a.Observe(); return a.PanelOpen }, func() { panel.View(c, a.Panel, nil, kit.KeyText) })
	}, 1280, 720, "en")
	tt.Frame()
	if len(events) != 0 || !a.openCurrentOverview() {
		t.Fatal("the panel did not admit the current overview")
	}
	a.Notify()
	tt.Frame()
	if !tt.HasText("Body") || !slices.Equal(events, []bool{true}) {
		t.Fatalf("expected single Opened(true) when docked overview mounts, got %v", events)
	}
	before := a.requests.Peek()
	mounted.Set(false)
	tt.Frame()
	tt.Frame()
	if a.requests.Peek() != before {
		t.Fatal("releasing one publisher requested a full window delivery")
	}
	if tt.HasText("Body") || !tt.HasText(i18n.In("en", "unavailable")) {
		t.Fatalf("a retained tab should report its missing source: %v", tt.Texts())
	}
	if !slices.Equal(events, []bool{true, false}) {
		t.Fatalf("expected sweepOverviews to emit Opened(false) on unmount, got %v", events)
	}
}

func TestCanHostModulePanel(t *testing.T) {
	const route Page = "example.com/studio"
	showDetails := false
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Studio", Icon: icons.FileText},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() WorkspaceSlots {
					var s WorkspaceSlots
					if showDetails {
						s.Details = func(*ui.Context) {}
					}
					return s
				},
			}
		},
	}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.BindWindow(t.Context())
	if !a.CanHostModulePanel() {
		t.Fatal("ConversationPage should host module panel tabs")
	}

	a.Navigate(route)
	a.SyncNativePages()
	a.syncNativeWorkspace()
	if !a.CanHostModulePanel() {
		t.Fatal("native module page without WorkspaceSlots.Details should host module panel tabs")
	}

	showDetails = true
	a.syncNativeWorkspace()
	if a.CanHostModulePanel() {
		t.Fatal("native module page with WorkspaceSlots.Details must not host module panel tabs")
	}

	showDetails = false
	a.Navigate(HostPage)
	if a.CanHostModulePanel() {
		t.Fatal("HostPage must not host module panel tabs")
	}
}

func TestWideNativePanelDefaultsToHalfWorkspaceWidth(t *testing.T) {
	const route Page = "example.com/studio-wide"
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Studio", Icon: icons.FileText},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{
						PreferenceKey:   "studio-wide/panel",
						MinDetailsWidth: 360,
						WideDetails:     true,
						Navigation:      func(*ui.Context) {},
						PanelScope:      func() string { return "session-1" },
					}
				},
			}
		},
	}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.BindWindow(t.Context())
	a.Navigate(route)
	a.SyncNativePages()
	a.syncNativeWorkspace()
	a.OpenModulePanelTab(panel.Tab{Kind: panel.Kind("module:preview"), ID: "img-1"}, panel.ModuleTab{
		Title: "img-1",
		Icon:  icons.FileText,
	})
	if !a.wideNativePanel() {
		t.Fatal("expected wideNativePanel active")
	}
	// On a 1600px window with 240px nav and 56px rail: room = 1304, 50% = 652.
	want := (float32(1600) - RailWidth - NavWidth) / 2
	got := a.clampPluginDetails(a.pluginWorkspacePrefs().Width, 1600, NavWidth)
	if got != want {
		t.Fatalf("expected 50%% default width %v, got %v", want, got)
	}
	// Custom dragged width is preserved.
	a.pluginWorkspacePrefs().Width = 520
	if got := a.clampPluginDetails(a.pluginWorkspacePrefs().Width, 1600, NavWidth); got != 520 {
		t.Fatalf("expected dragged width 520 preserved, got %v", got)
	}
}

func TestScopedNativePanelDefaultWidth(t *testing.T) {
	const route Page = "example.com/bot-scoped"
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "Bot", Icon: icons.FileText},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{
						PreferenceKey:       "bot-scoped/panel",
						MinDetailsWidth:     360,
						DefaultDetailsRatio: 0.35,
						Navigation:          func(*ui.Context) {},
						PanelScope:          func() string { return "bot-1" },
					}
				},
			}
		},
	}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.BindWindow(t.Context())
	a.Navigate(route)
	a.SyncNativePages()
	a.syncNativeWorkspace()
	a.OpenModulePanelTab(panel.Tab{Kind: panel.Kind("tasks_detail"), ID: "task:1"}, panel.ModuleTab{
		Title: "Task #1",
		Icon:  icons.FileText,
	})
	if a.wideNativePanel() {
		t.Fatal("scoped panel without WideDetails must not be wideNativePanel")
	}
	if !a.scopedNativePanelWidth() {
		t.Fatal("expected scopedNativePanelWidth active")
	}
	// On a 1600px window (room = 1304), 35% = 456.4 (NOT 50% = 652).
	want1600 := (float32(1600) - RailWidth - NavWidth) * 0.35
	if got := a.clampPluginDetails(a.pluginWorkspacePrefs().Width, 1600, NavWidth); got != want1600 {
		t.Fatalf("expected 35%% default width %v on 1600px, got %v", want1600, got)
	}
	// Scales proportionally on a wider 2000px window (room = 1704, 35% = 596.4).
	want2000 := (float32(2000) - RailWidth - NavWidth) * 0.35
	if got := a.clampPluginDetails(a.pluginWorkspacePrefs().Width, 2000, NavWidth); got != want2000 {
		t.Fatalf("expected 35%% default width %v on 2000px, got %v", want2000, got)
	}
	// Dragging wider than pluginDetailsMax (480) is allowed and preserved.
	a.pluginWorkspacePrefs().Width = 620
	if got := a.clampPluginDetails(a.pluginWorkspacePrefs().Width, 1600, NavWidth); got != 620 {
		t.Fatalf("expected dragged width 620 preserved, got %v", got)
	}
}

func TestConversationPanelPerTabDefaultWidth(t *testing.T) {
	if PanelWidthRatio != 0.35 {
		t.Fatalf("PanelWidthRatio = %v, want 0.35", PanelWidthRatio)
	}
	a := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})
	if got := a.defaultPanelWidth(1200); got != 420 {
		t.Fatalf("defaultPanelWidth(1200) with no tab = %v, want 420 (35%%)", got)
	}
	a.Panel.OpenModuleTab(panel.Tab{Kind: panel.Kind("custom-ratio"), ID: "1"}, panel.ModuleTab{
		Title:             "Custom Ratio",
		DefaultWidthRatio: 0.45,
	})
	if got := a.defaultPanelWidth(1200); got != 540 {
		t.Fatalf("defaultPanelWidth(1200) with 45%% module tab = %v, want 540", got)
	}
	a.Panel.OpenModuleTab(panel.Tab{Kind: panel.Kind("custom-px"), ID: "2"}, panel.ModuleTab{
		Title:        "Custom Px",
		DefaultWidth: 500,
	})
	if got := a.defaultPanelWidth(1200); got != 500 {
		t.Fatalf("defaultPanelWidth(1200) with 500px module tab = %v, want 500", got)
	}
}

func TestOverviewTabFollowsNativePanelScope(t *testing.T) {
	const route Page = "example.com/contacts"
	scope, body := "contactA", "First body"
	var events []string
	var a *App
	page := NativePage{
		Page: route, Feature: Feature{ID: string(route), Label: "People", Icon: icons.Bot},
		BindWindow: func(WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(c *ui.Context) { ui.Text("Conversation") },
				Slots: func() WorkspaceSlots {
					return WorkspaceSlots{
						DefaultDetailsRatio: 0.35,
						PanelScope:          func() string { return scope },
						Navigation:          func(*ui.Context) {},
						MinNavigationWidth:  252, MinDetailsWidth: 360,
						Header: func(c *ui.Context) {
							key, text := scope, body
							a.RenderOverviewButton(c, key, &composer.Overview{
								Title: "Contact details", Icon: icons.Bot,
								Opened: func(open bool) {
									if open {
										events = append(events, "+"+key)
									} else {
										events = append(events, "-"+key)
									}
								},
								CustomBody: func(c *ui.Context, _ func()) {
									ui.Text(text)
									ui.TextInput(ui.NewSignal("")).Element.Label("Contact notes")
								},
							}, HeaderButton)
						},
					}
				},
			}
		},
	}
	a = NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, page)
	a.BindWindow(t.Context())
	a.Navigate(route)
	tt := uitest.Fast(a.View, 1024, 768, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	settle(tt)
	a.togglePanel()
	a.Notify()
	settle(tt)
	settle(tt)
	if !tt.HasText(body) || a.Panel.Active != overviewTab(a.CapturePanelHost(scope)) || !slices.Equal(events, []string{"+contactA"}) {
		t.Fatalf("initial tab %v, callbacks %v, texts %v", a.Panel.Active, events, tt.Texts())
	}
	if err := tt.Focus("Contact notes"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Draft")
	settle(tt)
	before := a.requests.Peek()
	for range 4 {
		if !a.RevealOverview(scope) {
			t.Fatal("visible overview was not recognized")
		}
		tt.Frame()
	}
	if n := a.requests.Peek() - before; n != 0 {
		t.Fatalf("reselecting a visible overview sent %d window updates", n)
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, "Contact notes"); !ok || !field.Focused || field.Value != "Draft" {
		t.Fatalf("contact notes lost their focus or draft: %+v", field)
	}
	for _, window := range []float32{1280, 1650, 2100} {
		if got := a.clampPluginDetails(a.pluginWorkspacePrefs().Width, window, NavWidth); got != 360 {
			t.Fatalf("contact context width at %v = %v, want 360", window, got)
		}
	}
	if got := a.clampPluginDetails(520, 1650, NavWidth); got != 520 {
		t.Fatalf("manual contact context width = %v, want 520", got)
	}
	scope, body = "contactB", "Second body"
	a.Notify()
	settle(tt)
	settle(tt)
	if a.PanelOpen || tt.HasText("First body") {
		t.Fatal("switched contact kept previous panel")
	}
	a.togglePanel()
	a.Notify()
	settle(tt)
	settle(tt)
	if !tt.HasText(body) || tt.HasText("First body") {
		t.Fatal("wrong contact body")
	}
	scope, body = "contactA", "Updated body"
	a.Notify()
	settle(tt)
	settle(tt)
	if !tt.HasText(body) || tt.HasText("First body") || tt.HasText("Second body") {
		t.Fatalf("stale body in restored panel: %v", tt.Texts())
	}
	a.foldConversationPanel()
	settle(tt)
	if a.PanelOpen || tt.HasText(body) || !a.RevealOverview(scope) {
		t.Fatal("could not reveal the folded overview")
	}
	settle(tt)
	if !a.PanelOpen || !tt.HasText(body) || a.Panel.Active != overviewTab(a.CapturePanelHost(scope)) {
		t.Fatal("reselecting a contact did not restore its folded overview")
	}
	a.CloseWindowBindings()
	if !slices.Equal(events, []string{"+contactA", "-contactA", "+contactB", "-contactB", "+contactA", "-contactA", "+contactA", "-contactA"}) {
		t.Fatalf("unbalanced notifications %v", events)
	}
}

func TestPreviewKeepsRoundedPanelRim(t *testing.T) {
	app, _ := panelLifecycleApp()
	app.OpenConversation(firstPanelChat)
	app.RevealConversationPanel()
	fill := ui.NewSignal(style.Color{})
	app.Panel.SetArtifactCallbacks(panel.ArtifactCallbacks{Render: func(c *ui.Context, _ conversation.File) bool {
		ui.ButtonBase().Key("page").Label("Preview surface").Style(style.Size(style.Fill), style.Background(fill.Get))
		return true
	}})
	app.Panel.ShowArtifact(conversation.File{ID: "page", Path: "page.html", Kind: conversation.CodeFile})
	opts := opaque
	opts.Dark = true
	tt := uitest.New(app.View, 1500, 820, 2, "en", opts)
	t.Cleanup(tt.Close)
	still(tt)
	page, ok := tt.AccessByRole(ui.RoleButton, "Preview surface")
	if !ok {
		t.Fatal("missing preview surface")
	}
	rect := page.Bounds
	box := image.Rect(int(rect.X*2+0.5), int(rect.Y*2+0.5), int((rect.X+rect.W)*2+0.5), int((rect.Y+rect.H)*2+0.5))
	// At 2x the diagonal crosses the default curved rim at pixel 7
	// inside the content box. Pixel 10 is fully inside the preview.
	corners := func(inset int) [4]uint8 {
		im := tt.Image()
		b := box.Inset(inset)
		return [4]uint8{
			im.RGBAAt(b.Min.X, b.Min.Y).R, im.RGBAAt(b.Max.X-1, b.Min.Y).R,
			im.RGBAAt(b.Min.X, b.Max.Y-1).R, im.RGBAAt(b.Max.X-1, b.Max.Y-1).R,
		}
	}
	rim := corners(7)
	fill.Set(style.RGB(255, 255, 255))
	still(tt)
	if got := corners(7); got != rim {
		t.Fatalf("preview painted over the curved rim: %v changed to %v", rim, got)
	}
	if got := corners(10); got != [4]uint8{255, 255, 255, 255} {
		t.Fatalf("unexpected gap inside the preview corners: %v", got)
	}
}
