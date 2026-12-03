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
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// browserState is the window's browser: one WebView per panel browser tab,
// the controller side of each Node's browser calls, and the sandboxed
// document views. Everything but serving runs on MyGo's main thread.
type browserState struct {
	window     *mygo.Window
	available  bool
	tabs       map[string]*browserTab
	watching   bool
	watchTimer *time.Timer
	serving    map[*Runtime]context.CancelFunc
	documents  map[string]*documentView
	sources    map[string]documentSource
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
// conversation the tab was opened in, whose agent may drive it.
type browserTab struct {
	id           uint64
	node         protocol.NodeID
	conversation string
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
	r.browser = &browserState{window: window, available: mygo.WebViewAvailable(), documents: map[string]*documentView{}, sources: map[string]documentSource{},
		drafts: map[documentDraftKey]map[string]json.RawMessage{}, sent: map[documentDraftKey]map[string]bool{}}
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
		case !slices.Contains(r.App.Panel.Tabs, open):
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
			tab.endPick()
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
	if state := r.browser; state != nil {
		for id, doc := range state.documents {
			doc.close()
			delete(state.documents, id)
		}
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

// browserTabFor is a panel browser tab's page state, made on first use for
// the conversation selected then.
func (r *Runtime) browserTabFor(id string) *browserTab {
	state := r.browser
	if tab := state.tabs[id]; tab != nil {
		return tab
	}
	number, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return nil
	}
	tab := &browserTab{id: number, node: r.controller.Target(), conversation: r.App.Sidebar.Selected}
	if owner := r.selectedRuntime(); owner != nil {
		tab.node = owner.controller.Target()
	}
	state.tabs[id] = tab
	return tab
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
		if tab.conversation == draft {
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
	origin := panel.Tab{Kind: panel.Browser, ID: strconv.FormatUint(source.id, 10)}
	if !browserAddress(address) || r.browser.tabs[origin.ID] != source || !r.App.HasPanelTab(origin) {
		return nil
	}
	shown := slices.Contains(r.App.Panel.Tabs, origin)
	siblings := r.App.Panel.Tabs
	if !shown {
		siblings = r.App.ConversationTabs(source.conversation)
		if !slices.Contains(siblings, origin) {
			return nil
		}
	}
	if !gesture {
		pages := 0
		for _, sibling := range siblings {
			if sibling.Kind == panel.Browser {
				pages++
			}
		}
		if pages >= browserPopupTabs {
			return nil
		}
	}
	open := r.App.Panel.AddBrowser(shown && !source.background)
	if open.ID == "" {
		return nil
	}
	tab := r.browserTabFor(open.ID)
	tab.node, tab.conversation, tab.background = source.node, source.conversation, source.background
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
	return r.browser != nil && r.browser.available && r.App.Panel.RegisteredResource(panel.Browser)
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
	// The WebView is made before the next frame builds, not inside this one.
	r.enqueue(func(*ui.Context) {
		if !r.App.Panel.RegisteredResource(panel.Browser) || !r.App.HasPanelTab(panel.Tab{Kind: panel.Browser, ID: id}) {
			return
		}
		if tab := r.browserTabFor(id); tab != nil {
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
	if tab == nil || tab.url == "" {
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
// is the one on screen.
func (r *Runtime) browserReveal(tab *browserTab) {
	if r.App.Sidebar.Selected != tab.conversation {
		return
	}
	if r.App.Page == shell.ConversationPage {
		r.App.RevealConversationPanel()
	}
	r.App.Panel.Show(panel.Tab{Kind: panel.Browser, ID: strconv.FormatUint(tab.id, 10)})
}
