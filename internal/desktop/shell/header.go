//go:build !mygo1

package shell

import (
	"cmp"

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
	p := theme.Of(c)
	bar := c.TitleBar()
	width, _ := c.Size()
	end := HeaderInsets(bar)
	left := f.rail + (f.navWidth+f.gap)*f.nav
	ui.Row(c.Key("header")).Height(HeaderHeight).Shrink(0).DragWindow().Children(func() {
		lights := float32(0)
		if bar.Left > 0 {
			lights = max(bar.Left, trafficLights)
		}
		// Reserve the name independently of the session list and window controls.
		name := cmp.Or(a.Settings.DisplayProductName(c.Locale()), i18n.T(c, "app"))
		w, _ := c.MeasureText(0, ui.Span{Text: name, Size: kit.RowFont})
		lead := max(lights, 12)
		brand := max(left, lead+min(w, 180)+12)
		ui.Row(c.Key("brand")).Width(brand).Height(HeaderHeight).PaddingStart(lead).PaddingEnd(12).ClipX().Children(func() {
			ui.Text(c, name).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.SidebarForeground)
			headerDivider(c).Right(0)
		})
		pad := float32(12)
		module := ui.Row(c.Key("module")).Grow(1).MinWidth(0).Height(HeaderHeight).PaddingStart(pad).PaddingEnd(end).Gap(ButtonGap)
		module.Children(func() {
			// What the region's controls of a known width take, each with
			// the gap beside it.
			known := float32(0)
			showDetails := !a.workspaceSlots().HideDetailsToggle
			if showDetails {
				known += HeaderButton + ButtonGap
			}
			// Align the divider with the middle of the moving resize gutter.
			// This reservation also keeps main actions over the main pane when
			// the details column has no tabs.
			panelRoom := float32(0)
			stripWidth := f.panelW + 1.5*f.gap - end - known
			if f.details > .001 {
				panelRoom = max(0, (f.panelW+f.gap/2)*f.details+f.gap-end-known)
				if panelRoom > 0 {
					known += panelRoom + ButtonGap
				}
			}
			// The toggle belongs to the side column: a page without one shows
			// none, as the reference's module header.
			if a.HasNavigation() {
				icon := icons.PanelLeftClose
				if !a.NavOpen {
					icon = icons.PanelLeftOpen
				}
				kit.IconButtonHint(c.Key("toggle"), icon, i18n.T(c, "sidebar_toggle"), a.hint("sidebar.toggle"), HeaderButton, false).
					OnClick(a.toggleNav)
				known += HeaderButton + ButtonGap
			}
			if a.Page == ConversationPage {
				lead := ui.Row(c.Key("lead")).Grow(1).MinWidth(0).Height(HeaderHeight).Gap(ButtonGap)
				room := a.band.room(c, lead, width-brand-end-pad, known)
				plan := a.planStrip(c, room)
				free := room - ButtonGap
				if len(plan.lanes) > 0 {
					free -= plan.width + ButtonGap
				}
				groups := a.workspaceGroupWidth(c, free)
				lead.Children(func() {
					if groups > 0 {
						a.workspaceGroups(c, groups)
					}
					ui.Spacer(c)
					a.strip(c, plan)
				})
			} else {
				a.band = band{}
				a.pageTabs(c)
			}
			// Preview data is identified wherever it shows.
			// An opaque fill keeps it legible over the translucent band.
			if a.Preview && !a.Demo() {
				preview := ui.Row(c.Key("preview")).Radius(999).Shrink(0).Background(p.Background)
				kit.Tooltip(c, preview, i18n.T(c, "preview_notice"))
				preview.Children(func() {
					kit.Tag(c, i18n.T(c, "preview"))
				})
			}
			if panelRoom > 0 {
				row := ui.Row(c.Key("panel-tabs")).Width(panelRoom).Height(HeaderHeight).Shrink(0).
					AlignItems(ui.Center).ClipX()
				tabs := (a.Page == ConversationPage || a.hasNativePanel()) && len(a.Panel.Tabs) > 0
				if tabs {
					row.Bind(&a.panelHeaderPane)
					if row.Shortcut(CloseFocused.Mods, CloseFocused.Key) && !c.ShortcutRepeated() {
						a.closeTab(c)
					}
				}
				row.Children(func() {
					headerDivider(c).Left(0)
					if tabs {
						ui.Row(c.Key("panel-strip")).Width(stripWidth).Shrink(0).Gap(4).PaddingStart(f.gap/2 + 1 + kit.PanelInset).
							AlignItems(ui.Center).Children(func() { panel.Strip(c, a.Panel, a.detailsProject(), kit.KeyText) })
					}
				})
			}
			if showDetails {
				a.detailsButton(c, HeaderButton, f.fitted, f.showsPanel)
			}
		})
	})
}

func (a *App) documentPage() bool {
	k := a.paged()
	return k == panel.Files || k == panel.Changes
}

// pageTabs keeps project selection and document tabs in one scrollable
// region between the window controls. The project switcher stays visible.
func (a *App) pageTabs(c *ui.Context) {
	slots := a.workspaceSlots()
	documents := a.documentPage()
	if !documents && slots.Tabs == nil && (slots.HideHeader || slots.ConversationHeader) {
		ui.Spacer(c)
		return
	}
	row := ui.Row(c.Key(a.Page)).Grow(1).Shrink(1).MinWidth(0).Height(HeaderHeight).Gap(kit.StripGap).AlignItems(ui.Center).ClipX()
	if documents || slots.Close != nil {
		row.Bind(&a.workspaceTabsPane)
		if row.Shortcut(CloseFocused.Mods, CloseFocused.Key) && !c.ShortcutRepeated() {
			a.closePageTab(c)
		}
	}
	row.Children(func() {
		if !documents {
			if slots.Tabs != nil {
				if slots.Title != nil && !slots.HideHeader && !slots.ConversationHeader {
					slots.Title(c)
				}
				slots.Tabs(c)
			} else if a.Page == SettingsPage {
				ui.Text(c, settings.Title(c, a.Settings)).FontSize(kit.RowFont).SingleLine().Shrink(1).MinWidth(0)
			} else {
				ui.Row(c.Key("title")).Grow(1).Shrink(1).MinWidth(0).Height(HeaderHeight).AlignItems(ui.Center).ClipX().Children(func() { a.trail(c) })
			}
			if !slots.HideHeader && !slots.ConversationHeader && a.Page != SettingsPage {
				a.headerActions(c, slots)
			}
			return
		}
		a.projectSwitcher(c, a.ResourceProject())
		if pr := a.project(); pr != nil {
			k := a.paged()
			if k == panel.Files {
				pr.Files.Show(pr.Files.File())
			} else {
				pr.Git.Show(pr.Git.Change())
			}
			pr.DocumentTabs(c, k)
		}
	})
}

// titleRoom is the width the title keeps before the session status folds:
// the title shortens with an ellipsis first.
const titleRoom = 96

// band is the header's main region on the conversation page, as the
// session status fits into it. The region's width is known as the frame
// builds, from the columns; what its controls of no known width take (the
// plugins' contributions, the preview tag) is read from the last frame's
// layout.
type band struct {
	// built is whether the last frame laid the region out; inner and known
	// are its content width and its known controls' then, and extras what
	// the others took before that.
	built                bool
	inner, known, extras float32
}

// room is the width the title and the session status share in this frame:
// lead's, which takes what the region's other controls leave of inner. A
// frame built on a measure that has since changed asks for another, so the
// status settles in the layout it is shown in; a region at rest asks for
// none.
func (b *band) room(c *ui.Context, lead ui.Element, inner, known float32) float32 {
	extras := float32(0)
	if b.built {
		extras = max(b.inner-b.known-lead.LayoutBounds().W, 0)
	}
	if d := extras - b.extras; !b.built || d > 0.5 || d < -0.5 {
		c.AnimationFrame()
	}
	*b = band{built: true, inner: inner, known: known, extras: extras}
	return inner - known - extras
}

// Only a conversation with turns has searchable content and activity.
func hasActions(cv *preview.Conversation) bool { return cv != nil && len(cv.Turns) > 0 }

// conversationActions are a conversation's own actions, size square: Find
// in it, then its session overview. They stay with the pane in a split.
func (a *App) conversationActions(c *ui.Context, cv *preview.Conversation, size float32) {
	if !hasActions(cv) {
		return
	}
	kit.IconButtonHint(c.Key("find"), icons.Search, i18n.T(c, "chat_search"), a.hint("conversation.find"), size, a.Messages.SearchOpenIn(cv.ID)).
		OnClick(func() { a.Messages.OpenSearch(cv.ID) })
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
	// shown is whether this frame built its button.
	shown bool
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
	o.observed = &copy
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

// sweepOverviews forgets sources the previous frame did not build.
func (a *App) sweepOverviews() {
	for id, o := range a.overviews {
		if !o.shown {
			delete(a.overviews, id)
			o.close()
			continue
		}
		// Release the old owner's inventory before mounting its successor.
		// During a fold the same body is still drawn. finishOverviews
		// releases it once, on the first frame without that body.
		if o.inPanel && (!a.ShowsPanelHost(o.host) || a.Panel.Active != overviewTab(o.host)) {
			composer.OverviewClosed(&o.state, o.observed)
		}
		o.shown = false
		o.inPanel = false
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

// mainHeader keeps conversation controls in the card. Each split
// pane has a separate header and owns the commands for its own session.
func (a *App) mainHeader(c *ui.Context) {
	slots := a.workspaceSlots()
	if slots.HideHeader || (a.Page != ConversationPage && !slots.ConversationHeader) {
		return
	}
	if a.standsAlone() {
		if cv := a.SelectedConversation(); showsWelcome(cv) && cv.Title == "" {
			return
		}
	}
	row := ui.Row(c.Key("main-header")).FillWidth().MinWidth(0).Height(mainHeaderHeight).Shrink(0).
		PaddingStart(16).PaddingEnd(14).Gap(4).AlignItems(ui.Center).ClipX()
	if slots.Close != nil {
		row.Bind(&a.workspaceHeaderPane)
		if row.Shortcut(CloseFocused.Mods, CloseFocused.Key) && !c.ShortcutRepeated() {
			a.closePageTab(c)
		}
	}
	row.Children(func() {
		ui.Row(c.Key("title")).Grow(1).Shrink(1).MinWidth(0).Height(mainHeaderHeight).AlignItems(ui.Center).ClipX().Children(func() { a.trail(c) })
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
			kit.MenuButton(c.Key("host-more"), "host-more-"+a.Host, func(b ui.Element) {
				kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", HeaderButton, false)
			}, func(m *kit.Menu) { a.hostMenu(c, m) }, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
		}
		if project := a.overviewProject(); a.Page == ProjectPage && project != nil {
			kit.MenuButton(c.Key("more"), "project-more", func(b ui.Element) {
				kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", HeaderButton, false)
			}, func(m *kit.Menu) { a.Sidebar.ProjectActions(c, m, project) }, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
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
	button := kit.IconButtonHint(c.Key("details"), icons.PanelRight, label, a.hint("panel.toggle"), size, shown).
		Disabled(!fitted || !a.hasDetails()).OnClick(a.togglePanel)
	if !button.IsDisabled() {
		kit.ShortcutBadge(c, button, a.panelHint)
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
	var title string
	var draw func(*ui.Context)
	switch {
	case a.extensionDetails():
		title = settings.DetailsTitle(c, a.Settings)
	case a.Page == HostPage && a.hasDeviceMonitor():
		title = i18n.T(c, "metrics_title")
	default:
		draw = a.workspaceSlots().DetailsHeader
	}
	if title == "" && draw == nil {
		return
	}
	ui.Row(c.Key("details-header")).FillWidth().MinWidth(0).Height(panelStripHeight).Shrink(0).PaddingX(14).
		Gap(4).AlignItems(ui.Center).ClipX().Bind(&a.panelHeaderPane).Children(func() {
		if draw != nil {
			draw(c)
			return
		}
		ui.Text(c, title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(theme.Of(c).Foreground)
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
		h, _ := a.hostPage()
		ui.Text(c, a.hostName(c, h.Name)).FontSize(kit.RowFont).SingleLine().Shrink(1).TextColor(p.Foreground)
		return
	}
	if a.Page == ProjectPage {
		label := i18n.T(c, "workspace_project")
		if project := a.overviewProject(); project != nil {
			label = project.Name
		}
		ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Shrink(1).TextColor(p.Foreground)
		return
	}
	if id := a.feature(); a.Page != ConversationPage && id != "" {
		f, _ := a.lookupFeature(id)
		label := i18n.T(c, f.Label)
		ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Shrink(1).TextColor(p.Foreground)
		return
	}
	if t := a.panes.Active; a.HasWorkspacePane(t.Kind) {
		if pane := a.workspacePane(t.Kind); pane.HeaderTitle != nil {
			pane.HeaderTitle(a, c, t.ID)
			return
		}
		ui.Text(c, a.paneTitle(c, t)).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.Foreground)
		return
	}
	cv := a.SelectedConversation()
	if cv == nil {
		ui.Text(c, cmp.Or(a.Settings.DisplayProductName(c.Locale()), i18n.T(c, "app"))).FontSize(kit.RowFont).SingleLine().TextColor(p.Foreground)
		return
	}
	pr := a.Data.ProjectHolding(cv)
	if pr == nil {
		ui.Text(c, sidebar.Title(c, cv)).FontSize(kit.RowFont).SingleLine().Shrink(1).TextColor(p.Foreground)
		return
	}
	chosen := -1
	items := []string{pr.Name, sidebar.Title(c, cv)}
	if ui.Breadcrumbs(c.Key("trail"), items, &chosen).Label(i18n.T(c, "projects")).Shrink(1).MinWidth(0).FontSize(14).Changed() && chosen == 0 {
		a.NavOpen = true
		a.Sidebar.Reveal(pr.ID)
	}
}

// dividerHeight is the height of the band's two short dividers, over the
// sidebar's edge and over the panel's: both in the title bar's border colour.
const dividerHeight = 16

func headerDivider(c *ui.Context) ui.Element {
	return ui.Box(c.Key("divider")).Absolute().Top((HeaderHeight-dividerHeight)/2).
		Size(1, dividerHeight).Background(theme.Of(c).WorkspaceBorder()).PassThrough()
}

// projectSwitcher selects a Files and Git workspace without moving the chat.
func (a *App) projectSwitcher(c *ui.Context, current *preview.Project) {
	p := theme.Of(c)
	target := a.ResourceTarget()
	shown := i18n.T(c, "shell_sessions")
	if current != nil {
		shown = current.Name
	} else if target.Project != "" {
		shown = i18n.T(c, "unavailable")
	}
	if target.Project == "" && len(a.Data.Projects) == 0 {
		ui.Text(c, shown).FontSize(kit.RowFont).SingleLine().PaddingX(6).Shrink(1).TextColor(p.MutedForeground)
		return
	}
	kit.MenuButton(c.Key("project"), "project-switch", func(b ui.Element) {
		kit.GhostLook(c, b, false).Row().Height(kit.StripTabHeight).Gap(4).PaddingX(6).MaxWidth(180).Shrink(0).Label(i18n.T(c, "projects")).Children(func() {
			ui.Text(c, shown).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.MutedForeground)
			ui.Icon(c, icons.ChevronDown).FontSize(kit.IconFont).Shrink(0).TextColor(p.MutedForeground)
		})
	}, func(m *kit.Menu) {
		if m.Item(i18n.T(c, "resource_follow_conversation")).Checked(target.Project == "").Chosen() {
			a.SetResourceTarget(ResourceTarget{})
		}
		if len(a.Data.Projects) > 0 {
			m.Separator()
		}
		for _, project := range a.Data.Projects {
			active := target.Node == project.Host && target.Project == project.ID
			item := m.Item(project.Name).Checked(active)
			hostName := project.Host[:min(len(project.Host), 8)]
			for _, host := range a.Data.Hosts {
				if host.ID == project.Host && host.Name != "" {
					hostName = a.hostName(c, host.Name)
					break
				}
			}
			if !a.RemoteHostsEnabled() {
				hostName = ""
			}
			if project.Offline {
				if hostName != "" {
					hostName += " · "
				}
				hostName += i18n.T(c, "resource_offline")
			}
			if hostName != "" {
				item.Trailing(hostName)
			}
			if item.Chosen() && !active {
				a.SetResourceTarget(ResourceTarget{Node: project.Host, Project: project.ID})
			}
		}
	}, kit.MenuOptions{At: ui.AnchorBottomStart, Self: ui.AnchorTopStart, MaxHeight: 320})
}
