package shell

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Window controls, workspace and panel tabs, and shared status belong to the
// draggable band. The selected surface owns its title and actions.
func (a *App) header(c *ui.Context, f frame) {
	bar := c.TitleBar()
	layout := func() frame {
		if current := a.layout(); current.rail > 0 {
			return current
		}
		return f
	}
	end := func() float32 { return HeaderInsets(bar.Get()) }
	lead := func() float32 {
		if left := bar.Get().Left; left > 0 {
			return max(left, trafficLights)
		}
		return 12
	}
	name := ui.NewMemo(func() string { a.Observe(); return cmp.Or(a.Settings.DisplayProductName(c.Locale()), i18n.T(c, "app")) })
	label := ui.NewMemo(func() float32 { return min(c.ShapeText(name.Get(), style.FontSize(kit.RowFont), 0).Width, 180) })
	brand := func() float32 {
		f := layout()
		return max(f.rail+(f.navWidth+f.gap)*f.nav, lead()+label.Get()+12)
	}
	showDetails := ui.NewMemo(func() bool { a.Observe(); return !a.workspaceSlots().HideDetailsToggle })
	reserved := func() float32 {
		if showDetails.Get() {
			return end() + HeaderButton + ButtonGap
		}
		return end()
	}
	panelRoom := ui.NewMemo(func() float32 {
		f := layout()
		if f.details <= .001 {
			return 0
		}
		return max(0, (f.panelW+f.gap/2)*f.details+f.gap-reserved())
	})
	// Keep the full strip's geometry while the visible room animates and
	// the tab owner changes. Only a resize or inset change needs a new style.
	type stripSize struct{ width, inset float32 }
	size := ui.NewMemo(func() stripSize {
		f := layout()
		return stripSize{f.panelW + 1.5*f.gap - reserved(), f.gap/2 + 1 + kit.PanelInset}
	})
	stripStyle := ui.NewMemo(func() style.Attr {
		s := size.Get()
		return style.Of(style.Width(s.width), style.PaddingStart(s.inset))
	})
	ui.Row().Key("header").DragWindow().Style(style.Height(HeaderHeight), style.Shrink(0), style.Align(style.Center)).Children(func() {
		ui.Row().Key("brand").Style(style.Width(brand), style.Height(HeaderHeight), style.PaddingStart(lead), style.PaddingEnd(12), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
			ui.Text(name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(func() style.Color { return theme.Of(c).SidebarForeground }))
			headerDivider(c, style.Right(0))
		})
		ui.Row().Key("module").Style(style.Grow(1), style.MinWidth(0), style.Height(HeaderHeight), style.PaddingStart(12), style.PaddingEnd(end), style.Gap(ButtonGap), style.Align(style.Center)).Children(func() {
			type navigation struct {
				visible, open bool
				hint          string
			}
			nav := ui.NewMemo(func() navigation {
				a.Observe()
				return navigation{a.HasNavigation(), a.NavOpen, a.hint("sidebar.toggle")}
			})
			ui.Dynamic(func() {
				item := nav.Get()
				if !item.visible {
					return
				}
				icon := icons.PanelLeftClose
				if !item.open {
					icon = icons.PanelLeftOpen
				}
				kit.IconButtonHint(c, icon, i18n.T(c, "sidebar_toggle"), item.hint, HeaderButton, false).Key("toggle").OnClick(a.action(a.toggleNav))
			})
			ui.Show(func() bool { a.Observe(); return a.Page == ConversationPage }, func() {
				lead := ui.Row().Key("lead").Style(style.Grow(1), style.MinWidth(0), style.Height(HeaderHeight), style.Gap(ButtonGap), style.Align(style.Center))
				a.band = band{room: lead.Size()}
				lead.Children(func() { a.activityBand(c, a.band) })
			}, func() {
				a.band = band{}
				// Files and Git own their document rows. Keep their scroll and
				// shortcut scope while the same workspace remains mounted.
				type owner struct {
					page                        Page
					project                     *panel.Project
					resource                    ResourceTarget
					spacer                      bool
					key, host, featureLabel     string
					plugin                      PluginHeaderKey
					projectMenu, offline        bool
					tabs, title, header         bool
					close, hidden, conversation bool
				}
				strip := ui.NewMemo(func() owner {
					a.Observe()
					if a.documentPage() {
						return owner{page: a.Page, project: a.project(), resource: a.ResourceTarget()}
					}
					// The settings title binds to the current section. A
					// reserved header spacer has no content to republish.
					slots := a.workspaceSlots()
					if slots.Tabs == nil && (slots.HideHeader || slots.ConversationHeader) {
						return owner{page: a.Page, spacer: true}
					}
					// A bound workspace owns the contents. The shell owns which
					// slots are present and the keyboard scope of the tab strip.
					if slots.HeaderKey != "" {
						return owner{
							page: a.Page, key: slots.HeaderKey,
							tabs: slots.Tabs != nil, title: slots.Title != nil, header: slots.Header != nil,
							close: slots.Close != nil, hidden: slots.HideHeader, conversation: slots.ConversationHeader,
						}
					}
					if a.Page == SettingsPage && slots.Tabs == nil && slots.Close == nil {
						return owner{page: SettingsPage}
					}
					// Unbound extensions may capture fresh callbacks on any
					// notification. Built-in strips only depend on their owner.
					if slots.Tabs != nil || slots.Title != nil || slots.Header != nil || slots.Close != nil || !a.boundPluginHeader() {
						return owner{}
					}
					o := owner{page: a.Page}
					switch a.Page {
					case HostPage:
						o.host = a.Host
					case ProjectPage:
						if p := a.overviewProject(); p != nil {
							o.host, o.key, o.projectMenu, o.offline = p.Host, p.ID, true, p.Offline
						}
					default:
						if id := a.feature(); id != "" {
							f, _ := a.lookupFeature(id)
							o.key, o.featureLabel = id, f.Label
						} else if pane := a.workspacePane(a.panes.Active.Kind); pane != nil {
							if pane.HeaderTitle != nil {
								return owner{}
							}
							o.host, o.key = string(pane.Kind), a.panes.Active.ID
						}
						if a.Page == PluginPage && a.Hooks.PluginHeaderKey != nil {
							o.plugin = a.Hooks.PluginHeaderKey()
						}
					}
					return o
				})
				ui.Dynamic(func() {
					o := strip.Get()
					if o.page == "" {
						a.Observe()
					}
					a.pageTabs(c, o.project)
				})
			})
			ui.Show(func() bool { a.Observe(); return a.Preview && !a.Demo() }, func() {
				ui.Dynamic(func() {
					tag := ui.Row().Key("preview").Style(style.Radius(999), style.Shrink(0), style.Background(func() style.Color { return theme.Of(c).Background }))
					kit.Tooltip(c, tag, i18n.T(c, "preview_notice"))
					tag.Children(func() { kit.Tag(c, i18n.T(c, "preview")) })
				})
			})
			ui.Show(func() bool { return panelRoom.Get() > 0 }, func() {
				row := ui.Row().Key("panel-tabs").Style(style.Height(HeaderHeight), style.Shrink(0), style.Align(style.Center), style.Overflow(style.Clip), style.Dynamic(func() style.Attr { return style.Width(panelRoom.Get()) }))
				row.Children(func() {
					headerDivider(c, style.Left(0))
					ui.Show(func() bool {
						a.Observe()
						return (a.Page == ConversationPage || a.hasNativePanel()) && len(a.Panel.Tabs) > 0
					}, func() {
						strip := ui.Row().Key("panel-strip").Style(style.Shrink(0), style.Gap(4), style.Align(style.Center), style.Dynamic(stripStyle.Get))
						a.headerShortcut(c, strip, &a.panelHeaderPane, a.closeTab)
						strip.Children(func() {
							type owner struct {
								state   *panel.State
								project *panel.Project
							}
							ui.DynamicOn(func() owner {
								a.Observe()
								return owner{a.Panel, a.detailsProject()}
							}, func(o owner) { panel.Strip(c, o.state, o.project, kit.KeyText) })
						})
					})
				})
			})
			ui.Show(showDetails, func() {
				type toggle struct {
					fitted, shown, enabled bool
					hint, label            string
					page                   Page
				}
				control := ui.NewMemo(func() toggle {
					a.Observe()
					f := layout()
					return toggle{f.fitted, f.showsPanel, a.hasDetails(), a.hint("panel.toggle"), a.workspaceSlots().DetailsLabel, a.Page}
				})
				ui.Dynamic(func() { t := control.Get(); a.detailsButton(c, HeaderButton, t.fitted, t.shown) })
			})
		})
	})
}

func (a *App) headerShortcut(c *ui.Context, row ui.Element, target *ui.Element, close func(*ui.Context)) {
	*target = row
	ui.OnCleanup(func() {
		if *target == row {
			*target = ui.Element{}
		}
	})
	kit.OnShortcutOnce(row, CloseFocused.Mods, CloseFocused.Key, func() {
		close(c)
		a.Notify()
	})
}

func (a *App) boundPluginHeader() bool {
	return a.Hooks.PluginHeaderKey != nil || a.Hooks.PluginHeader == nil && a.Hooks.PluginTitle == nil
}

func (a *App) documentPage() bool {
	k := a.paged()
	return k == panel.Files || k == panel.Changes
}

// pageTabs keeps project selection and document tabs in one scrollable
// region between the window controls. The project switcher stays visible.
func (a *App) pageTabs(c *ui.Context, pr *panel.Project) {
	slots := a.workspaceSlots()
	documents := a.documentPage()
	if !documents && slots.Tabs == nil && (slots.HideHeader || slots.ConversationHeader) {
		ui.Spacer()
		return
	}
	row := ui.Row().Key(a.Page).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(HeaderHeight), style.Gap(kit.StripGap), style.Align(style.Center), style.Overflow(style.Clip))
	if documents || slots.Close != nil {
		a.headerShortcut(c, row, &a.workspaceTabsPane, func(c *ui.Context) { a.closePageTab(c) })
	}
	row.Children(func() {
		if !documents {
			if slots.Tabs != nil {
				if slots.Title != nil && !slots.HideHeader && !slots.ConversationHeader {
					slots.Title(c)
				}
				slots.Tabs(c)
			} else if a.Page == SettingsPage {
				ui.Text(func() string { return settings.Title(c, a.Settings) }).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			} else {
				ui.Row().Key("title").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(HeaderHeight), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() { a.trail(c) })
			}
			if !slots.HideHeader && !slots.ConversationHeader && a.Page != SettingsPage {
				a.headerActions(c, slots)
			}
			return
		}
		selectable := ui.NewMemo(func() bool {
			a.Observe()
			return a.ResourceTarget().Project != "" || len(a.Data.Projects) > 0
		})
		ui.Dynamic(func() { a.projectSwitcher(c, selectable.Get()) })
		if pr != nil {
			k := a.paged()
			// Resource list actions can open a passing tab through the shell
			// without publishing a project update themselves.
			type selection struct {
				shown string
				open  []string
			}
			ui.WatchFunc(func() selection {
				a.Observe()
				if k == panel.Files {
					return selection{pr.Files.File(), slices.Clone(pr.Files.Open())}
				}
				return selection{pr.Git.Change(), slices.Clone(pr.Git.Open())}
			}, func(next, _ selection) {
				if k == panel.Files {
					pr.Files.Show(next.shown)
				} else {
					pr.Git.Show(next.shown)
				}
				pr.Refresh()
			}, func(x, y selection) bool { return x.shown == y.shown && slices.Equal(x.open, y.open) })
			pr.DocumentTabs(c, k)
		}
	})
}

// titleRoom is the width the title keeps before the session status folds:
// the title shortens with an ellipsis first.
const titleRoom = 96

// Native layout reports the space left after the other toolbar controls,
// including contributions of unknown width, without scheduling another frame.
type band struct{ room ui.Reader[ui.Size] }

// Keep workspace scrolling and the activity popovers independent. A window
// notification that leaves both projections unchanged rebuilds neither one.
func (a *App) activityBand(c *ui.Context, b band) {
	strip := ui.NewMemoFunc(func() stripPlan {
		a.Observe()
		return a.planStrip(c, b.room.Get().Width)
	}, sameStrip)
	tabs := ui.NewMemoFunc(func() []headerTab { a.Observe(); return a.headerTabs(c) }, slices.Equal[[]headerTab])
	width := ui.NewMemo(func() float32 {
		free := b.room.Get().Width - ButtonGap
		if plan := strip.Get(); len(plan.lanes) > 0 {
			free -= plan.width + ButtonGap
		}
		return workspaceGroupWidth(c, tabs.Get(), free)
	})
	ui.Show(func() bool { return width.Get() > 0 }, func() { a.workspaceGroups(c, tabs.Get, width.Get) })
	ui.Spacer()
	a.strip(c, strip.Get)
}

// Only a conversation with turns has searchable content and activity.
func hasActions(cv *preview.Conversation) bool { return cv != nil && len(cv.Turns) > 0 }

// conversationActions are a conversation's own actions, size square: Find
// in it, then its session overview. They stay with the pane in a split.
func (a *App) conversationActions(c *ui.Context, cv *preview.Conversation, size float32) {
	if !hasActions(cv) {
		return
	}
	ui.Dynamic(func() {
		kit.IconButtonHint(c, icons.Search, i18n.T(c, "chat_search"), a.hint("conversation.find"), size, a.Messages.SearchOpenIn(cv.ID)).
			Key("find").OnClick(a.action(func() { a.Messages.OpenSearch(cv.ID) }))
	})
	entry := a.overviewEntry(cv.ID)
	var overview *composer.Overview
	if entry.state.Open() {
		overview = a.conversationOverview(c, cv, entry.act)
	} else {
		overview = a.sessionOverview(c, cv)
	}
	a.RenderOverviewButton(c, cv.ID, overview, size)
}

// overviewPopover holds a mounted overview and its compact fallback.
type overviewPopover struct {
	state   composer.OverviewState
	host    PanelHost
	title   string
	inPanel bool
	// act is the conversation's actions as its view built them last,
	// which review a changed file from the overview.
	act ConversationActions
	// A compact header and a transcript can both publish the same source.
	mounts int
	shown  bool
	// Only a mounted panel needs to observe its publisher leaving.
	removed *ui.Signal[bool]
	// opened is the owner callback that admitted the visible inventory read.
	opened   func(bool)
	observed *composer.Overview
}

func (o *overviewPopover) close() {
	opened := o.opened
	o.opened = nil
	if opened != nil {
		opened(false)
	}
}

func (o *overviewPopover) observe(value *composer.Overview) *composer.Overview {
	if value == nil || value == o.observed {
		return value
	}
	copy := *value
	opened := value.Opened
	copy.Opened = func(open bool) {
		if !open {
			o.close()
			return
		}
		if o.opened == nil && opened != nil {
			o.opened = opened
			opened(true)
		}
	}
	if o.observed == nil {
		o.observed = &copy
	} else {
		*o.observed = copy
		o.state.Publish()
	}
	return o.observed
}

// overviewEntry belongs to the source, even when several panes share a strip.
func (a *App) overviewEntry(id string) *overviewPopover {
	o := a.overviews[id]
	if o == nil {
		if a.overviews == nil {
			a.overviews = map[string]*overviewPopover{}
		}
		o = &overviewPopover{}
		a.overviews[id] = o
	}
	o.shown = true
	return o
}

// A retained header may remain mounted for many window notifications. Sweep
// only sources released by their last publisher, never a frame's unseen rows.
func (a *App) sweepOverviews() {
	for id, entry := range a.overviews {
		if entry.mounts == 0 && !entry.shown {
			delete(a.overviews, id)
			entry.close()
			if entry.removed != nil {
				entry.removed.Set(true)
			}
		}
	}
}

// sessionOverview is cv's overview: the live controller's, or the preview's
// made from its transcript, whose rows only say they are a preview (the
// demo's say nothing).
func (a *App) sessionOverview(c *ui.Context, cv *preview.Conversation) *composer.Overview {
	var o *composer.Overview
	if !a.sampled() {
		if a.Hooks.Overview != nil {
			o = a.Hooks.Overview(c, cv)
		}
		if o == nil {
			o = &composer.Overview{}
		}
		copy := *o
		return &copy
	}
	o = preview.Overview(cv)
	o.GitChanges = preview.GitChanges(a.Data, cv)
	act := &actions{a: a, c: c, cv: cv, comp: a.Composer(cv.ID)}
	o.OpenChange = func(turn, p string) {
		if turn == "" {
			act.OpenChange(p)
			return
		}
		act.Review(turn, p)
	}
	o.OpenChild = act.OpenChild
	o.OpenAsset = func(id string) {
		// The demo's files open in the panel, as their cards do.
		if f, ok := preview.Asset(cv, id); ok && a.Demo() {
			act.OpenFile(f)
			return
		}
		act.notice()
	}
	o.OpenSource = func(uri string) {
		// The demo's cited page opens in the panel's browser, as a link of
		// the reply does.
		if a.Demo() {
			a.sampleLink(c, cv.ID, uri)
			return
		}
		act.notice()
	}
	return o
}

// HeaderInsets is the room the header keeps clear at the window's right
// edge: 12, past the window buttons MyGo reports there (Windows and Linux;
// none on macOS, whose lights are on the left).
func HeaderInsets(bar ui.TitleBar) float32 { return 12 + bar.Right }

const mainHeaderHeight = kit.PanelHeaderHeight

// The controller can finish loading a session during its first projection,
// after the header has mounted, or in a later session-only update.
type sessionHeader struct {
	title             string
	hidden, available bool
}

func projectedHeader(cv *preview.Conversation) sessionHeader {
	return sessionHeader{title: cv.Title, hidden: showsWelcome(cv) && cv.Title == "", available: hasActions(cv)}
}

// mainHeader keeps conversation controls in the card. Each split
// pane has a separate header and owns the commands for its own session.
func (a *App) mainHeader(c *ui.Context) {
	var projected *ui.Signal[sessionHeader]
	if a.standsAlone() {
		if cv := a.SelectedConversation(); cv != nil {
			projected = ui.NewSignal(projectedHeader(cv))
			a.sessionHeader = projected
			ui.OnCleanup(func() {
				if a.sessionHeader == projected {
					a.sessionHeader = nil
				}
			})
		}
	}
	// A session publication can change its title or overview without
	// replacing the active pointer target in the header.
	type actions struct {
		standard, hidden, available, searching bool
		page                                   Page
		owner                                  string
		node, id, shortcut                     string
		host                                   PanelHost
	}
	key := ui.NewMemo(func() actions {
		a.Observe()
		slots := a.workspaceSlots()
		if slots.HideHeader || (a.Page != ConversationPage && !slots.ConversationHeader) {
			return actions{hidden: true}
		}
		if a.Page != ConversationPage && slots.HeaderKey != "" && slots.Close == nil && slots.Title != nil && slots.Header != nil {
			return actions{page: a.Page, owner: slots.HeaderKey}
		}
		if a.Page != ConversationPage || slots.Title != nil || slots.Header != nil || slots.Close != nil {
			return actions{}
		}
		if pane := a.workspacePane(a.panes.Active.Kind); pane != nil {
			if pane.HeaderTitle != nil || pane.HeaderActions != nil || !a.boundPluginHeader() {
				return actions{}
			}
			return actions{page: a.Page, node: string(pane.Kind), id: a.panes.Active.ID}
		}
		cv := a.SelectedConversation()
		if cv == nil && a.boundPluginHeader() {
			return actions{page: a.Page}
		}
		if cv == nil || !a.standsAlone() {
			return actions{}
		}
		var state sessionHeader
		if projected != nil {
			state = projected.Get()
		} else {
			state = projectedHeader(cv)
		}
		return actions{
			standard: true, hidden: slots.HideHeader || state.hidden,
			available: state.available, searching: a.Messages.SearchOpenIn(cv.ID),
			node: cv.Node, id: cv.ID, shortcut: a.hint("conversation.find"), host: a.CapturePanelHost(cv.ID),
		}
	})
	ui.Dynamic(func() {
		state := key.Get()
		if state.hidden {
			return
		}
		if !state.standard && state.page == "" {
			a.Observe()
		}
		a.mainHeaderContent(c, state.standard)
	})
}

func (a *App) mainHeaderContent(c *ui.Context, standard bool) {
	slots := a.workspaceSlots()
	if slots.HideHeader || (a.Page != ConversationPage && !slots.ConversationHeader) {
		return
	}
	if !standard && a.standsAlone() {
		if cv := a.SelectedConversation(); showsWelcome(cv) && cv.Title == "" {
			return
		}
	}
	row := ui.Row().Key("main-header").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(mainHeaderHeight), style.Shrink(0), style.PaddingStart(16), style.PaddingEnd(14), style.Gap(4), style.Align(style.Center), style.Overflow(style.Clip))
	if slots.Close != nil {
		a.headerShortcut(c, row, &a.workspaceHeaderPane, func(c *ui.Context) { a.closePageTab(c) })
	}
	row.Children(func() {
		ui.Row().Key("title").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(mainHeaderHeight), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
			a.trail(c)
		})
		a.headerActions(c, slots)
	})
}

func (a *App) headerActions(c *ui.Context, slots WorkspaceSlots) {
	if a.Page == ConversationPage {
		t := a.panes.Active
		if pane := a.workspacePane(t.Kind); pane != nil {
			if pane.HeaderActions != nil {
				pane.HeaderActions(a, c, t.ID, HeaderButton)
			}
		} else {
			a.conversationActions(c, a.SelectedConversation(), HeaderButton)
		}
	} else {
		if a.Page == HostPage {
			kit.MenuButton(c, "host-more-"+a.Host, func(b ui.Element) {
				b.Key("host-more")
				kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", HeaderButton, false)
			}, func(m *kit.Menu) { a.hostMenu(c, m) }, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
		}
		if project := a.overviewProject(); a.Page == ProjectPage && project != nil {
			kit.MenuButton(c, "project-more", func(b ui.Element) {
				b.Key("more")
				kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", HeaderButton, false)
			}, func(m *kit.Menu) {
				if current := a.overviewProject(); current != nil {
					a.Sidebar.ProjectActions(c, m, current)
				}
			}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
		}

	}
	if slots.Header != nil {
		slots.Header(c)
	} else if a.Hooks.PluginHeader != nil {
		a.Hooks.PluginHeader(c)
	}
}

func (a *App) detailsButton(c *ui.Context, size float32, fitted, shown bool) {
	slots := a.workspaceSlots()
	label := i18n.T(c, "details")
	if slots.Details != nil && slots.DetailsLabel != "" {
		label = slots.DetailsLabel
		if a.Page != PluginPage {
			label = i18n.T(c, label)
		}
	}
	button := kit.IconButtonHint(c, icons.PanelRight, label, a.hint("panel.toggle"), size, shown).
		Key("details").Disabled(!fitted || !a.hasDetails()).OnClick(a.action(a.togglePanel))
	if fitted && a.hasDetails() {
		ui.Dynamic(func() {
			if a.shortcutHints != nil {
				a.shortcutHints.Get()
			}
			kit.ShortcutBadge(c, button, a.panelHint)
		})
	}
}

// hasDetails reports whether the page has something for the right column:
// the conversation's panel, the host's metrics, a selected extension's
// details over Settings and the Market, or workspace resource details.
func (a *App) hasDetails() bool {
	return a.Page == ConversationPage || a.hasNativePanel() || a.Page == HostPage && a.hasDeviceMonitor() || a.extensionDetails() || a.workspaceDetails()
}

// panelHeader renders the title supplied by pages with a dedicated details view.
func (a *App) panelHeader(c *ui.Context) {
	type heading struct {
		workspace, label, title string
		custom                  bool
	}
	identity := ui.NewMemo(func() heading {
		a.Observe()
		switch {
		case a.extensionDetails():
			return heading{title: settings.DetailsTitle(c, a.Settings)}
		case a.Page == HostPage && a.hasDeviceMonitor():
			return heading{title: i18n.T(c, "metrics_title")}
		default:
			slots := a.workspaceSlots()
			if slots.DetailsHeader == nil {
				return heading{}
			}
			// Native slots bind their own contents. The plugin slot also
			// subscribes to replacements of its drawing callback.
			return heading{workspace: a.pluginWorkspace, label: slots.DetailsLabel, custom: true}
		}
	})
	ui.Dynamic(func() {
		h := identity.Get()
		var draw func(*ui.Context)
		if h.custom {
			draw = a.workspaceSlots().DetailsHeader
		}
		a.panelHeaderContent(c, h.title, draw)
	})
}

func (a *App) panelHeaderContent(c *ui.Context, title string, draw func(*ui.Context)) {
	if title == "" && draw == nil {
		return
	}
	row := ui.Row().Key("details-header").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(panelStripHeight), style.Shrink(0), style.PaddingX(14), style.Gap(4), style.Align(style.Center), style.Overflow(style.Clip))
	a.panelHeaderPane = row
	ui.OnCleanup(func() {
		if a.panelHeaderPane == row {
			a.panelHeaderPane = ui.Element{}
		}
	})
	row.Children(func() {
		if draw != nil {
			draw(c)
			return
		}
		ui.Text(title).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(theme.Of(c).Foreground))
	})
}

// trail is the page's title: on a conversation in a project, the project
// and the conversation as breadcrumbs, the project revealing its rows in
// the sidebar.
func (a *App) trail(c *ui.Context) {
	p := theme.Of(c)
	if title := a.workspaceSlots().Title; title != nil {
		title(c)
		return
	}
	if a.Hooks.PluginTitle != nil && a.Hooks.PluginTitle(c) {
		return
	}
	if a.Page == HostPage {
		ui.Text(func() string {
			a.Observe()
			h, _ := a.hostPage()
			return a.hostName(c, h.Name)
		}).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.TextColor(p.Foreground))
		return
	}
	if a.Page == ProjectPage {
		ui.Text(func() string {
			a.Observe()
			if project := a.overviewProject(); project != nil {
				return project.Name
			}
			return i18n.T(c, "workspace_project")
		}).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.TextColor(p.Foreground))
		return
	}
	if id := a.feature(); a.Page != ConversationPage && id != "" {
		f, _ := a.lookupFeature(id)
		label := i18n.T(c, f.Label)
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.TextColor(p.Foreground))
		return
	}
	if t := a.panes.Active; a.HasWorkspacePane(t.Kind) {
		if pane := a.workspacePane(t.Kind); pane.HeaderTitle != nil {
			pane.HeaderTitle(a, c, t.ID)
			return
		}
		ui.Text(func() string { a.Observe(); return a.paneTitle(c, t) }).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Foreground))
		return
	}
	// Both the main card and an untitled workspace can show the
	// selected session. Keep the breadcrumb independent of the actions.
	type heading struct {
		title, project, name string
		selected             bool
	}
	label := ui.NewMemo(func() heading {
		a.Observe()
		if a.sessionHeader != nil {
			a.sessionHeader.Get()
		}
		cv := a.SelectedConversation()
		if cv == nil {
			return heading{}
		}
		h := heading{selected: true, title: sidebar.Title(c, cv)}
		if pr := a.Data.ProjectHolding(cv); pr != nil {
			h.project, h.name = pr.ID, pr.Name
		}
		return h
	})
	ui.Dynamic(func() {
		h := label.Get()
		if !h.selected {
			ui.Text(func() string { a.Observe(); return cmp.Or(a.Settings.DisplayProductName(c.Locale()), i18n.T(c, "app")) }).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.Foreground))
			return
		}
		if h.project == "" {
			ui.Text(h.title).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.TextColor(p.Foreground))
			return
		}
		ui.Breadcrumbs([]string{h.name, h.title}, func(index int) {
			if index == 0 {
				a.NavOpen = true
				a.Sidebar.Reveal(h.project)
				a.Notify()
			}
		}).Key("trail").Label(i18n.T(c, "projects")).Style(style.Shrink(1), style.MinWidth(0), style.FontSize(kit.RowFont))
	})
}

// dividerHeight is the height of the band's two short dividers, over the
// sidebar's edge and over the panel's: both in the title bar's border colour.
const dividerHeight = 16

func headerDivider(c *ui.Context, edge style.Attr) ui.Element {
	return ui.Box().Key("divider").Style(style.Position(style.Absolute), edge, style.Top((HeaderHeight-dividerHeight)/2), style.Size(1, dividerHeight), style.Dynamic(func() style.Attr { return style.Background(theme.Of(c).WorkspaceBorder()) })).PassThrough(true)
}

// projectSwitcher selects a Files and Git workspace without moving the chat.
func (a *App) projectSwitcher(c *ui.Context, selectable bool) {
	p := theme.Of(c)
	target := a.ResourceTarget()
	shown := ui.NewMemo(func() string {
		a.Observe()
		if current := a.ResourceProject(); current != nil {
			return current.Name
		}
		if target.Project != "" {
			return i18n.T(c, "unavailable")
		}
		return i18n.T(c, "shell_sessions")
	})
	if !selectable {
		ui.Text(shown).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.PaddingX(6), style.Shrink(1), style.TextColor(p.MutedForeground))
		return
	}
	kit.MenuButton(c, "project-switch", func(b ui.Element) {
		b.Key("project")
		kit.GhostLook(c, b, false).Style(style.Height(kit.StripTabHeight), style.Gap(4), style.PaddingX(6), style.MaxWidth(180), style.Shrink(0)).Label(i18n.T(c, "projects")).Children(func() {
			ui.Text(shown).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
			ui.Icon(icons.ChevronDown).Style(style.FontSize(kit.IconFont), style.Shrink(0), style.TextColor(p.MutedForeground))
		})
	}, func(m *kit.Menu) {
		// Keep the choices current while the popup is open. The menu
		// dispatches by row number, so include the target in every row.
		type choice struct {
			target     ResourceTarget
			name, host string
		}
		choices := ui.NewMemoFunc(func() []choice {
			a.Observe()
			remote := a.RemoteHostsEnabled()
			names := make(map[string]string)
			if remote {
				for _, host := range a.Data.Hosts {
					if host.Name != "" {
						names[host.ID] = a.hostName(c, host.Name)
					}
				}
			}
			rows := make([]choice, 0, len(a.Data.Projects))
			for _, project := range a.Data.Projects {
				hostName := names[project.Host]
				if remote && hostName == "" {
					hostName = project.Host[:min(len(project.Host), 8)]
				}
				if project.Offline {
					if hostName != "" {
						hostName += " · "
					}
					hostName += i18n.T(c, "resource_offline")
				}
				rows = append(rows, choice{ResourceTarget{Node: project.Host, Project: project.ID}, project.Name, hostName})
			}
			return rows
		}, slices.Equal[[]choice])
		m.DynamicTail(func(items *kit.Menu) {
			if items.Item(i18n.T(c, "resource_follow_conversation")).Checked(target.Project == "").Chosen() {
				a.SetResourceTarget(ResourceTarget{})
				a.Notify()
				return
			}
			rows := choices.Get()
			if len(rows) > 0 {
				items.Separator()
			}
			for _, row := range rows {
				active := target.Node == row.target.Node && target.Project == row.target.Project
				if items.Item(row.name).Checked(active).Trailing(row.host).Chosen() && !active {
					a.SetResourceTarget(row.target)
					a.Notify()
					return
				}
			}
		})
	}, kit.MenuOptions{At: style.AnchorBottomStart, Self: style.AnchorTopStart, MaxHeight: 320})
}
