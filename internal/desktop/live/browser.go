package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/docviewer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// browserState is the window's browser: one WebView per panel browser tab,
// the controller side of each Node's browser calls, and the sandboxed
// document views. Everything but serving runs on MyGo's main thread.
type browserState struct {
	window          *mygo.Window
	available       bool
	tabs            map[string]*browserTab
	watching        bool
	watchTimer      *time.Timer
	serving         map[*Runtime]context.CancelFunc
	documents       map[string]*documentView
	docServer       *docviewer.Server
	docServerFailed bool
	docViews        map[string]*richDocView
	docFailed       map[string]string
	docSeen         map[string]bool
	docDigests      map[string]cachedDocDigest
	sources         map[string]documentSource
	// drafts are the unsent form answers of document revisions, by form,
	// kept while the app runs so a reloaded page restores them.
	drafts map[documentDraftKey]map[string]json.RawMessage
	// sent are the forms of document revisions whose answers were sent or
	// are being sent. A reloaded page forgets its own record, so this one
	// keeps a form from sending its answers twice.
	sent map[documentDraftKey]map[string]bool
	// persistent is whether the open pages keep their website data.
	persistent bool
	// elements counts the elements picked for a conversation, for their names.
	elements int
}

// browserTab is a panel browser tab's page. node and conversation name the
// conversation the tab was opened in, whose agent may drive it. source, when
// non-nil, binds the tab to a mounted conversation's scoped panel.
type browserTab struct {
	id           uint64
	node         protocol.NodeID
	conversation string
	source       *conversationResourceSource
	url, title   string
	// loading is set from the start of a navigation until it finishes, fails
	// or is stopped; failure is the i18n key of what failed, "" otherwise.
	loading       bool
	failure       string
	failureDetail string
	started       time.Time // when loading was set last
	background    bool
	back, forward bool
	view          *mygo.WebView
	// pick is the element selection under way in the page, nil without one.
	pick *browserPick
}

// begin marks the start of a navigation.
func (tab *browserTab) begin() {
	tab.loading, tab.failure, tab.failureDetail, tab.started = true, "", "", time.Now()
}

// failed reports whether the tab's page failed to load.
func (tab *browserTab) failed() bool { return tab.failure != "" }

func (tab *browserTab) syncLocation(page *mygo.Page) bool {
	back, forward := page.CanGoBack(), page.CanGoForward()
	changed := tab.back != back || tab.forward != forward
	tab.back, tab.forward = back, forward
	if address := page.URL(); !tab.failed() && address != tab.url && browserAddress(address) {
		tab.url = address
		tab.endPick()
		changed = true
	}
	return changed
}

// MyGo exposes document commits, but no event for same-document URL and
// history changes. Read the native state even when the tab is not mounted.
func (r *Runtime) watchBrowserNavigation() {
	state := r.browser
	if state.watching {
		return
	}
	state.watching = true
	if state.watchTimer != nil {
		state.watchTimer.Stop()
	}
	state.watchTimer = time.AfterFunc(250*time.Millisecond, func() {
		if r.ctx.Err() != nil {
			return
		}
		mygo.RunOnMain(func() {
			state.watching = false
			if r.ctx.Err() != nil || r.browser != state || state.window.IsDestroyed() {
				return
			}
			watching, changed := false, false
			for _, tab := range state.tabs {
				if tab.view == nil || tab.view.IsDestroyed() {
					continue
				}
				watching = true
				page := tab.view.Page()
				// Give a requested navigation time to start before reading
				// back the previous page. A same-document step may never load.
				if page.IsLoading() || tab.loading && time.Since(tab.started) <= time.Second {
					continue
				}
				if tab.syncLocation(page) || tab.loading {
					changed = true
				}
				tab.loading = false
			}
			if changed {
				r.wake()
			}
			if watching {
				r.watchBrowserNavigation()
			}
		})
	})
}

func (r *Runtime) bindPanelBrowser() {
	if !browserToolsCompiled {
		return
	}
	r.browserPanel = true
	r.App.Panel.SetCreateResource(func(panel.Kind) bool {
		if r.browser != nil {
			return false
		}
		r.Report(pluginNativeFault(protocol.ErrorCodeUnavailable, "browser page is unavailable"))
		return true
	})
	r.nativeWindowResources = append(r.nativeWindowResources, nativeWindowResource{
		beforeFrame: r.browserFrame,
		close:       r.closePanelBrowser,
	})
}

// SetWebViewWindow supplies the shared native window for documents and any
// registered browser tabs. Without it both keep their fallbacks.
func (r *Runtime) SetWebViewWindow(window *mygo.Window) {
	if r.parent != nil || window == nil {
		return
	}
	avail := mygo.WebViewAvailable()
	r.browser = &browserState{window: window, available: avail, documents: map[string]*documentView{}, docViews: map[string]*richDocView{}, docFailed: map[string]string{}, docDigests: map[string]cachedDocDigest{}, sources: map[string]documentSource{},
		drafts: map[documentDraftKey]map[string]json.RawMessage{}, sent: map[documentDraftKey]map[string]bool{}}
	r.browserAvailable.Store(avail)
	if r.browserPanel {
		r.browser.tabs = make(map[string]*browserTab)
		r.browser.serving = make(map[*Runtime]context.CancelFunc)
		r.browser.persistent = r.browserPersistent()
		r.App.Panel.BrowserActions = &panel.BrowserActions{View: r.browserView, Page: r.browserPage, Navigate: r.browserNavigate,
			Back: func(id string) { r.browserStep(id, -1) }, Forward: func(id string) { r.browserStep(id, 1) }, Reload: func(id string) { r.browserStep(id, 0) },
			Stop: r.browserStop, Pick: r.browserPickToggle, Inspect: r.browserInspect, Settings: r.browserSettings, Release: r.releaseBrowserTab}
	}
	r.App.Panel.SetDocumentView(r.sessionDocumentView)
	if r.attachments != nil && r.attachments.native.DocumentView == nil {
		actions := r.attachments.native
		actions.DocumentView = r.documentView
		r.SetNativeFileActions(actions)
	}
	r.wake()
}

// browserAddress reports whether a browser tab may load an address: HTTP or
// HTTPS without embedded credentials.
func browserAddress(address string) bool {
	target, err := url.Parse(address)
	return err == nil && (target.Scheme == "http" || target.Scheme == "https") && target.Host != "" && target.User == nil
}

// browserFrame serves the browser calls of the local and bound Nodes,
// releases closed tabs, and moves open pages when persistence changes.
func (r *Runtime) browserFrame() {
	state := r.browser
	if state == nil {
		return
	}
	if !r.App.Panel.RegisteredResource(panel.Browser) {
		r.closePanelBrowser()
		return
	}
	r.App.Panel.PruneBrowserChrome(r.App.HasPanelTab)
	owners := []*Runtime{r}
	for _, bound := range r.bindings {
		owners = append(owners, bound)
	}
	for owner, cancel := range state.serving {
		if !state.available || !slices.Contains(owners, owner) {
			cancel()
			delete(state.serving, owner)
		}
	}
	if state.available {
		for _, owner := range owners {
			if state.serving[owner] != nil {
				continue
			}
			ctx, cancel := context.WithCancel(owner.ctx)
			if !owner.async(func() {
				_ = owner.controller.ServeBrowser(ctx, func(ctx context.Context, call protocol.BrowserCall) protocol.BrowserResult {
					return r.executeBrowserCall(ctx, owner, call)
				})
			}) {
				cancel()
				continue
			}
			state.serving[owner] = cancel
		}
	}
	for id, tab := range state.tabs {
		open := panel.Tab{Kind: panel.Browser, ID: id}
		switch {
		case !r.App.HasPanelTab(open):
			// A page stays with its tab in any conversation's panel.
			r.releaseBrowserTab(id)
		case tab.source != nil && tab.source.retired:
			r.dropBrowserTab(tab.id)
		case !slices.Contains(r.App.Panel.Tabs, open), tab.source != nil && !tab.source.alive():
			// Its conversation left the screen and keeps the page: the
			// selection ends, as the reference's does with its browser's view.
			tab.endPick()
		}
	}
	if persistent := r.browserPersistent(); persistent != state.persistent {
		state.persistent = persistent
		for _, tab := range state.tabs {
			if tab.view == nil {
				continue
			}
			tab.endPickForDestroy()
			tab.view.Destroy()
			tab.view, tab.back, tab.forward = nil, false, false
			if err := r.browserLoad(tab, tab.url); err != nil {
				r.Report(err)
			}
		}
	}
}

func (r *Runtime) releaseBrowserTab(id string) {
	if state := r.browser; state != nil {
		if tab := state.tabs[id]; tab != nil {
			delete(state.tabs, id)
			view := tab.view
			tab.view = nil
			tab.endPick()
			if view != nil && !view.IsDestroyed() {
				view.Destroy()
			}
		}
	}
}

func (r *Runtime) closeDocuments() {
	r.browserAvailable.Store(false)
	if state := r.browser; state != nil {
		for id, doc := range state.documents {
			doc.close()
			delete(state.documents, id)
		}
		for id, doc := range state.docViews {
			doc.close()
			delete(state.docViews, id)
		}
		if state.docServer != nil {
			_ = state.docServer.Close()
			state.docServer = nil
		}
		state.docServerFailed = false
		clear(state.docFailed)
		clear(state.docSeen)
		clear(state.docDigests)
		clear(state.sources)
		clear(state.drafts)
		clear(state.sent)
	}
}

func (r *Runtime) pruneBrowserSources(keep map[string]bool) {
	if r.browser == nil {
		return
	}
	for id, src := range r.browser.sources {
		if r.browser.documents[id] != nil || keep[id] {
			continue
		}
		delete(r.browser.sources, id)
		if src.owner != nil && src.owner.workspace != nil {
			for _, project := range src.owner.workspace.projects {
				delete(project.documents, id)
			}
		}
	}
}

func (r *Runtime) closePanelBrowser() {
	if state := r.browser; state != nil {
		if state.watchTimer != nil {
			state.watchTimer.Stop()
			state.watchTimer = nil
		}
		for _, cancel := range state.serving {
			cancel()
		}
		clear(state.serving)
		for id := range state.tabs {
			r.releaseBrowserTab(id)
		}
	}
}

// bindBrowserTab assigns the explicit owner of a newly created browser tab
// before navigation starts. Once assigned, the tab keeps its first owner.
func (r *Runtime) bindBrowserTab(id string, node protocol.NodeID, conversation string, source *conversationResourceSource) *browserTab {
	state := r.browser
	if state == nil {
		return nil
	}
	if existing := state.tabs[id]; existing != nil {
		if existing.node != node || existing.conversation != conversation || existing.source != source {
			return nil
		}
		return existing
	}
	number, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return nil
	}
	if state.tabs == nil {
		state.tabs = make(map[string]*browserTab)
	}
	tab := &browserTab{id: number, node: node, conversation: conversation, source: source}
	state.tabs[id] = tab
	return tab
}

// browserTabFor is a panel browser tab's page state, made on first use for
// the conversation selected then.
func (r *Runtime) browserTabFor(id string) *browserTab {
	state := r.browser
	if state == nil {
		return nil
	}
	if tab := state.tabs[id]; tab != nil {
		return tab
	}
	if r.App.Page != shell.ConversationPage {
		open := panel.Tab{Kind: panel.Browser, ID: id}
		if !slices.Contains(r.App.Panel.Tabs, open) {
			return nil
		}
		var source *conversationResourceSource
		for candidate := range r.localRuntime().conversationResourceSources {
			if !candidate.alive() || !r.App.PanelHostOwnsTab(candidate.host, open) {
				continue
			}
			if source != nil {
				return nil
			}
			source = candidate
		}
		if source == nil {
			return nil
		}
		tab := r.bindBrowserTab(id, source.owner.controller.Target(), source.session, source)
		if tab != nil {
			source.track(open)
		}
		return tab
	}
	number, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return nil
	}
	var node protocol.NodeID
	if owner := r.selectedRuntime(); owner != nil && owner.controller != nil {
		node = owner.controller.Target()
	} else if r.controller != nil {
		node = r.controller.Target()
	}
	if state.tabs == nil {
		state.tabs = make(map[string]*browserTab)
	}
	tab := &browserTab{id: number, node: node, conversation: r.App.Sidebar.Selected}
	state.tabs[id] = tab
	return tab
}

func (r *Runtime) browserTabAlive(tab *browserTab) bool {
	if tab == nil || r.browser == nil {
		return false
	}
	id := strconv.FormatUint(tab.id, 10)
	if r.browser.tabs[id] != tab || !r.App.HasPanelTab(panel.Tab{Kind: panel.Browser, ID: id}) {
		return false
	}
	if tab.source != nil && !tab.source.alive() {
		return false
	}
	return true
}

func browserTabCount(tabs []panel.Tab) int {
	pages := 0
	for _, tab := range tabs {
		if tab.Kind == panel.Browser {
			pages++
		}
	}
	return pages
}

func (r *Runtime) openChatBrowserLink(c *ui.Context, source *conversationResourceSource, owner *Runtime, cv *viewmodel.Conversation, session, link string) error {
	external := func() error {
		if c != nil {
			c.OpenURL(link)
			return nil
		}
		return unavailableLink()
	}
	if r.staleConversationSource(source, session) {
		return unavailableLink()
	}
	if !r.panelBrowserAvailable() {
		return external()
	}
	if source != nil {
		if !source.alive() || source.host == (shell.PanelHost{}) || owner == nil || owner != source.owner || owner.controller == nil ||
			session == "" || (r.controller != nil && r.runtimeFor(owner.controller.Target().String()) != owner) {
			return external()
		}
		var open panel.Tab
		if !r.App.OpenScopedPanel(source.host, func(state *panel.State) {
			open = state.AddBrowser(true)
		}) {
			return unavailableLink()
		}
		if open.ID == "" {
			return pluginNativeFault(protocol.ErrorCodeUnavailable, "browser tab is unavailable")
		}
		tab := r.bindBrowserTab(open.ID, owner.controller.Target(), session, source)
		if tab == nil {
			r.dropBrowserTabID(open.ID)
			return pluginNativeFault(protocol.ErrorCodeUnavailable, "browser tab is unavailable")
		}
		source.track(open)
		if !r.browserNavigate(open.ID, link) {
			r.dropBrowserTab(tab.id)
			return pluginNativeFault(protocol.ErrorCodeUnavailable, "browser tab is unavailable")
		}
		return nil
	}
	if session == "" || owner == nil || owner.controller == nil ||
		(r.controller != nil && r.runtimeFor(owner.controller.Target().String()) != owner) {
		return external()
	}
	_, admittedSession := owner.session(session)
	admittedDraft := cv != nil && unsentDraft(cv)
	if !admittedSession && !admittedDraft {
		return external()
	}
	if cv != nil && (r.App.Page != shell.ConversationPage || r.App.Sidebar.Selected != cv.ID || r.App.ActiveWorkspacePane().Kind != "") {
		r.App.OpenConversationOn(cv.Node, cv.ID)
	}
	r.App.RevealConversationPanel()
	open := r.App.Panel.AddBrowser(true)
	if open.ID == "" {
		return pluginNativeFault(protocol.ErrorCodeUnavailable, "browser tab is unavailable")
	}
	tab := r.bindBrowserTab(open.ID, owner.controller.Target(), session, nil)
	if tab == nil {
		r.dropBrowserTabID(open.ID)
		return pluginNativeFault(protocol.ErrorCodeUnavailable, "browser tab is unavailable")
	}
	if !r.browserNavigate(open.ID, link) {
		r.dropBrowserTab(tab.id)
		return pluginNativeFault(protocol.ErrorCodeUnavailable, "browser tab is unavailable")
	}
	return nil
}

// browserAdopt gives the tabs opened in a draft to the session that draft
// became on this runtime's Node, which a draft's location may have changed
// since the tab opened. No other tab changes its conversation.
func (r *Runtime) browserAdopt(draft, session string) {
	state := r.localRuntime().browser
	if state == nil {
		return
	}
	for _, tab := range state.tabs {
		if tab.source == nil && tab.conversation == draft {
			tab.node, tab.conversation = r.controller.Target(), session
		}
	}
}

// browserAgent is appended to the WebView's own user agent. A WebView in
// native UI otherwise sends WebKit's bare one, without the Safari token that
// sites match: Baidu answers it with a page that redirects HTTPS to HTTP,
// which the app's transport security then refuses.
func browserAgent() string { return "Safari/605.1.15 Sailry/" + mygo.App.Version() }

// browserPopupTabs bounds the browser tabs of one conversation that pages
// may add to without a user's gesture.
const browserPopupTabs = 8

// browserPopup makes the tab for a window a page asked for, by a link with a
// target or by window.open: a tab of the same conversation's panel, under
// the address rules of every tab. The tab comes forward when its source is
// in front and stays behind one the agent keeps in the background. A request
// without a user's gesture, as the agent's click or a script's own, adds no
// tab once the conversation has browserPopupTabs. Main thread only.
func (r *Runtime) browserPopup(source *browserTab, address string, gesture bool) *browserTab {
	if source == nil || !r.panelBrowserAvailable() {
		return nil
	}
	origin := panel.Tab{Kind: panel.Browser, ID: strconv.FormatUint(source.id, 10)}
	if !browserAddress(address) || r.browser.tabs[origin.ID] != source || !r.App.HasPanelTab(origin) {
		return nil
	}
	if source.source != nil {
		if !source.source.alive() || source.source.host == (shell.PanelHost{}) || !r.App.ShowsPanelHost(source.source.host) {
			return nil
		}
		r.App.MountPanel()
		if !slices.Contains(r.App.Panel.Tabs, origin) {
			return nil
		}
		if !gesture && browserTabCount(r.App.Panel.Tabs) >= browserPopupTabs {
			return nil
		}
		var open panel.Tab
		if source.background {
			open = r.App.Panel.AddBrowser(false)
		} else if !r.App.OpenScopedPanel(source.source.host, func(state *panel.State) {
			open = state.AddBrowser(true)
		}) {
			return nil
		}
		if open.ID == "" {
			return nil
		}
		tab := r.bindBrowserTab(open.ID, source.node, source.conversation, source.source)
		if tab == nil {
			r.dropBrowserTabID(open.ID)
			return nil
		}
		tab.background = source.background
		source.source.track(open)
		return tab
	}
	shown := slices.Contains(r.App.Panel.Tabs, origin)
	siblings := r.App.Panel.Tabs
	if !shown {
		siblings = r.App.ConversationTabs(source.conversation)
		if !slices.Contains(siblings, origin) {
			return nil
		}
	}
	if !gesture && browserTabCount(siblings) >= browserPopupTabs {
		return nil
	}
	open := r.App.Panel.AddBrowser(shown && !source.background)
	if open.ID == "" {
		return nil
	}
	tab := r.bindBrowserTab(open.ID, source.node, source.conversation, nil)
	if tab == nil {
		r.dropBrowserTabID(open.ID)
		return nil
	}
	tab.background = source.background
	if !shown {
		r.App.MovePanelTab(open, source.conversation)
	}
	return tab
}

// browserLoad shows an address in a tab, making its WebView on the first one.
// The page is untrusted: it calls nothing of the app, gets no permission,
// opens no window, downloads nothing and stays on HTTP(S). A window it asks
// for is a new tab.
func (r *Runtime) browserLoad(tab *browserTab, address string) error {
	tab.endPick()
	reuse := tab.view != nil && !tab.view.IsDestroyed()
	before, _, _ := strings.Cut(tab.url, "#")
	after, _, _ := strings.Cut(address, "#")
	if !reuse || before != after {
		tab.title = ""
	}
	tab.url = address
	tab.begin()
	if !reuse {
		view, err := r.browser.window.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{Untrusted: true, Session: r.browserSession(),
			UserAgentSuffix: browserAgent(), DevTools: mygo.DevToolsEnabled}})
		if err != nil {
			tab.loading, tab.failure, tab.failureDetail = false, "browser_unavailable", strings.TrimSpace(err.Error())
			return err
		}
		tab.view = view
		r.browserNavigationEvents(tab)
		r.watchBrowserNavigation()
	}
	if err := tab.view.Page().LoadURL(address); err != nil {
		tab.loading, tab.failure, tab.failureDetail = false, "browser_load_failed", strings.TrimSpace(err.Error())
		return err
	}
	return nil
}

func (r *Runtime) browserNavigationEvents(tab *browserTab) {
	page := tab.view.Page()
	page.SetWindowOpenHandler(func(request mygo.WindowOpenRequest) *mygo.WindowOptions {
		// The WebView of the new tab is made before the next frame builds.
		r.enqueue(func(*ui.Context) {
			if opened := r.browserPopup(tab, request.URL, request.UserInitiated); opened != nil {
				// A page that cannot be made is the tab's failed state.
				_ = r.browserLoad(opened, request.URL)
			}
		})
		return nil
	})
	page.OnWillNavigate(func(event *mygo.NavigateEvent) {
		if !browserAddress(event.URL) {
			event.PreventDefault()
			return
		}
		// A link or a script takes the page elsewhere.
		tab.endPick()
		tab.begin()
		r.wake()
	})
	history := func() {
		tab.back, tab.forward = page.CanGoBack(), page.CanGoForward()
		r.wake()
	}
	page.OnDidNavigate(func(address string) {
		if browserAddress(address) {
			tab.url = address
		}
		tab.endPick()
		tab.failure, tab.failureDetail, tab.loading = "", "", page.IsLoading()
		history()
	})
	page.OnDidFinishLoad(func() {
		tab.loading = false
		tab.syncLocation(page)
		r.wake()
	})
	page.OnDidFailLoad(func(failure *mygo.LoadError) {
		// WebKit reports a navigation replaced by another, or stopped, as
		// cancelled: the page it left is still the one shown.
		if failure == nil || failure.Code != -999 {
			detail := ""
			if failure != nil {
				detail = strings.TrimSpace(failure.Description)
				if detail == "" && failure.Code != 0 {
					detail = fmt.Sprintf("code %d", failure.Code)
				}
			}
			tab.loading, tab.failure, tab.failureDetail = false, "browser_load_failed", detail
		} else {
			tab.loading = page.IsLoading()
		}
		history()
	})
	page.OnRenderProcessGone(func(string) {
		tab.endPick()
		tab.loading, tab.failure = false, "browser_load_failed"
		r.wake()
	})
	page.OnPageTitleUpdated(func(event *mygo.TitleEvent) {
		tab.title = event.Title
		r.wake()
	})
}

func (r *Runtime) browserView(c *ui.Context, id string) bool {
	state := r.browser
	if state == nil || !state.available {
		return false
	}
	tab := r.browserTabFor(id)
	if tab == nil {
		return false
	}
	if tab.view == nil || tab.view.IsDestroyed() {
		// No page yet: the address field above takes the first one.
		kit.Result(c, kit.ResultProps{Icon: icons.Web, Title: i18n.T(c, "browser_empty")}).Grow(1).Justify(ui.Center)
		return true
	}
	// The user brought the tab forward.
	tab.background = false
	browserSurface(c, tab.view)
	return true
}

// browserSurface places a page's native view over the whole body of its tab,
// the rest of the column under the toolbar. MyGo moves the view to the
// element's box on every frame, so the page follows the panel's handle, the
// window, a split and the display's scale with the layout.
func browserSurface(c *ui.Context, view ui.NativeWebView) ui.Element {
	return ui.WebView(c.Key("page"), view).Grow(1).MinWidth(0).MinHeight(0).FillWidth()
}

func (r *Runtime) browserPage(id string) panel.BrowserPage {
	if r.browser == nil {
		return panel.BrowserPage{}
	}
	tab := r.browser.tabs[id]
	if tab == nil {
		return panel.BrowserPage{}
	}
	return panel.BrowserPage{Address: tab.url, Title: tab.title, Back: tab.back, Forward: tab.forward,
		Loading: tab.loading, Error: tab.failure, Picking: tab.pick != nil}
}

func (r *Runtime) panelBrowserAvailable() bool {
	return browserToolsCompiled && r.browser != nil && r.browser.available && r.App.Panel.RegisteredResource(panel.Browser)
}

func (r *Runtime) browserNavigate(id, address string) bool {
	if !r.panelBrowserAvailable() {
		r.Report(pluginNativeFault(protocol.ErrorCodeUnavailable, "browser page is unavailable"))
		return false
	}
	address = strings.TrimSpace(address)
	if !browserAddress(address) {
		r.Report(pluginNativeFault(protocol.ErrorCodeInvalidRequest, "browser URL must use HTTP or HTTPS without embedded credentials"))
		return false
	}
	expected := r.browser.tabs[id]
	// The WebView is made before the next frame builds, not inside this one.
	r.enqueue(func(*ui.Context) {
		if !r.panelBrowserAvailable() || !r.App.HasPanelTab(panel.Tab{Kind: panel.Browser, ID: id}) {
			return
		}
		if expected != nil {
			if r.browser.tabs[id] != expected || (expected.source != nil && !expected.source.alive()) {
				return
			}
		}
		if tab := r.browserTabFor(id); tab != nil {
			if tab.source != nil && !tab.source.alive() {
				return
			}
			// A page that cannot be made is the tab's failed state, which
			// its body shows: no toast repeats it.
			_ = r.browserLoad(tab, address)
		}
	})
	return true
}

// browserStop stops the load under way: the page keeps what it has.
func (r *Runtime) browserStop(id string) {
	if r.browser == nil {
		return
	}
	tab := r.browser.tabs[id]
	if tab == nil {
		return
	}
	tab.loading = false
	if tab.view != nil && !tab.view.IsDestroyed() {
		tab.view.Page().Stop()
	}
}

// browserInspect opens or closes the web inspector of a tab's page.
func (r *Runtime) browserInspect(id string) {
	if r.browser == nil {
		return
	}
	if tab := r.browser.tabs[id]; tab != nil && tab.view != nil && !tab.view.IsDestroyed() {
		tab.view.Page().ToggleDevTools()
	}
}

func (r *Runtime) browserSettings() {
	root := r.localRuntime()
	if !root.App.Settings.HasSection(settings.Browser) {
		root.Report(pluginNativeFault(protocol.ErrorCodeUnavailable, "browser settings are unavailable"))
		return
	}
	root.App.Settings.Open(settings.Browser)
	root.App.Navigate(shell.SettingsPage)
}

// browserStep goes back (-1) or forward (1) in a tab's history, or reloads
// its page (0).
func (r *Runtime) browserStep(id string, step int) {
	if r.browser == nil {
		return
	}
	tab := r.browser.tabs[id]
	if tab == nil || tab.url == "" || (tab.source != nil && !tab.source.alive()) {
		return
	}
	if tab.view == nil || tab.view.IsDestroyed() {
		if step == 0 {
			r.browserNavigate(id, tab.url)
		}
		return
	}
	page := tab.view.Page()
	tab.endPick()
	tab.begin()
	switch {
	case step < 0:
		page.GoBack()
	case step > 0:
		page.GoForward()
	default:
		page.Reload()
	}
}

// browserReveal shows a tab the agent brought forward, when its conversation
// or scoped host is the one on screen.
func (r *Runtime) browserReveal(tab *browserTab) {
	open := panel.Tab{Kind: panel.Browser, ID: strconv.FormatUint(tab.id, 10)}
	if tab.source != nil {
		if !tab.source.alive() || !r.App.HasPanelTab(open) {
			return
		}
		r.App.OpenScopedPanel(tab.source.host, func(s *panel.State) {
			if slices.Contains(s.Tabs, open) {
				s.Show(open)
			}
		})
		return
	}
	if r.App.Sidebar.Selected != tab.conversation || r.App.ActiveWorkspacePane().Kind != "" {
		return
	}
	if r.App.Page == shell.ConversationPage {
		r.App.RevealConversationPanel()
		r.App.Panel.Show(open)
		return
	}
	if slices.Contains(r.App.Panel.Tabs, open) {
		r.App.Panel.Show(open)
	}
}
