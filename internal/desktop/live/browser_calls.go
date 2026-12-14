package live

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// browserAutomation is invoked only by the typed browser adapter. Source the
// model provides is never evaluated.
//
//go:embed browser_automation.js
var browserAutomation string

// browserRequest is the part of an action the adapter decides on; the whole
// action goes to the page script as it is.
type browserRequest struct {
	Action     string          `json:"action"`
	Tab        *uint64         `json:"tab"`
	URL        string          `json:"url"`
	Background bool            `json:"background"`
	TimeoutMs  uint32          `json:"timeout_ms"`
	Target     json.RawMessage `json:"target"`
	Scale      string          `json:"scale"`
	Format     string          `json:"format"`
}

// browserPlan is what the main thread decided for a call: its settled result,
// or the tab and page the adapter goes on with.
type browserPlan struct {
	result  *protocol.BrowserResult
	runtime *Runtime
	tab     *browserTab
	view    *mygo.WebView
	opened  bool
}

func browserFailure(code protocol.ErrorCode, message string) protocol.BrowserResult {
	return protocol.BrowserResult{Err: &protocol.Fault{Code: code, Message: message}}
}

func browserUnavailable() protocol.BrowserResult {
	return browserFailure(protocol.ErrorCodeUnavailable, "browser page is unavailable")
}

func browserValue(value any) protocol.BrowserResult {
	encoded, err := json.Marshal(value)
	if err != nil {
		return browserUnavailable()
	}
	raw := json.RawMessage(encoded)
	return protocol.BrowserResult{Ok: &raw}
}

// browserMain runs work on MyGo's main thread, where the panel and the
// WebViews live, and gives up when ctx ends: a closing window waits for its
// workers on that thread.
func browserMain[T any](ctx context.Context, work func() T) (T, bool) {
	done := make(chan T, 1)
	go mygo.RunOnMain(func() { browserQueued(ctx, done, work) })
	select {
	case value := <-done:
		return value, true
	case <-ctx.Done():
		var zero T
		return zero, false
	}
}

// browserQueued is a queued action's turn on the main thread. An action
// whose call ended while it waited there does not run: the Node has given
// the call up and the agent may already be acting on its answer.
func browserQueued[T any](ctx context.Context, done chan<- T, work func() T) {
	if ctx.Err() == nil {
		done <- work()
	}
}

// browserEnded is the result of a call cut short: by its own deadline, or by
// the browser's service closing.
func browserEnded(ctx context.Context) protocol.BrowserResult {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return browserFailure(protocol.ErrorCodeCancelled, "browser call expired")
	}
	return browserFailure(protocol.ErrorCodeCancelled, "browser is closed")
}

func browserSleep(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// executeBrowserCall runs one of the agent's browser actions against the
// tabs of its session. The WebView is the execution adapter; authorization
// lives on the Node. ctx ends with the call (ServeBrowser), which bounds
// every step and a wait whose own timeout is longer.
func (r *Runtime) executeBrowserCall(ctx context.Context, owner *Runtime, call protocol.BrowserCall) protocol.BrowserResult {
	if !browserToolsCompiled {
		return browserFailure(protocol.ErrorCodeUnavailable, "browser automation is unavailable in this build")
	}
	if uint64(time.Now().UnixMilli()) >= call.ExpiresAtMs || ctx.Err() != nil {
		return browserFailure(protocol.ErrorCodeCancelled, "browser call expired")
	}
	action, err := json.Marshal(call.Action)
	var request browserRequest
	if err != nil || json.Unmarshal(action, &request) != nil {
		return browserFailure(protocol.ErrorCodeInvalidRequest, "invalid browser operation")
	}
	plan, ran := browserMain(ctx, func() browserPlan {
		plan := r.planBrowserCall(owner.controller.Target(), call.Session.String(), request)
		r.wake()
		return plan
	})
	if !ran {
		return browserEnded(ctx)
	}
	if plan.result != nil {
		return *plan.result
	}
	if request.Action == "screenshot" {
		return r.captureBrowser(ctx, plan, request)
	}
	deadline := time.Now().Add(20 * time.Second)
	if request.Action == "wait" {
		deadline = time.Now().Add(time.Duration(request.TimeoutMs) * time.Millisecond)
	}
	switch request.Action {
	case "navigate", "open", "read", "focus", "wait":
	default:
		if _, failure := browserEvaluate(ctx, plan.view, action); failure != nil {
			return *failure
		}
		// Let the web engine publish a navigation started by a click or by
		// going back before the document is inspected.
		if !browserSleep(ctx, 100*time.Millisecond) {
			return browserEnded(ctx)
		}
	}
	dropOpened := func(onlyIfBackground bool) {
		if !plan.opened || plan.tab == nil {
			return
		}
		tab := plan.tab
		drop := func() {
			if onlyIfBackground && !tab.background {
				return
			}
			r.dropBrowserTab(tab.id)
		}
		if ctx.Err() == nil {
			if _, ran := browserMain(ctx, func() struct{} {
				drop()
				r.wake()
				return struct{}{}
			}); ran {
				return
			}
		}
		r.enqueue(func(*ui.Context) { drop() })
	}
	if failure := browserLoaded(ctx, plan, deadline); failure != nil {
		dropOpened(false)
		return *failure
	}
	for request.Action == "wait" {
		value, failure := browserEvaluate(ctx, plan.view, action)
		if failure != nil {
			return *failure
		}
		if ready, _ := value["ready"].(bool); ready {
			break
		}
		if !time.Now().Before(deadline) {
			return browserFailure(protocol.ErrorCodeUnavailable, "browser wait timed out")
		}
		if !browserSleep(ctx, 100*time.Millisecond) {
			return browserEnded(ctx)
		}
	}
	read, _ := json.Marshal(map[string]string{"action": "read", "snapshot": protocol.NewRequestID().String()})
	value, failure := browserEvaluate(ctx, plan.view, read)
	if failure != nil {
		dropOpened(true)
		return *failure
	}
	value["tab"] = plan.tab.id
	if plan.opened {
		value["opened"] = true
	}
	return browserValue(value)
}

// planBrowserCall addresses the stable tab IDs of one session's tabs. Main
// thread only.
func (r *Runtime) planBrowserCall(node protocol.NodeID, session string, request browserRequest) browserPlan {
	settled := func(result protocol.BrowserResult) browserPlan { return browserPlan{result: &result} }
	state := r.browser
	if !r.panelBrowserAvailable() {
		return settled(browserUnavailable())
	}
	selected := r.App.Page == shell.ConversationPage && r.App.ActiveWorkspacePane().Kind == "" && r.App.Sidebar.Selected == session
	var tabs []*browserTab
	var activeSource *conversationResourceSource
	var activeSourceTab panel.Tab
	if current := r.activeConversationResourceSource(node, session); current != nil &&
		!current.readOnly && current.alive() && current.host != (shell.PanelHost{}) && r.App.ShowsPanelHost(current.host) {
		activeSource = current
	}
	// The session's tabs are in its own panel, shown or not.
	for _, open := range r.App.AllPanelTabs() {
		if open.Kind != panel.Browser {
			continue
		}
		tab := state.tabs[open.ID]
		if tab == nil {
			// A tab that showed no page yet, as one that came back with a
			// conversation not shown since, is its panel's conversation's:
			// this session's in its own panel, and never the selected one's
			// for being selected.
			if !slices.Contains(r.App.ConversationTabs(session), open) {
				continue
			}
			if tab = r.bindBrowserTab(open.ID, node, session, nil); tab == nil {
				continue
			}
		}
		if tab.node != node || tab.conversation != session {
			continue
		}
		if tab.source != nil {
			if tab.source.readOnly || !tab.source.alive() || tab.source.host == (shell.PanelHost{}) || !r.App.ShowsPanelHost(tab.source.host) {
				continue
			}
			if activeSource == nil {
				activeSource, activeSourceTab = tab.source, open
			} else if tab.source == activeSource && activeSourceTab == (panel.Tab{}) {
				activeSourceTab = open
			}
		}
		// A tab opened in the draft that became this session is already its
		// own (browserAdopt); another conversation's tab never is.
		tabs = append(tabs, tab)
	}
	add := func(show bool) *browserTab {
		if activeSource != nil && activeSource.alive() && r.App.ShowsPanelHost(activeSource.host) {
			var open panel.Tab
			if show {
				r.App.OpenScopedPanel(activeSource.host, func(s *panel.State) {
					open = s.AddBrowser(true)
				})
			} else if activeSourceTab != (panel.Tab{}) {
				r.App.MountPanel()
				if slices.Contains(r.App.Panel.Tabs, activeSourceTab) {
					open = r.App.Panel.AddBrowser(false)
				}
			} else {
				wasOpen := r.App.PanelOpen
				if r.App.OpenScopedPanel(activeSource.host, func(s *panel.State) {
					open = s.AddBrowser(false)
				}) && !wasOpen {
					r.App.PanelOpen = false
				}
			}
			if open.ID == "" {
				return nil
			}
			tab := r.bindBrowserTab(open.ID, node, session, activeSource)
			if tab == nil {
				r.dropBrowserTabID(open.ID)
				return nil
			}
			activeSource.track(open)
			if activeSourceTab == (panel.Tab{}) {
				activeSourceTab = open
			}
			tabs = append(tabs, tab)
			return tab
		}
		open := r.App.Panel.AddBrowser(show && selected)
		if open.ID == "" {
			return nil
		}
		tab := r.bindBrowserTab(open.ID, node, session, nil)
		if tab == nil {
			r.dropBrowserTabID(open.ID)
			return nil
		}
		r.App.MovePanelTab(open, session)
		tabs = append(tabs, tab)
		return tab
	}
	if request.Action == "tabs" {
		listed := []map[string]any{}
		for _, tab := range tabs {
			loading := tab.view != nil && !tab.view.IsDestroyed() && tab.view.Page().IsLoading()
			listed = append(listed, map[string]any{"id": tab.id, "url": tab.url, "title": tab.title, "loading": loading, "background": tab.background})
		}
		return settled(browserValue(map[string]any{"tabs": listed}))
	}
	if (request.Action == "navigate" || request.Action == "open") && !browserAddress(request.URL) {
		return settled(browserFailure(protocol.ErrorCodeInvalidRequest, "browser URL must use HTTP or HTTPS without embedded credentials"))
	}
	opened := false
	if request.Action == "open" {
		tab := add(!request.Background)
		if tab == nil {
			return settled(browserUnavailable())
		}
		request.Action, request.Tab = "navigate", &tab.id
		opened = true
	}
	var target *browserTab
	if request.Tab != nil {
		for _, tab := range tabs {
			if tab.id == *request.Tab {
				target = tab
			}
		}
		if target == nil {
			return settled(browserFailure(protocol.ErrorCodeNotFound, "browser tab is closed"))
		}
	} else {
		if len(tabs) == 0 {
			if request.Action == "close" {
				return settled(browserFailure(protocol.ErrorCodeNotFound, "browser tab is closed"))
			}
			if add(false) == nil {
				return settled(browserUnavailable())
			}
			opened = true
		}
		// Without a tab named, the one the session's own panel shows.
		target = tabs[0]
		active := r.App.ConversationActiveTab(session)
		if activeSource != nil && r.App.Panel.Active.Kind == panel.Browser {
			active = r.App.Panel.Active
		}
		if active.Kind == panel.Browser {
			for _, tab := range tabs {
				if strconv.FormatUint(tab.id, 10) == active.ID {
					target = tab
				}
			}
		}
	}
	loaded := target.view != nil && !target.view.IsDestroyed()
	switch {
	case request.Action == "close":
		r.dropBrowserTab(target.id)
		return settled(browserValue(map[string]any{"closed": target.id}))
	case request.Action == "focus" && target.url == "":
		target.background = false
		r.browserReveal(target)
		return settled(browserValue(map[string]any{"tab": target.id, "url": ""}))
	case request.Action != "navigate" && target.url == "":
		return settled(browserFailure(protocol.ErrorCodeNotFound, "browser tab is empty; navigate to a URL before reading or interacting"))
	case request.Action == "focus":
		target.background = false
		r.browserReveal(target)
	}
	address := target.url
	if request.Action == "navigate" {
		if !request.Background {
			r.browserReveal(target)
		}
		target.background, address, loaded = request.Background, request.URL, false
	}
	if !loaded {
		if err := r.browserLoad(target, address); err != nil {
			if opened {
				r.dropBrowserTab(target.id)
			}
			msg := "browser page is unavailable"
			if detail := strings.TrimSpace(err.Error()); detail != "" {
				msg += ": " + detail
			}
			return settled(browserFailure(protocol.ErrorCodeUnavailable, msg))
		}
	}
	if request.Action == "wait" && request.TimeoutMs == 0 {
		return settled(browserFailure(protocol.ErrorCodeInvalidRequest, "browser wait timeout must be positive"))
	}
	return browserPlan{runtime: r, tab: target, view: target.view, opened: opened}
}

func (r *Runtime) dropBrowserTab(id uint64) {
	r.dropBrowserTabID(strconv.FormatUint(id, 10))
}

func (r *Runtime) dropBrowserTabID(id string) {
	tab := panel.Tab{Kind: panel.Browser, ID: id}
	if slices.Contains(r.App.Panel.Tabs, tab) {
		r.App.Panel.Close(tab)
	} else {
		r.App.DropPanelTab(tab)
	}
	r.releaseBrowserTab(id)
}

// browserLoaded waits until the tab finishes loading or reports a failure.
func browserLoaded(ctx context.Context, plan browserPlan, deadline time.Time) *protocol.BrowserResult {
	for {
		type progress struct {
			failed  bool
			detail  string
			loading bool
		}
		current, ran := browserMain(ctx, func() progress {
			if (plan.runtime != nil && !plan.runtime.browserTabAlive(plan.tab)) || plan.view.IsDestroyed() {
				return progress{failed: true, detail: "browser view was closed"}
			}
			// Give a newly initiated navigation time to enter provisional loading in WebKit
			// before treating IsLoading()==false as ready and evaluating page scripts.
			loading := plan.view.Page().IsLoading() || (plan.tab.loading && time.Since(plan.tab.started) <= 2*time.Second)
			return progress{failed: plan.tab.failed(), detail: plan.tab.failureDetail, loading: loading}
		})
		var failure protocol.BrowserResult
		switch {
		case !ran:
			failure = browserEnded(ctx)
		case current.failed:
			msg := "browser page failed to load"
			if current.detail != "" {
				msg += ": " + current.detail
			}
			failure = browserFailure(protocol.ErrorCodeUnavailable, msg)
		case !current.loading:
			return nil
		case !time.Now().Before(deadline):
			failure = browserFailure(protocol.ErrorCodeUnavailable, "browser page is still loading; read it again")
		case !browserSleep(ctx, 50*time.Millisecond):
			failure = browserEnded(ctx)
		default:
			continue
		}
		return &failure
	}
}

// browserEvaluate runs the automation script with one typed request and
// decodes its answer. The page has five seconds to answer.
func browserEvaluate(ctx context.Context, view *mygo.WebView, request []byte) (map[string]any, *protocol.BrowserResult) {
	fail := func(result protocol.BrowserResult) (map[string]any, *protocol.BrowserResult) { return nil, &result }
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	type answer struct {
		value any
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		value, err := view.Page().EvalContext(ctx, "return ("+browserAutomation+")("+string(request)+")")
		done <- answer{value, err}
	}()
	var raw string
	select {
	case result := <-done:
		text, ok := result.value.(string)
		if result.err != nil {
			msg := "browser page script evaluation failed"
			if detail := strings.TrimSpace(result.err.Error()); detail != "" {
				msg += ": " + detail
			}
			return fail(browserFailure(protocol.ErrorCodeUnavailable, msg))
		}
		if !ok {
			return fail(browserUnavailable())
		}
		raw = text
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fail(browserFailure(protocol.ErrorCodeUnavailable, "browser page script evaluation timed out"))
		}
		return fail(browserEnded(ctx))
	}
	var value map[string]any
	if json.Unmarshal([]byte(raw), &value) != nil || value == nil {
		return fail(browserUnavailable())
	}
	if message, failed := value["error"].(string); failed {
		return fail(browserFailure(protocol.ErrorCodeConflict, message))
	}
	return value, nil
}
