package shell

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/device"
	"github.com/sailry/sailry-harness/internal/kernel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Assembly selects the optional pages, services, and translations for each window.
type Assembly struct {
	// DefaultPage selects the window's initial landing page (and pins it first
	// on the rail when registered as a visible workspace page). When empty,
	// HomePage falls back to ConversationPage when EnableProjects is true, or
	// the first registered visible workspace page.
	DefaultPage Page
	// EnableProjects enables the built-in Projects workspace (ConversationPage)
	// in the rail, navigation, search, and shortcuts. Opt-in via
	// modules/projects/desktop.Register.
	EnableProjects            bool
	WorkspacePages            []NativePage
	WindowModules             []kernel.Module
	SettingsPages             []settings.NativePage
	ExecutionSettings         []settings.ExecutionSettingFactory
	Permissions               []PermissionContribution
	ProjectWorkflows          []ProjectWorkflow
	PluginControlReplacements []PluginControlReplacement
	MetricContributions       []MetricContribution
	ProviderUI                func(*settings.State) ProviderUI
	TerminalRuntime           func(TerminalRuntimeHost) TerminalRuntimeBinding
	CitationRenderer          func(*ui.Context, *CitationView)
	ProjectOverviewRenderer   ProjectOverviewRenderer
	WelcomeRenderer           WelcomeRenderer
	WelcomeModalRenderer      WelcomeModalRenderer
	RailBottomSlots           []RailBottomSlot
	ConfigureThemeSources     func(*theme.SourceRegistry)
	ModelPickerHooks          *kit.ModelPickerHooks
	ModelPickerRenderer       kit.ModelPickerRenderer
	SSHHostInstall            bool
	// RequireDraftTarget requires a project for new workspace conversations.
	// Mounted conversations supply their own destination and send checks.
	RequireDraftTarget bool
	// DisableRemoteHosts keeps the local node but disables peer networking,
	// host management and monitoring. Existing assemblies default to enabled.
	DisableRemoteHosts bool
	// DisableDeviceManagement omits resource monitoring and process control
	// while retaining host connections, port forwarding and updates.
	DisableDeviceManagement bool
	Locales                 []fs.FS
	LocaleTransform         func(lang, key, value string) string
	panelResources          []panelRegistration
	workspacePanes          map[panes.Kind]*WorkspacePane
	composerEnd             []composer.EndControl
	composerDefaults        []composer.EndControl
	composerReferences      map[ComposerReference]bool
	entityReferences        []EntityReferenceProvider
	markdownBlocks          map[string]MarkdownBlockRenderer
	replyBlocks             map[string]ReplyBlockRenderer
	linkDecorations         map[string]linkDecorationEntry
	linkHandlers            linkHandlers
	appActions              appActionRegistry
}

// ComposerProviderTarget describes one model provider used by the active
// session, its team members, or its subagents for quota inspection.
type ComposerProviderTarget struct {
	Provider       string
	ProviderName   string
	ProviderRev    uint64
	Model          string
	Auth           protocol.Authentication
	Credential     *protocol.CredentialRef
	CredRev        uint64
	PluginPackage  string
	PluginProvider string
	Roles          []string
	Primary        bool
}

// ComposerMetricScope describes the active conversation and selected model
// channel when rendering composer context-bar metrics.
type ComposerMetricScope struct {
	Node           string
	Provider       string
	ProviderName   string
	ProviderRev    uint64
	Model          string
	Auth           protocol.Authentication
	Credential     *protocol.CredentialRef
	CredRev        uint64
	PluginPackage  string
	PluginProvider string
	TeamProviders  []ComposerProviderTarget
	Connected      bool
	Demo           bool
	HasMessages    bool
	Statistics     *protocol.ConversationStatistics
}

// MetricBinding belongs to one metric contributor in one window. Lead and
// Statistics produce composer context-bar metrics; Provider supplies Settings
// channel usage. Sync runs before layout; Close releases owned resources when
// the window closes.
type MetricBinding struct {
	Lead       func(*ui.Context, ComposerMetricScope) []conversation.Metric
	Statistics func(*ui.Context, ComposerMetricScope) []conversation.Metric
	Provider   func(*ui.Context, string, string) *settings.ChannelUsage
	Sync       func()
	Refresh    func(node string)
	Close      func()
}

// MetricContribution registers a window-scoped metric contributor in Assembly.
type MetricContribution struct {
	Bind func(WindowContext) MetricBinding
}

// PluginControlReplacement identifies an old official control provided by a
// native module in this assembly. It never reserves an ID in another package.
type PluginControlReplacement struct {
	Package string
	Slot    protocol.PluginUiSlot
	ID      string
}

// Module registers the contributions it supplies to a desktop assembly.
type Module func(*Assembly)

func Assemble(modules ...Module) Assembly {
	var assembly Assembly
	for _, register := range modules {
		register(&assembly)
	}
	return assembly
}

// OutputContext is bound to the conversation's execution Node. A native page
// may offer a persistent output destination without changing input references.
type OutputContext struct {
	App              *App
	OwnerNode        string
	Project, Session string
	Execute          func(protocol.Command, func(*ui.Context, protocol.Output, error))
	Report           func(*ui.Context, error)
}

// NativePage contributes a window-local rail destination and its content.
type NativePage struct {
	Page Page
	// HideRail exposes this route only through the shared sidebar and direct navigation.
	HideRail bool
	// StandaloneWithoutSidebar restores this page's own rail and navigation
	// when the shared conversation sidebar is not installed.
	StandaloneWithoutSidebar bool
	Feature                  Feature
	Render                   func(*ui.Context, *App)
	Usage                    protocol.FeatureUse
	// ReplacesLegacyViews also replaces the official LegacyPackage's non-navigation
	// workspace views and contributions. Package settings and history remain available.
	ReplacesLegacyViews bool
	// LegacyWorkspace is the replaced package's layout ID for a project resource page.
	LegacyWorkspace string
	// Bind returns a window-local frame callback. visible reports whether this
	// route is active in the live window, including between frames.
	Bind func(app *App, visible func() bool) func()
	// BindWindow supplies the live window's instance of this page. Render and
	// Workspace are the fallbacks when there is no live binding.
	BindWindow        func(WindowContext) WindowBinding
	OutputDestination func(*ui.Context, OutputContext)
	// OutputRoute samples the active page in the submitting window only.
	OutputRoute func(*App, protocol.NodeID, string) *protocol.ProjectOutputRoute
	// ArtifactAction contributes a control to the session assets panel.
	ArtifactAction func(*ui.Context, ArtifactContext)
	// SupportsDemo reports whether this page's WindowBinding handles Demo mode
	// using sample data without contacting a Node.
	SupportsDemo bool
	// Workspace supplies the slots around Render before layout, for pages
	// without a project Resource.
	Workspace func(*App) WorkspaceSlots
	// Resource shares a workspace panel tab's project and the shell's layout.
	Resource panel.Kind
	// CheckpointHistory requests older checkpoints for the shown workspace.
	CheckpointHistory bool
	BindWorkspace     panel.GitWorkspaceMount
	// RenderDetails and BindKeys are optional resource callbacks. The shell
	// calls them with the current workspace project when it is available.
	RenderDetails func(*ui.Context, *App, *panel.Project)
	BindKeys      func(*ui.Context, *panel.Project, ui.Element)
	// ExtensionDetails shares Settings' extension details in the right column.
	ExtensionDetails bool
}

// WindowContext is passed only to pages registered in this live window.
type WindowContext struct {
	// Kit is shared by page and metric bindings in this window, when configured.
	Kit     *kernel.Kit
	Context context.Context
	App     *App
	Visible func() bool
	// SidebarVisible reports whether this window displays the shared conversation
	// navigation; a contributor may keep its row projections current independently.
	SidebarVisible func() bool
	// ProjectsEnabled reports whether this assembly registered the Projects
	// workspace (Assembly.EnableProjects). Harness modules such as Reminders,
	// Scheduled Tasks, and Usage use this to hide project-specific filters and
	// fields in products that assemble without Projects (e.g., pure-Bot Work).
	ProjectsEnabled bool
}

// WindowBinding belongs to one registered page in one window. Sync runs
// before layout; Close releases whatever the page still owns at window close.
type WindowBinding struct {
	// OpenSubview selects a window-local destination for a page#subview welcome
	// shortcut. Return false for an unknown subview to keep the current page.
	OpenSubview func(string) bool
	// OpenSession lets a native workspace page claim sessions that belong to it
	// (such as Bot/Group desk chats) when opened from notifications, links, or
	// global session openers. Return true if this page handled the session.
	OpenSession func(node, sessionID string) bool
	Render      func(*ui.Context)
	Slots       func() WorkspaceSlots
	Sync        func()
	Close       func()
	// WelcomeTargets supplies draft destinations on the requested Node.
	WelcomeTargets func(*ui.Context, string) []WelcomeTarget
	// SidebarSections adds groups to the conversation sidebar above Pinned,
	// and NewSessionEntries adds items to New session's menu. Both are read
	// every frame on the UI thread, whichever page is shown; the shell shows
	// this page after a row's Open or an entry's Run. A row's page keeps the
	// conversation sidebar in place of its Navigation slot.
	SidebarSections   func(*ui.Context) []SidebarSection
	NewSessionEntries func(*ui.Context) []NewSessionEntry
	SessionMenuEntry  func(*ui.Context, sidebar.SessionMenuTarget) sidebar.SessionMenuEntry
	// ProjectRowBadge draws at the project row's end, giving way to its
	// actions under the pointer, and may describe its
	// decoration to assistive technology on the enclosing project row.
	ProjectRowBadge func(*ui.Context, *viewmodel.Project) string
	// ProjectMenuEntry contributes an action to the row's native context menu.
	ProjectMenuEntry func(*ui.Context, *viewmodel.Project) SidebarMenuEntry
	// RailUnread reports how many unread/attention items this page currently
	// displays so the left rail can show a consistent red dot. When non-nil,
	// it is the authoritative source for this page's rail dot (avoiding ghost
	// dots from stale notices); when nil, the rail falls back to unread
	// notices targeting this page.
	RailUnread func(*ui.Context) int
	// WorkspaceTarget optionally exposes the currently displayed native-page
	// item as a WorkspacePane target so dropping another session, bot, or
	// terminal onto this standalone page promotes it into a split workspace.
	WorkspaceTarget func() (panes.Target, bool)
}

// SidebarSection, SidebarSectionRow and NewSessionEntry are a native page's
// additions to the conversation sidebar.
type (
	SidebarSection           = sidebar.Section
	SidebarSectionRow        = sidebar.SectionRow
	SidebarSectionRowActions = sidebar.SectionRowActions
	SidebarMenuEntry         = sidebar.SessionMenuEntry
	NewSessionEntry          = sidebar.NewSessionEntry
)

// sidebarSections collects the live pages' sidebar groups, each row opening
// its page.
func (a *App) sidebarSections(c *ui.Context) []SidebarSection {
	var out []SidebarSection
	for _, page := range a.nativePages {
		binding, ok := a.nativeWindowBindings[page.Page]
		if !ok || binding.SidebarSections == nil || a.DemoOn() && !page.SupportsDemo {
			continue
		}
		target := page.Page
		var wrapRow func(SidebarSectionRow) SidebarSectionRow
		wrapRow = func(row SidebarSectionRow) SidebarSectionRow {
			open := row.Open
			drag := row.Drag
			row.Open = func() {
				if drag != nil && a.panes.Group(drag.Target) >= 0 && a.HasWorkspacePane(drag.Target.Kind) {
					a.OpenWorkspacePane(drag.Target.Kind, drag.Target.ID)
					return
				}
				if open != nil {
					open()
				}
				a.Navigate(target)
				a.sidebarPage = target
			}
			if add := row.Add; add != nil {
				row.Add = func() {
					add()
					a.Navigate(target)
					a.sidebarPage = target
				}
			}
			selected := row.Selected && a.Page == target
			if drag != nil && a.Page == ConversationPage && a.panes.Active == drag.Target {
				selected = true
			}
			row.Selected = selected
			if len(row.Children) > 0 {
				children := make([]SidebarSectionRow, len(row.Children))
				for j, child := range row.Children {
					children[j] = wrapRow(child)
				}
				row.Children = children
			}
			return row
		}
		for _, sec := range binding.SidebarSections(c) {
			rows := make([]SidebarSectionRow, len(sec.Rows))
			for i, row := range sec.Rows {
				rows[i] = wrapRow(row)
			}
			sec.Rows = rows
			if add := sec.Add; add != nil && !sec.AddInPlace {
				sec.Add = func() {
					add()
					a.Navigate(target)
					a.sidebarPage = target
				}
			}
			out = append(out, sec)
		}
	}
	return out
}

func (a *App) projectRowBadge(c *ui.Context, project *viewmodel.Project) string {
	var description string
	for _, page := range a.nativePages {
		binding := a.nativeWindowBindings[page.Page]
		if binding.ProjectRowBadge != nil && (!a.DemoOn() || page.SupportsDemo) {
			if label := binding.ProjectRowBadge(c, project); label != "" {
				if description != "" {
					description += ", "
				}
				description += label
			}
		}
	}
	return description
}

func (a *App) projectMenuActions(c *ui.Context, menu *ui.Menu, project *viewmodel.Project) {
	for _, page := range a.nativePages {
		binding := a.nativeWindowBindings[page.Page]
		if binding.ProjectMenuEntry == nil || a.DemoOn() && !page.SupportsDemo {
			continue
		}
		entry := binding.ProjectMenuEntry(c, project)
		if entry.Run != nil {
			menu.Item(entry.Label).OnClick(a.action(func() {
				a.Navigate(page.Page)
				a.sidebarPage = page.Page
				entry.Run()
			}))
		}
	}
}

// sessionMenuActions opens the contributing page in the window that owns this row.
func (a *App) sessionMenuActions(c *ui.Context, menu *ui.Menu, target sidebar.SessionMenuTarget) {
	for _, page := range a.nativePages {
		binding := a.nativeWindowBindings[page.Page]
		if binding.SessionMenuEntry == nil || a.DemoOn() && !page.SupportsDemo {
			continue
		}
		entry := binding.SessionMenuEntry(c, target)
		if entry.Run != nil {
			menu.Item(entry.Label).OnClick(a.action(func() {
				entry.Run()
				a.Navigate(page.Page)
			}))
		}
	}
}

// newSessionEntries collects the live pages' New session menu items, each
// showing its page after it runs.
func (a *App) newSessionEntries(c *ui.Context) []NewSessionEntry {
	var out []NewSessionEntry
	for _, page := range a.nativePages {
		binding, ok := a.nativeWindowBindings[page.Page]
		if !ok || binding.NewSessionEntries == nil || a.DemoOn() && !page.SupportsDemo {
			continue
		}
		target := page.Page
		for _, e := range binding.NewSessionEntries(c) {
			run := e.Run
			e.Run = func() {
				if run != nil {
					run()
				}
				a.Navigate(target)
			}
			out = append(out, e)
		}
	}
	return out
}

// WorkspaceSlots are a native page's current frame: the Shell places the
// navigation, details and header slots and owns their sizing and folding.
type WorkspaceSlots struct {
	PreferenceKey       string
	MinNavigationWidth  float32
	MinDetailsWidth     float32
	DefaultDetailsWidth float32
	// DefaultDetailsRatio sets the default right-panel width as a fraction of
	// the workspace area (0 < ratio < 1, e.g. 0.35 for 35%, 0.5 for 50%) until
	// the user drags the divider. Takes precedence over DefaultDetailsWidth.
	DefaultDetailsRatio float32
	DetailsLabel        string // i18n key or a localized label
	Navigation          func(*ui.Context)
	Details             func(*ui.Context)
	DetailsHeader       func(*ui.Context)
	// Tabs follow the page title in the window strip.
	// Conversations keep their title and actions with the messages.
	ConversationHeader bool
	// Set HeaderKey when Title, Tabs and Header bind their own changes.
	// Change it when replacing their owner or actions. An empty key keeps
	// snapshot behavior for modules that need each publication.
	HeaderKey string
	Tabs      func(*ui.Context)
	Title     func(*ui.Context)
	Header    func(*ui.Context)
	// HideHeader lets a full-page draft use the entire content card.
	HideHeader bool
	// WideDetails lets the details or a scoped right panel (PanelScope) share
	// the main area instead of keeping to a side column: it opens at half of
	// the workspace area and may be dragged past the usual maximum, as a
	// preview beside a conversation. DefaultDetailsWidth is then ignored.
	WideDetails bool
	// HideDetailsToggle omits the Shell header's details toggle without
	// affecting the details panel.
	HideDetailsToggle bool
	// Close handles the scoped Close Tab action, including when it is a no-op.
	Close func(*ui.Context)
	// PanelScope names the part of the page now shown, as one of its views
	// or the item it is open on. Module panel tabs belong to the scope they
	// were opened in, and each scope keeps its own right panel. Nil, or an
	// empty name, is the whole page's.
	PanelScope func() string
}

func (a *App) nativeWorkspacePageDefinition() *NativePage {
	page := a.nativePage(a.Page)
	if page == nil || page.Resource != "" {
		return nil
	}
	if page.Workspace == nil && a.activeWindowBinding().Slots == nil {
		return nil
	}
	return page
}

func (a *App) syncNativeWorkspace() {
	page := a.nativeWorkspacePageDefinition()
	if page == nil {
		a.nativeWorkspacePage, a.nativeWorkspace = "", WorkspaceSlots{}
		return
	}
	a.nativeWorkspacePage = page.Page
	var slots WorkspaceSlots
	if bound := a.activeWindowBinding(); bound.Slots != nil {
		slots = bound.Slots()
	} else {
		slots = page.Workspace(a)
	}
	a.nativeWorkspace = slots
	key := slots.PreferenceKey
	if key == "" {
		key = page.Feature.ID
	}
	width := slots.DefaultDetailsWidth
	if width == 0 && slots.DefaultDetailsRatio == 0 {
		width = 400
	}
	a.setPluginWorkspace(key, slots.MinNavigationWidth, slots.MinDetailsWidth, width, slots.DefaultDetailsRatio, slots.WideDetails)
}

func (a *App) installPages(assembly Assembly) {
	a.citationRenderer = assembly.CitationRenderer
	a.projectRenderer = assembly.ProjectOverviewRenderer
	a.workspacePanes = maps.Clone(assembly.workspacePanes)
	a.installComposerReferences(assembly)
	a.composerEnd = slices.Clone(assembly.composerEnd)
	a.Settings.HideMicrophone = !slices.ContainsFunc(a.composerEnd, func(c composer.EndControl) bool { return c.ID == composer.DictationID || c.ID == composer.VoiceChatID })
	a.installMarkdownBlocks(assembly)
	a.installLinkDecorations(assembly)
	a.installAppActions(assembly)
	a.installLinkHandlers(assembly)
	a.metricContributions = slices.Clone(assembly.MetricContributions)
	a.Sidebar.HideHosts = assembly.DisableRemoteHosts
	a.Settings.HideHosts = assembly.DisableRemoteHosts
	a.Settings.HideDeviceMetrics = assembly.DisableDeviceManagement || !device.Available
	a.sshHostInstall = assembly.SSHHostInstall && !assembly.DisableRemoteHosts
	a.translations = i18n.New(assembly.Locales...).WithTransform(assembly.LocaleTransform).WithProductName(a.Settings.DisplayProductName)
	pages := assembly.SettingsPages
	if a.Settings.HideMicrophone {
		pages = slices.DeleteFunc(slices.Clone(pages), func(p settings.NativePage) bool { return p.Section == settings.Dictation })
	}
	if assembly.DisableRemoteHosts {
		a.Settings.ConnectionActions = nil
		pages = slices.DeleteFunc(slices.Clone(pages), func(p settings.NativePage) bool { return p.Section == settings.Connections })
	}
	a.Settings.SetNativePages(pages)
	a.Settings.ExecutionSettings = settings.BindExecutionSettings(assembly.ExecutionSettings, settings.ExecutionSettingHost{Preview: a.Preview})
	if assembly.ProviderUI != nil && a.Settings.HasSection(settings.Providers) {
		a.ProviderUI = assembly.ProviderUI(a.Settings)
	}
	a.projectsEnabled = assembly.EnableProjects
	a.nativePages = nil
	if assembly.EnableProjects {
		convFeature := Feature{
			ID: string(ConversationPage), Icon: icons.Chat, Label: "projects", Fixed: true, DefaultPinned: true,
		}
		a.nativePages = append(a.nativePages, NativePage{Page: ConversationPage, Feature: convFeature})
	}
	if a.Preview {
		activity := Feature{ID: string(ActivityPage), Icon: icons.Grid, Label: "activity", DefaultPinned: true}
		a.nativePages = append(a.nativePages, NativePage{Page: ActivityPage, Feature: activity, Render: func(c *ui.Context, _ *App) {
			kit.Result(c, kit.ResultProps{Icon: activity.Icon, Title: i18n.T(c, activity.Label), SubTitle: i18n.T(c, "unavailable")}).Style(s.Grow(1), s.Justify(s.Center))
		}})
	}
	for _, p := range assembly.WorkspacePages {
		if p.StandaloneWithoutSidebar && !a.projectsEnabled {
			p.HideRail = false
		}
		if p.Page == "" || p.Feature.ID == "" || p.Render == nil && p.BindWindow == nil {
			panic(fmt.Sprintf("shell: native page %q requires a page ID, rail ID, and renderer", p.Page))
		}
		if a.hasPage(p.Page) {
			panic(fmt.Sprintf("shell: duplicate native page ID %q", p.Page))
		}
		if a.pageForFeature(p.Feature.ID) != nil {
			panic(fmt.Sprintf("shell: duplicate native page rail ID %q", p.Feature.ID))
		}
		a.nativePages = append(a.nativePages, p)
		if !a.Preview && p.Bind != nil {
			if sync := p.Bind(a, func() bool { return a.Page == p.Page && !a.DemoOn() }); sync != nil {
				a.nativePageSync = append(a.nativePageSync, sync)
			}
		}
	}
	a.defaultPage = ""
	if assembly.DefaultPage != "" && assembly.DefaultPage != ConversationPage {
		for i := range a.nativePages {
			if a.nativePages[i].Page == assembly.DefaultPage && !a.nativePages[i].HideRail {
				p := a.nativePages[i]
				p.Feature.Fixed = true
				p.Feature.DefaultPinned = true
				a.nativePages = slices.Delete(a.nativePages, i, i+1)
				a.nativePages = slices.Insert(a.nativePages, 0, p)
				a.defaultPage = p.Page
				break
			}
		}
	} else if assembly.DefaultPage == ConversationPage && assembly.EnableProjects {
		a.defaultPage = ConversationPage
	}
	if a.defaultPage == "" {
		for i := range a.nativePages {
			if !a.nativePages[i].HideRail {
				a.defaultPage = a.nativePages[i].Page
				break
			}
		}
	}
	a.features = a.mergeFeatureOrder(nil)
	for _, p := range a.nativePages {
		if !p.HideRail {
			a.unpinned[p.Feature.ID] = !p.Feature.DefaultPinned && !p.Feature.Fixed
		}
	}
	home := a.homePage()
	a.Page, a.before = home, home
	a.featurePrefsVersion++
}

func (a *App) nativePage(page Page) *NativePage {
	for i := range a.nativePages {
		if a.nativePages[i].Page == page {
			return &a.nativePages[i]
		}
	}
	return nil
}

func (a *App) pageForFeature(id string) *NativePage {
	for i := range a.nativePages {
		if a.nativePages[i].Feature.ID == id {
			return &a.nativePages[i]
		}
	}
	return nil
}

// ProjectOutputRoute snapshots optional placement metadata without introducing
// a visible reference or changing the prompt. The receiver rechecks scope.
func (a *App) ProjectOutputRoute(node protocol.NodeID, project protocol.ProjectID) *protocol.ProjectOutputRoute {
	if a == nil || a.DemoOn() || node == (protocol.NodeID{}) || project == (protocol.ProjectID{}) {
		return nil
	}
	for _, page := range a.nativePages {
		if page.OutputRoute != nil {
			if route := page.OutputRoute(a, node, project.String()); route != nil && route.Project == project.String() {
				copy := *route
				return &copy
			}
		}
	}
	return nil
}

// OutputDestinations returns only the controls contributed by installed pages.
func (a *App) OutputDestinations(context OutputContext) func(*ui.Context) {
	if a == nil {
		return nil
	}
	context.App = a
	for _, page := range a.nativePages {
		if page.OutputDestination != nil {
			return func(c *ui.Context) {
				for _, page := range a.nativePages {
					if render := page.OutputDestination; render != nil {
						render(c, context)
					}
				}
			}
		}
	}
	return nil
}

// NativePageEnabled reports whether the assembly contributed this page.
func (a *App) NativePageEnabled(p Page) bool { return a.nativePage(p) != nil }

// RemoteHostsEnabled reports whether this window supports host management.
func (a *App) RemoteHostsEnabled() bool {
	return a != nil && (a.Sidebar == nil || !a.Sidebar.HideHosts)
}

// DeviceManagementEnabled reports whether this window can inspect system
// resources and control processes on a host.
func (a *App) DeviceManagementEnabled() bool {
	return device.Available && a.RemoteHostsEnabled() && (a.Settings == nil || !a.Settings.HideDeviceMetrics)
}

// SSHHostInstallEnabled reports whether the assembly enables SSH host installation.
func (a *App) SSHHostInstallEnabled() bool { return a != nil && a.sshHostInstall }

func (a *App) ReplacesLegacyViews(packageName string) bool {
	for _, page := range a.nativePages {
		if packageName != "" && page.Feature.LegacyPackage == packageName {
			return page.ReplacesLegacyViews
		}
	}
	return false
}

func (a *App) activeWindowBinding() WindowBinding {
	page := a.nativePage(a.Page)
	if a.DemoOn() && (page == nil || !page.SupportsDemo) {
		return WindowBinding{}
	}
	return a.nativeWindowBindings[a.Page]
}

// BindWindow supplies the live context after the window's services are ready.
// Fixture windows never acquire live resources.
func (a *App) BindWindow(ctx context.Context) {
	a.BindWindowWithKit(ctx, nil)
}

// BindWindowWithKit makes the live window's services available to each binding.
// The caller owns the kit and closes it after the bindings have been released.
func (a *App) BindWindowWithKit(ctx context.Context, kit *kernel.Kit) {
	if a.Preview || a.windowBound {
		return
	}
	a.windowBound = true
	for _, page := range a.nativePages {
		if page.BindWindow == nil {
			continue
		}
		if a.nativeWindowBindings == nil {
			a.nativeWindowBindings = make(map[Page]WindowBinding)
		}
		supportsDemo := page.SupportsDemo
		targetPage := page.Page
		a.nativeWindowBindings[targetPage] = page.BindWindow(WindowContext{
			Kit:     kit,
			Context: ctx,
			App:     a,
			Visible: func() bool {
				return ctx.Err() == nil && a.windowBound && a.Page == targetPage && (supportsDemo || !a.DemoOn())
			},
			SidebarVisible: func() bool {
				return ctx.Err() == nil && a.windowBound && (supportsDemo || !a.DemoOn()) && a.showsConversationNavigation()
			},
			ProjectsEnabled: a.projectsEnabled,
		})
	}
	for _, contribution := range a.metricContributions {
		if contribution.Bind == nil {
			continue
		}
		a.metricBindings = append(a.metricBindings, contribution.Bind(WindowContext{
			Kit:     kit,
			Context: ctx,
			App:     a,
			Visible: func() bool {
				return ctx.Err() == nil && a.windowBound && !a.DemoOn()
			},
			ProjectsEnabled: a.projectsEnabled,
		}))
	}
}

// CloseWindowBindings releases the per-window callbacks registered by BindWindow.
func (a *App) CloseWindowBindings() {
	a.modelSelections.Cancel()
	for _, entry := range a.overviews {
		entry.close()
	}
	a.overviews = nil
	a.windowBound = false
	a.closeAppActions()
	a.closeWorkspaceOverlay()
	bindings := a.nativeWindowBindings
	a.nativeWindowBindings = nil
	metrics := a.metricBindings
	a.metricBindings = nil
	a.linkHandlers = nil
	a.nativeWorkspacePage, a.nativeWorkspace = "", WorkspaceSlots{}
	for _, page := range a.nativePages {
		if close := bindings[page.Page].Close; close != nil {
			close()
		}
	}
	for _, binding := range metrics {
		if binding.Close != nil {
			binding.Close()
		}
	}
}

// SyncNativePages delivers shared live state to the installed page controllers
// and metric contributors.
func (a *App) SyncNativePages() {
	for _, sync := range a.nativePageSync {
		sync()
	}
	if len(a.nativeWindowBindings) != 0 {
		for _, page := range a.nativePages {
			if sync := a.nativeWindowBindings[page.Page].Sync; sync != nil {
				sync()
			}
		}
	}
	for _, binding := range a.metricBindings {
		if binding.Sync != nil {
			binding.Sync()
		}
	}
}

// MetricLead returns the context-bar lead metrics contributed by bound native
// modules for the active composer scope.
func (a *App) MetricLead(c *ui.Context, scope ComposerMetricScope) []conversation.Metric {
	var metrics []conversation.Metric
	for _, binding := range a.metricBindings {
		if binding.Lead != nil {
			metrics = append(metrics, binding.Lead(c, scope)...)
		}
	}
	return metrics
}

// MetricStatistics returns the context-bar statistics metric groups contributed
// by bound native modules for the active composer scope, one group per contributor.
func (a *App) MetricStatistics(c *ui.Context, scope ComposerMetricScope) [][]conversation.Metric {
	var groups [][]conversation.Metric
	for _, binding := range a.metricBindings {
		if binding.Statistics == nil {
			continue
		}
		if group := binding.Statistics(c, scope); len(group) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

// ProviderUsage returns the first native channel usage summary contributed for
// the given Node and provider ID, or nil when none applies.
func (a *App) ProviderUsage(c *ui.Context, node, channel string) *settings.ChannelUsage {
	for _, binding := range a.metricBindings {
		if binding.Provider == nil {
			continue
		}
		if usage := binding.Provider(c, node, channel); usage != nil {
			return usage
		}
	}
	return nil
}

// RefreshProviderUsage asks all bound metric contributors to immediately
// refresh cached provider usage for node.
func (a *App) RefreshProviderUsage(node string) {
	for _, binding := range a.metricBindings {
		if binding.Refresh != nil {
			binding.Refresh(node)
		}
	}
}

// NativePageUsage returns the counter declared by the current native page.
func (a *App) NativePageUsage() protocol.FeatureUse {
	if page := a.nativePage(a.Page); page != nil {
		return page.Usage
	}
	return ""
}

// ResourceKind identifies the workspace view used by the current page.
func (a *App) ResourceKind() panel.Kind { return a.paged() }

// ResourceCheckpointHistory reports whether this view needs checkpoint history.
func (a *App) ResourceCheckpointHistory() bool {
	page := a.nativePage(a.Page)
	return page != nil && page.Resource != "" && page.CheckpointHistory
}

// ProjectsEnabled reports whether the assembly registered the Projects workspace.
func (a *App) ProjectsEnabled() bool { return a.projectsEnabled }

func (a *App) hasPage(p Page) bool {
	switch p {
	case ConversationPage, ProjectPage:
		return a.projectsEnabled
	case HostPage:
		return a.RemoteHostsEnabled()
	case SettingsPage, PluginPage:
		return true
	default:
		return a.nativePage(p) != nil
	}
}

// RevealResourceFile returns the navigation callback for a file already opened
// in the shared workspace. Without a Files resource, the action is unavailable.
func (a *App) RevealResourceFile() func(string) {
	for _, p := range a.nativePages {
		if p.Resource == panel.Files {
			return func(string) { a.Navigate(p.Page) }
		}
	}
	return nil
}
