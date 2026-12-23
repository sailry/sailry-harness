package shell

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Only the mounted root owns these signals. The durable models in App may
// outlive the native context (for instance, on a locale change).
type windowUI struct {
	context           *ui.Context
	requests, changes *ui.Signal[uint64]
	prompt            *ui.Signal[*closing]
	geometry          *ui.Memo[frame]
	columnRevision    *ui.Signal[uint64]
	shortcutHints     *ui.Signal[uint64]
	panelOverview     *overviewMount
	surface           func(ui.Element) ui.Element
	deadline          time.Time
	cancelWake        func()
	presentPending    bool
	afterPresent      []func()
	presented         []func()
	sessions          map[*conversationMount]struct{}
	projecting        *conversationMount
}

// Observe subscribes a local presentation key to ordinary model changes.
func (a *App) Observe() {
	if a.changes != nil {
		a.changes.Get()
	}
}

// Notify is the UI-thread entry point. Workers post through the window owner.
func (a *App) Notify() {
	if r := a.requests; r != nil {
		r.Set(r.Peek() + 1)
	}
}

// AfterPresentation runs once, after visibility changes from the next
// layout have reached their subscribers. A plain Post can precede layout.
// On detach no more readers can arrive, so finish retirements immediately.
func (a *App) AfterPresentation(fn func()) {
	if a.context == nil {
		fn()
		return
	}
	if len(a.afterPresent) == 0 {
		a.context.Root().Repaint()
	}
	a.afterPresent = append(a.afterPresent, fn)
}

func (a *App) action(run func()) func() {
	if run == nil {
		return nil
	}
	return func() { run(); a.Notify() }
}

// WakeAfter keeps the earliest pending deadline. Each active model renews
// its own deadline on the resulting sync, even if another timer won.
func (a *App) WakeAfter(c *ui.Context, delay time.Duration) {
	if c != a.context || c == nil {
		return
	}
	when := c.Now().Add(delay)
	if a.cancelWake != nil {
		if !when.Before(a.deadline) {
			return
		}
		a.cancelWake()
	}
	a.deadline = when
	r := a.requests
	a.cancelWake = c.After(delay, func() {
		if a.requests == r && a.deadline == when {
			a.cancelWake = nil
			a.Notify()
		}
	})
}

func (a *App) View(c *ui.Context) {
	i18n.BindAssembly(c, a.translations)
	requests := ui.NewSignal(uint64(0))
	a.windowUI = windowUI{context: c, requests: requests, changes: ui.NewSignal(uint64(0)), sessions: make(map[*conversationMount]struct{})}
	ui.OnCleanup(func() {
		if a.requests != requests {
			return
		}
		if a.cancelWake != nil {
			a.cancelWake()
		}
		presented, pending := a.presented, a.afterPresent
		a.windowUI = windowUI{}
		for _, finish := range presented {
			finish()
		}
		for _, finish := range pending {
			finish()
		}
	})
	if a.Hooks.MountWindow != nil {
		a.Hooks.MountWindow(c)
	}
	diff := ui.NewSignal(a.DiffSplit)
	kit.BindDiffSplit(c, diff)
	share := ui.NewSignal(panel.ClampListShare(a.ListShare))
	panel.BindListShare(c, share)
	// Capture the host appearance before applying the user's override.
	systemDark := ui.Untrack(c.Theme).Dark
	// These signals belong to the root, not to an individual sync pass.
	kit.SetPreferences(c, a.windowPreferences())
	kit.SetDemo(c, a.DemoOn())
	// Register with the window owner. A Watch disposes its previous apply
	// before syncing the next snapshot, even for the same page and draft.
	a.modelSelections.BeginFrame(c, string(a.Page), a.FocusedConversation(), a.ModelPickerHooks)
	// An unchanged projection has no AfterFrame. Let MyGo decide whether
	// to paint, then finish the same delivery once, even on a clean frame.
	// Posting from the frame clock keeps cleanup behind layout and avoids
	// waking a trimmed renderer just to run the controller's bookkeeping.
	finish := func() {
		if !a.presentPending {
			return
		}
		a.presentPending = false
		a.modelSelections.FinishFrame()
		a.Messages.FinishFrame()
		if a.Hooks.AfterFrame != nil {
			a.underneath(a.Hooks.AfterFrame)
		}
	}
	settle := ui.OnFrame(func(ui.Frame) bool {
		if a.presentPending {
			version := requests.Peek()
			c.Post(func() {
				if a.requests == requests && requests.Peek() == version {
					finish()
				}
			})
		}
		return false
	})
	settle.Stop()
	ui.Watch(share.Get, func(v, _ float32) { a.ListShare = v })
	ui.Watch(diff.Get, func(v, _ bool) { a.DiffSplit = v })
	ui.Watch(requests.Get, func(n, _ uint64) {
		if n != 0 {
			diff.Set(a.DiffSplit)
			share.Set(panel.ClampListShare(a.ListShare))
		}
		// Initial controller delivery publishes signals just like later ones.
		a.syncWindow(c)
		if n == 0 {
			return
		}
		a.changes.Set(n)
		if a.Hooks.AfterFrame != nil {
			settle.Start()
		}
	})
	type appearance struct {
		pkg, scheme string
		mode        theme.Mode
	}
	ui.Watch(func() appearance { a.Observe(); return appearance{a.Theme, a.ColorScheme, a.Mode} }, func(v, _ appearance) {
		theme.ApplyWithScheme(c, v.pkg, v.scheme, v.mode)
	})
	a.shortcuts(c)
	a.bindLayout(c)
	vibrancy := c.Vibrancy()
	vibrant := func() bool {
		a.Observe()
		return vibrancy.Get() && (a.Mode == theme.System || theme.IsDark(c, a.Mode) == systemDark)
	}
	c.Root().Style(s.Background(func() s.Color {
		band := theme.Of(c).TitleBar
		if vibrant() {
			return band.Alpha(a.Surfaces.Sidebar)
		}
		return band
	}))
	root := ui.Column().Key("frame").Style(s.Size(s.Fill))
	// Art gets its own paint layer, independent of the lifetime of editors.
	root.Children(func() {
		background := ui.NewMemo(func() theme.CustomBackground { a.Observe(); return a.CustomBackground })
		backdrop := ui.NewMemoFunc(func() func(*ui.Painter, ui.Rect) {
			if draw := kit.CustomBackdrop(c, background.Get()); draw != nil {
				return draw
			}
			return kit.Backdrop(c, "background.window")
		}, nil)
		ui.Dynamic(func() {
			if draw := backdrop.Get(); draw != nil {
				ui.Box().Key("art").Style(s.Position(s.Absolute), s.Size(s.Fill)).PassThrough(true).Draw(draw)
			}
		})
		a.surface = kit.WorkspaceSurface(c, func() (s.Color, bool, float32) {
			fill, art := theme.Of(c).Sidebar, backdrop.Get() != nil
			if vibrant() || art {
				fill = fill.Alpha(a.Surfaces.Main)
			}
			return fill, art, a.Surfaces.Blur * theme.PaneBlurMax
		})
		f := a.geometry.Peek()
		a.header(c, f)
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			a.rail(c, f.rail)
			gap := func() float32 { return a.layout().gap }
			ui.Row().Key("panel").Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch), s.PaddingRight(gap), s.PaddingBottom(gap)).Children(func() {
				a.nav(c)
				ui.DynamicOn(a.route, func(route pageRoute) { a.mountPage(c, route) })
				a.details(c)
				ui.DynamicOn(func() paneSource { return a.paneSource(a.panes.enlargedFrame) }, func(paneSource) { a.enlargedPane(c) })
			})
		})
	})
	a.overlays(c)
	ui.DynamicOn(func() bool { a.Observe(); return a.workspaceOverlay.show != nil }, func(open bool) {
		if open {
			a.renderWorkspaceOverlay(c)
		}
	})
	if a.Hooks.PluginOverlays != nil {
		a.Hooks.PluginOverlays(c)
	}
	a.Settings.FloatingDialogs(c)
	kit.ToastHost(c)
	ui.AfterFrame(func() {
		if a.requests != requests {
			return
		}
		if len(a.afterPresent) > 0 {
			post := len(a.presented) == 0
			a.presented = append(a.presented, a.afterPresent...)
			a.afterPresent = nil
			if post {
				c.Post(func() {
					if a.requests != requests {
						return
					}
					callbacks := a.presented
					a.presented = nil
					for _, fn := range callbacks {
						fn()
					}
				})
			}
		}
		a.updateFileSaveMenu(c)
		finish()
	})
}

// A split tree is replaced by structural edits, not focus or divider moves.
// In particular neither streamed content nor the snapshot pointer is a key.
type pageRoute struct {
	page               Page
	plugin, host, node string
	resource           ResourceTarget
	project            *panel.Project
	overview           *ProjectOverview
	messages           *conversation.State
	tree               *panes.Node
	active, enlarged   panes.Target
	available          bool
}

func (a *App) route() pageRoute {
	a.Observe()
	k := pageRoute{page: a.Page}
	switch a.Page {
	case ConversationPage:
		k.messages, k.tree = a.Messages, a.panes.Displayed()
		if k.tree == nil {
			k.enlarged = a.panes.enlargedFrame
			k.active = a.panes.Active
			if k.active.Kind == panes.Session || k.active.Kind == "" {
				k.active = session(a.Sidebar.Selected)
				// A restored ID-only selection already displays a concrete
				// host. Clicking that row must keep its mounted transcript.
				if cv := a.SelectedConversation(); cv != nil {
					k.node, k.available = cv.Node, true
				}
			}
		}
	case HostPage:
		k.host = a.Host
	case ProjectPage:
		k.overview = a.overview
	case PluginPage:
		k.plugin = a.pluginPage
	default:
		if a.paged() != "" {
			k.resource = a.ResourceTarget()
			k.project = a.project()
		}
		if b := a.activeWindowBinding(); b.WorkspaceTarget != nil {
			k.active, _ = b.WorkspaceTarget()
		}
	}
	return k
}

func (a *App) mountPage(c *ui.Context, k pageRoute) {
	main := ui.Column().Key("main").Style(s.Grow(1), s.MinWidth(0))
	if k.tree == nil {
		main = a.contentCard(c, main)
	}
	if page := a.nativePage(a.Page); page != nil && page.Resource != "" && page.BindKeys != nil && k.project != nil {
		page.BindKeys(c, k.project, main)
	}
	// Keeping or closing the last tab changes the shortcut, not the
	// displayed session. Resolve it when pressed, without remounting main.
	canClose := func() bool { return a.closable() || a.tabClosable() || a.workspaceSlots().Close != nil }
	a.pane(c, main, &a.mainPane, canClose, func() {
		if !a.closePageTab(c) && !a.ClosePage() {
			a.closeShownTab(c)
		}
	})
	if a.standsAlone() && a.Data.Find(a.panes.Active.ID) != nil {
		a.paneKeys(c, main, a.panes.Active)
	}
	main.Children(func() {
		if k.tree == nil {
			a.mainHeader(c)
		}
		content := ui.Column().Key("page-content").Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Align(s.Stretch))
		if k.tree == nil {
			content.Style(s.Overflow(s.Clip))
		}
		a.mainColumn(c, content, a.geometry.Peek())
	})
}

func (a *App) bindLayout(c *ui.Context) {
	nav, details := ui.NewAnimated(0, Motion), ui.NewAnimated(0, Motion)
	destination := ui.NewSignal(frame{})
	// Gutter motion updates geometry without waking every mounted session.
	a.columnRevision = ui.NewSignal(uint64(0))
	type dimensions struct {
		size      ui.Size
		zoom      float32
		revision  uint64
		columns   uint64
		extension bool
	}
	ui.Watch(func() dimensions {
		// Market and Settings publish their details independently of the shell.
		return dimensions{c.Size().Get(), c.Zoom(), a.changes.Get(), a.columnRevision.Get(), settings.DetailsTitle(c, a.Settings) != ""}
	}, func(_, prev dimensions) {
		f := a.frame(c, c.Root())
		has := a.HasNavigation()
		if has && a.navigated && prev.zoom != 0 {
			nav.Set(f.nav)
		} else {
			nav.Jump(f.nav)
		}
		a.navigated = has
		var resource Page
		if a.resourceDetails() {
			resource = a.Page
		}
		owner := ""
		if a.Page == ConversationPage || a.hasModulePagePanel() {
			owner = a.panelOwner()
		}
		if prev.zoom == 0 || resource != a.resourceColumn || owner != a.detailsOwner {
			details.Jump(f.details)
		} else if details.Target() != f.details {
			// On reversal, start at the last painted position. Set alone
			// advances the outgoing slide to the new frame's timestamp.
			if !details.Settled() {
				details.Jump(details.Peek())
			}
			details.Set(f.details)
		}
		a.detailsOwner, a.resourceColumn = owner, resource
		a.overviewFits, a.mainLayoutWidth = f.fitted, f.mainWidth
		destination.Set(f)
	})
	a.geometry = ui.NewMemo(func() frame {
		f := destination.Get()
		n, d := nav.Get(), details.Get()
		f.mainShift = ((f.navWidth+f.gap)*(f.nav-n) + (f.panelW+f.gap)*(f.details-d)) / 2
		f.nav, f.details = n, d
		return f
	})
}

func (a *App) layout() frame {
	if a.geometry == nil {
		return frame{}
	}
	return a.geometry.Get()
}

func (a *App) nav(c *ui.Context) {
	ui.Show(func() bool { return a.layout().nav > .001 }, func() {
		width := func() float32 { return a.layout().navWidth }
		paneSlot("nav", width, func() float32 { return a.layout().nav }).Children(func() {
			col := a.surface(ui.Column().Key("content").BaseStyle(s.Shrink(0)).Style(s.Dynamic(func() s.Attr { return s.Width(width()) })))
			ui.Effect(func() { col.Draw(kit.Backdrop(c, "background.sidebar")) })
			col.Children(func() {
				type source struct {
					page     Page
					side     *sidebar.State
					plugin   string
					resource ResourceTarget
				}
				ui.DynamicOn(func() source {
					a.Observe()
					if a.Page == SettingsPage {
						return source{page: SettingsPage}
					}
					if a.workspaceSlots().Navigation != nil && !a.Sidebar.SectionShown {
						return source{page: a.Page, plugin: a.pluginPage, resource: a.ResourceTarget()}
					}
					return source{side: a.Sidebar}
				}, func(k source) {
					switch {
					case k.side != nil:
						sidebar.Navigation(c, k.side)
					case k.page == SettingsPage:
						settings.Nav(c, a.Settings)
					case k.page == PluginPage:
						a.workspaceSlots().Navigation(c)
					default:
						workspaceSlot(c, a.workspaceSlots().Navigation)
					}
				})
			})
		})
		a.gutter(c, true)
	})
}

func (a *App) details(c *ui.Context) {
	ui.Show(func() bool { return a.layout().details > .001 }, func() {
		a.gutter(c, false)
		width := func() float32 { return a.layout().panelW }
		paneSlot("details", width, func() float32 { return a.layout().details }).Children(func() {
			type source struct {
				page                Page
				panel               *panel.State
				project             *panel.Project
				owner, host, plugin string
				extension, folded   bool
			}
			ui.DynamicOn(func() source {
				a.Observe()
				return source{a.Page, a.Panel, a.detailsProject(), a.panelOwner(), a.Host, a.pluginPage, a.extensionDetails(), !a.PanelOpen && len(a.Panel.Tabs) == 0}
			}, func(source) {
				a.panelContent(c, a.surface(ui.Column().Key("content").BaseStyle(s.Shrink(0)).Style(s.Dynamic(func() s.Attr { return s.Width(width()) }))))
			})
		})
	})
}

func paneSlot(key string, width, open func() float32) ui.Element {
	return ui.Row().Key(key).Style(s.Shrink(0), s.Align(s.Stretch), s.Overflow(s.Visible), s.Dynamic(func() s.Attr {
		progress := open()
		w := s.Width(width() * progress)
		if progress < 1 {
			return s.Of(w, s.Overflow(s.ClipX))
		}
		return w
	}))
}
