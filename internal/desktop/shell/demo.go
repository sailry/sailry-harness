package shell

import (
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Demo mode (Settings, Experimental) shows the demo conversations in place of
// the window's own, through the same sidebar, transcript, composer and panel.
// The window keeps two stages, the conversations and everything that belongs
// to them: its own and the demo's. One is on the App's fields, where the
// views read it, and the other waits in demoMode. The window's own stage is
// back on the fields while the controller's frame hooks run and while the
// window state is saved, so the controller projects, prunes and saves what
// it always does and never sees the demo. The demo's actions are the
// preview's: they change the demo's memory and reach no Node.

// stage is the conversations a window shows and the state that belongs to
// them.
type stage struct {
	data       *viewmodel.Data
	sidebar    *sidebar.State
	messages   *conversation.State
	panel      *panel.State
	projects   *panel.Projects
	drafts     map[string]*composer.State
	children   map[string][]conversation.Turn
	panes      workspace
	panels     conversationPanels
	panelOpen  bool
	panelWidth float32
	shown      string
	overview   *ProjectOverview
	resource   ResourceTarget
}

// demoMode is the demo while it shows: the stage that waits, the language
// the demo was written in, and the usage the demo counts.
type demoMode struct {
	parked stage
	locale string
	usage  *preview.Usage
	// under is set while the window's own stage is back on the fields
	// (underneath).
	under bool
	// data is the demo's dataset, which DemoConversation reads, and messages
	// its transcripts' state, which DemoReveal scrolls.
	data     *viewmodel.Data
	messages *conversation.State
}

func (a *App) onStage() stage {
	return stage{data: a.Data, sidebar: a.Sidebar, messages: a.Messages, panel: a.Panel, projects: a.Projects,
		drafts: a.drafts, children: a.children, panes: a.panes, panels: a.panels, panelOpen: a.PanelOpen,
		panelWidth: a.PanelWidth, shown: a.shown, overview: a.overview, resource: a.resourceTarget}
}

func (a *App) setStage(s stage) {
	a.Data, a.Sidebar, a.Messages, a.Panel, a.Projects = s.data, s.sidebar, s.messages, s.panel, s.projects
	a.drafts, a.children, a.panes, a.panels = s.drafts, s.children, s.panes, s.panels
	a.PanelOpen, a.PanelWidth, a.shown, a.overview = s.panelOpen, s.panelWidth, s.shown, s.overview
	a.resourceTarget = s.resource
}

// Demo reports whether the window shows the demo conversations.
func (a *App) Demo() bool { return a.demo != nil && !a.demo.under }

// DemoOn reports whether the demo is on. Unlike Demo it also answers while
// the window's own stage is back on the fields, as in the controller's frame
// hooks: what the user does then is still done in the demo.
func (a *App) DemoOn() bool { return a.demo != nil }

// DemoConversation is the demo's conversation of that ID, nil without the
// demo. Unlike Demo it also answers while the window's own stage is back on
// the fields: the controller's frame hooks keep what it mounted over a demo
// conversation (Hooks.DemoConversation) for as long as the demo has it.
func (a *App) DemoConversation(id string) *viewmodel.Conversation {
	if a.demo == nil || a.demo.data == nil {
		return nil
	}
	return a.demo.data.Find(id)
}

// DemoReveal scrolls the demo's transcript of that conversation to the turn
// at index; nothing without the demo. Like DemoConversation it also answers
// while the window's own stage is back on the fields, where a package
// mounted over a demo conversation asks for it.
func (a *App) DemoReveal(id string, index int) {
	if a.demo == nil || a.demo.messages == nil {
		return
	}
	a.demo.messages.List(id).ScrollTo(index, ui.Center)
}

// DemoUsage is the usage the demo counts, which the Usage page reads while
// the demo shows; nil without the demo. Unlike Demo it also answers while
// the window's own stage is back on the fields.
func (a *App) DemoUsage() *preview.Usage {
	if a.demo == nil {
		return nil
	}
	return a.demo.usage
}

// demoLocale is the language the demo is written in, "" without the demo.
func (a *App) demoLocale() string {
	if a.demo == nil {
		return ""
	}
	return a.demo.locale
}

// sampled reports whether the conversations shown are sample data, whose
// actions stay in memory: the preview's, or the demo's.
func (a *App) sampled() bool { return a.Preview || a.Demo() }

// syncDemo follows the Demo mode setting at the start of a frame: it puts
// the demo on the window or takes it off, and writes the demo again in the
// window's language when that changed.
func (a *App) syncDemo(c *ui.Context) {
	on, locale := a.Settings.Model.DemoMode, i18n.Match(c.Locale())
	changed := false
	if a.demo != nil && (!on || a.demo.locale != locale) {
		a.setStage(a.demo.parked)
		a.demo, changed = nil, true
	}
	if on && a.demo == nil {
		a.enterDemo(locale)
		changed = true
	}
	kit.SetDemo(c, a.demo != nil)
	if changed && a.Hooks.DemoChanged != nil {
		a.underneath(a.Hooks.DemoChanged)
	}
	if a.demo == nil {
		return
	}
	// What is the window's rather than the conversations' stays its own: the
	// hosts, the performance indicator and the message display.
	own := a.demo.parked
	a.Data.Hosts = own.data.Hosts
	a.Sidebar.Metrics = own.sidebar.Metrics
	a.Messages.CompactDisplay = own.messages.CompactDisplay
	// A conversation made in the demo answers as the others do.
	preview.DemoReplies(a.Data, a.demo.locale)
}

// enterDemo parks the window's stage and shows a new demo.
func (a *App) enterDemo(locale string) {
	own := a.onStage()
	host := a.Host
	for _, h := range own.data.Hosts {
		if h.Local {
			host = h.ID
			break
		}
	}
	d := preview.Demo(locale, host)
	a.demo = &demoMode{parked: own, locale: locale, usage: preview.DemoUsage(d, locale, time.Now)}
	side := sidebar.New(d, preview.DemoStart)
	side.Sort = own.sidebar.Sort
	side.HideHosts = own.sidebar.HideHosts
	side.Preview = true
	side.Sample = sidebar.Sample{Overview: a.demoProject, OpenHost: a.OpenHost}
	shown := panel.New(d.Workspace)
	shown.Demo = true
	shown.ShortcutBinding = a.panelShortcutBinding
	shown.SetResources(own.panel.ResourceList())
	side.Sample.NewTerminal = a.sampleTerminalAction(shown)
	a.demo.data = d
	// A reply's links to the demo's files and pictures show as their cards.
	messages := conversation.New()
	messages.Embed = func(session, dest, _ string, image bool) (conversation.Embed, bool) {
		return preview.Embed(d.Find(session), dest, image)
	}
	messages.OpenLink = a.sampleLink
	a.demo.messages = messages
	a.setStage(stage{data: d, sidebar: side, messages: messages, panel: shown,
		projects: panel.NewProjects(d.Workspace), drafts: map[string]*composer.State{}, panelWidth: own.panelWidth})
	for id, draft := range preview.DemoDrafts(locale) {
		comp := a.Composer(id)
		comp.Draft, comp.Attachments = draft.Text, draft.Attachments
	}
}

// demoProject shows a demo project's page with its own in-memory actions.
func (a *App) demoProject(pr *viewmodel.Project) {
	actions := ProjectActions{
		NewSession: func(pr *viewmodel.Project) { a.Sidebar.NewSession(pr) },
		OpenSession: func(cv *viewmodel.Conversation, done func(bool)) {
			cv.Archived = false
			a.OpenConversation(cv.ID)
			done(true)
		},
	}
	actions.NewTerminal = a.Sidebar.Sample.NewTerminal
	a.OpenProject(pr, actions)
}

func (a *App) sampleTerminalAction(state *panel.State) func(*viewmodel.Project) {
	if !state.Offers(panel.Terminal) || !a.HasWorkspacePane(panes.Terminal) {
		return nil
	}
	return func(pr *viewmodel.Project) { a.sampleWorkspaceTerminal(pr.ID) }
}

// underneath runs f over the window's own stage, the demo waiting meanwhile:
// the controller's frame hooks and the saved window state.
func (a *App) underneath(f func()) {
	if a.demo == nil || a.demo.under {
		f()
		return
	}
	demo := a.onStage()
	a.setStage(a.demo.parked)
	a.demo.under = true
	defer func() {
		a.demo.under = false
		a.demo.parked = a.onStage()
		a.setStage(demo)
	}()
	f()
}

// Prefs returns the app's preferences as they are now. They are the window's
// own: the demo's panels and panes are never saved.
func (a *App) Prefs() Prefs {
	var p Prefs
	a.underneath(func() { p = a.prefs() })
	return p
}

// sampleComposer is what the composer of a sample conversation is offered:
// the preview's, or the demo's with its own models. Optional connection
// categories appear only when this window's assembly registered them.
func (a *App) sampleComposer(cv *viewmodel.Conversation, comp *composer.State) *composer.Context {
	var ctx *composer.Context
	if a.Demo() {
		ctx = preview.DemoComposer(a.Data, cv, comp.Worktree)
	} else {
		ctx = preview.Composer(a.Data, cv, comp.Worktree)
	}
	if !a.RemoteHostsEnabled() {
		ctx.Hosts = nil
		for i := range ctx.References {
			ref := &ctx.References[i]
			if ref.ID == "context" {
				ref.Children = slices.DeleteFunc(ref.Children, func(child composer.Reference) bool { return child.ID == "host" })
			}
		}
		ctx.References = slices.DeleteFunc(ctx.References, func(ref composer.Reference) bool { return ref.ID == "context" && len(ref.Children) == 0 })
	}
	if !a.HasComposerReference(ComposerReferenceDatabases) || !a.HasComposerReference(ComposerReferenceSSH) {
		ctx.References = slices.DeleteFunc(ctx.References, func(ref composer.Reference) bool {
			if ref.Kind != composer.Page || ref.Group != "reference_group_connections" {
				return false
			}
			switch ref.ID {
			case "databases":
				return !a.HasComposerReference(ComposerReferenceDatabases)
			case "ssh":
				return !a.HasComposerReference(ComposerReferenceSSH)
			default:
				return false
			}
		})
	}
	return ctx
}

// sampleAttach opens the window's file picker for a sample conversation's
// Add attachment, on the sample tree of this device: the conversation's
// project directory first, where the tree holds it. The chosen files become
// the draft's cards with the tree's sizes; nothing is read or sent.
func (a *App) sampleAttach(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State, act composer.Actions) {
	pr := a.Data.ProjectHolding(cv)
	host := a.Host
	if pr != nil {
		host = pr.Host
	}
	for _, h := range a.Data.Hosts {
		if h.Local {
			host = h.ID
			break
		}
	}
	initial := ""
	if pr != nil && pr.Host == host {
		initial = pr.Path
	}
	a.Sidebar.ChooseFiles(c, host, initial, func(paths []string) {
		before := len(comp.Attachments)
		comp.AttachPaths(c, paths, act)
		if catalog := a.Sidebar.Catalog(host); catalog != nil {
			for _, added := range comp.Attachments[before:] {
				added.Size = int64(catalog.Size(added.Path))
			}
		}
	})
}

// sampleLink opens a link or a file path of a sample conversation's content
// (conversation.State.OpenLink), the preview's or the demo's. A web address
// opens a browser tab of the right panel, which loads nothing, and in the
// system browser with the platform modifier; a file of the conversation
// opens its preview in the right panel in either case, as sample paths name
// nothing on this device. Mail, session and other links open nothing.
func (a *App) sampleLink(c *ui.Context, session, link string) bool {
	link = strings.TrimSpace(link)
	if strings.HasPrefix(link, "#") {
		return false
	}
	if target, err := url.Parse(link); err == nil && target.Scheme != "" {
		switch {
		case target.Scheme == "sailry-knowledge":
			a.OpenKnowledge(c, session, link)
		case target.Scheme != "http" && target.Scheme != "https", target.Host == "", target.User != nil:
		case conversation.External(c), !a.Panel.Offers(panel.Browser):
			c.OpenURL(link)
		default:
			a.RevealConversationPanel()
			a.Panel.Browse(link)
		}
		return true
	}
	if e, ok := preview.Embed(a.Data.Find(session), link, false); ok && e.File != nil {
		a.RevealConversationPanel()
		a.Panel.ShowArtifact(*e.File)
	}
	return true
}
