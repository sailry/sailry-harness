package live

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	browserdesktop "github.com/sailry/sailry-harness/modules/browser/desktop"
)

func browserSourceFixture(t *testing.T, pages ...shell.NativePage) (*Runtime, protocol.SessionID, protocol.SessionID) {
	t.Helper()
	if !browserToolsCompiled {
		t.Skip("requires the interactive browser")
	}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	first := protocol.DefaultSession()
	first.ID = protocol.SessionID{1}
	second := protocol.DefaultSession()
	second.ID = protocol.SessionID{2}
	snapshot.Sessions = []protocol.Session{first, second}

	assembly := shell.Assemble(browserdesktop.Register, func(a *shell.Assembly) {
		a.WorkspacePages = append(a.WorkspacePages, pages...)
	})
	r, _ := snapshotFixture(t, snapshot)
	r.App = shell.NewLiveWithAssembly(Sidebar(snapshot, r.Preferences.Data), assembly)
	r.App.BindWindow(t.Context())
	r.App.Sidebar.Selected = first.ID.String()
	r.browser = &browserState{
		available: true,
		tabs:      map[string]*browserTab{},
		serving:   map[*Runtime]context.CancelFunc{},
		documents: map[string]*documentView{},
		sources:   map[string]documentSource{},
	}
	r.App.BindPanelResources(assembly, shell.PanelResourceHost{
		BindBrowser: r.bindPanelBrowser,
		Report:      r.Report,
		BrowserNavigation: shell.BrowserNavigation{
			Available: r.panelBrowserAvailable,
			Navigate:  r.browserNavigate,
		},
	})
	r.App.Panel.BrowserActions = &panel.BrowserActions{
		View:     r.browserView,
		Page:     r.browserPage,
		Navigate: r.browserNavigate,
		Release:  r.releaseBrowserTab,
	}
	t.Cleanup(func() {
		r.closeNativeWindow()
	})
	return r, first.ID, second.ID
}

func browserSourcePeerRuntime(t *testing.T, root *Runtime, node protocol.NodeID, sessionID protocol.SessionID) *Runtime {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	src := &terminalTabsTestNode{}
	src.snapshot = protocol.DefaultSnapshot()
	src.snapshot.Node = node
	sess := protocol.DefaultSession()
	sess.ID = sessionID
	src.snapshot.Sessions = []protocol.Session{sess}
	src.respond = func(protocol.Request) link.Response {
		return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "fixture command is unavailable"}}
	}
	controller := client.New(link.NewLocal(node, node, src))
	if err := controller.Start(ctx); err != nil {
		t.Fatal(err)
	}
	peer := &Runtime{
		ctx:        ctx,
		parent:     root,
		App:        root.App,
		controller: controller,
		busy:       map[string]bool{},
		uncertain:  map[string]protocol.Request{},
	}
	if root.bindings == nil {
		root.bindings = map[string]*Runtime{}
	}
	root.bindings[node.String()] = peer
	t.Cleanup(func() {
		cancel()
		peer.workers.Wait()
		_ = controller.Close()
	})
	synctest.Wait()
	return peer
}

func drainRuntimeQueue(r *Runtime, c *ui.Context) {
	r.mu.Lock()
	queued := r.queue
	r.queue = nil
	r.mu.Unlock()
	for _, fn := range queued {
		fn(c)
	}
}

func TestBrowserConversationLinkOrdinarySessionDraftAndExternalFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, first, second := browserSourceFixture(t)
		firstID, secondID := first.String(), second.String()
		draft := &viewmodel.Conversation{ID: "draft/1", Node: r.controller.Target().String()}
		stale := &viewmodel.Conversation{ID: protocol.SessionID{9}.String(), Node: r.controller.Target().String()}
		r.App.Data.Unassigned = append(r.App.Data.Unassigned, draft, stale)

		const (
			sessionURL = "https://ordinary-session.invalid/"
			draftURL   = "https://ordinary-draft.invalid/"
			missingURL = "https://missing-source.invalid/"
			unknownURL = "https://unknown-session.invalid/"
			staleURL   = "https://stale-session.invalid/"
		)

		var step func(*ui.Context)
		tester := ui.NewTester(func(c *ui.Context) {
			if step != nil {
				fn := step
				step = nil
				fn(c)
			}
		}, 480, 320)
		run := func(fn func(*ui.Context)) {
			step = fn
			tester.Frame()
		}

		// Ordinary session link binds explicit owner synchronously before queued navigation.
		var sessionTabID string
		run(func(c *ui.Context) {
			if !r.openChatLink(c, firstID, sessionURL) {
				t.Fatal("ordinary session link was not handled")
			}
			active := r.App.Panel.Active
			if active.Kind != panel.Browser || active.ID == "" {
				t.Fatalf("expected active browser tab, got %+v", active)
			}
			sessionTabID = active.ID
			tab := r.browser.tabs[sessionTabID]
			if tab == nil || tab.node != r.controller.Target() || tab.conversation != firstID || tab.source != nil {
				t.Fatalf("explicit owner not assigned before navigation: %+v", tab)
			}
			// First assignment must not be overwritten by a conflicting bind.
			if r.bindBrowserTab(sessionTabID, protocol.NodeID{9}, secondID, nil) != nil {
				t.Fatal("conflicting bindBrowserTab should fail")
			}
			if tab.node != r.controller.Target() || tab.conversation != firstID {
				t.Fatalf("conflicting bind mutated first owner: %+v", tab)
			}
			// Switching selection before queued navigation runs must not steal ownership.
			r.App.Sidebar.Selected = secondID
			r.App.MountPanel()
		})
		if tab := r.browser.tabs[sessionTabID]; tab == nil || tab.conversation != firstID {
			t.Fatalf("selection switch changed tab owner: %+v", tab)
		}
		// Drop queued load (no real WebView window) and verify draft support.
		r.mu.Lock()
		r.queue = nil
		r.mu.Unlock()

		// Ordinary unsent draft link opens in draft panel and adopts on browserAdopt.
		var draftTabID string
		run(func(c *ui.Context) {
			r.App.Sidebar.Selected = draft.ID
			r.App.MountPanel()
			if !r.openChatLink(c, draft.ID, draftURL) {
				t.Fatal("ordinary draft link was not handled")
			}
			active := r.App.Panel.Active
			if active.Kind != panel.Browser || active.ID == "" {
				t.Fatalf("expected draft browser tab, got %+v", active)
			}
			draftTabID = active.ID
			tab := r.browser.tabs[draftTabID]
			if tab == nil || tab.node != r.controller.Target() || tab.conversation != draft.ID || tab.source != nil {
				t.Fatalf("unexpected draft browser tab owner: %+v", tab)
			}
		})
		r.mu.Lock()
		r.queue = nil
		r.mu.Unlock()

		adoptedID := protocol.SessionID{42}.String()
		r.browserAdopt(draft.ID, adoptedID)
		if tab := r.browser.tabs[draftTabID]; tab == nil || tab.conversation != adoptedID || tab.node != r.controller.Target() {
			t.Fatalf("ordinary draft tab did not adopt to session: %+v", tab)
		}

		// Absent or invalid contextual source falls back to external URL open.
		beforeTabs := len(r.App.AllPanelTabs())
		run(func(c *ui.Context) {
			r.openChatLink(c, "", missingURL)
			r.openChatLink(c, "missing-session", unknownURL)
			r.openChatLink(c, stale.ID, staleURL)
		})
		wantExternal := []string{missingURL, unknownURL, staleURL}
		if !slices.Equal(tester.OpenedURLs(), wantExternal) {
			t.Fatalf("absent/invalid sources opened external %v, want %v", tester.OpenedURLs(), wantExternal)
		}
		if len(r.App.AllPanelTabs()) != beforeTabs {
			t.Fatalf("absent/invalid sources added browser tabs: before=%d after=%d", beforeTabs, len(r.App.AllPanelTabs()))
		}
	})
}

func TestBrowserConversationLinkMountedScopedSourceAndStaleAsyncGuard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const route shell.Page = "example.com/desk"
		scope := "chat/1"
		page := shell.NativePage{
			Page:    route,
			Feature: shell.Feature{ID: string(route), Label: "Desk", Icon: icons.Terminal},
			BindWindow: func(shell.WindowContext) shell.WindowBinding {
				return shell.WindowBinding{
					Render: func(*ui.Context) {},
					Slots: func() shell.WorkspaceSlots {
						return shell.WorkspaceSlots{PanelScope: func() string { return scope }}
					},
				}
			},
		}
		r, localSession, _ := browserSourceFixture(t, page)
		peerNode := protocol.NodeID{2}
		peerSession := protocol.SessionID{20}
		peer := browserSourcePeerRuntime(t, r, peerNode, peerSession)

		r.App.Navigate(route)
		r.App.SyncNativePages()
		r.App.RevealDetails()
		host := r.App.CapturePanelHost(scope)
		if host == (shell.PanelHost{}) {
			t.Fatal("failed to capture scoped panel host")
		}

		alive := true
		source := &conversationResourceSource{
			host:    host,
			owner:   peer,
			session: peerSession.String(),
			valid:   func() bool { return alive && r.App.ShowsPanelHost(host) },
		}

		var step func(*ui.Context)
		var onButton func(*ui.Context)
		tester := ui.NewTester(func(c *ui.Context) {
			if step != nil {
				fn := step
				step = nil
				fn(c)
			}
			if onButton != nil && ui.Button(c, "cmd-link").Clicked() {
				onButton(c)
			}
		}, 480, 320)
		run := func(fn func(*ui.Context)) {
			step = fn
			tester.Frame()
		}

		const mountedURL = "https://mounted-peer.invalid/"
		var tabID string
		run(func(c *ui.Context) {
			if !r.routeChatLink(c, peerSession.String(), mountedURL, peer, "", source) {
				t.Fatal("mounted link was not handled")
			}
			if r.App.Page != route || !r.App.PanelOpen {
				t.Fatalf("scoped browser open navigated away or closed panel: page=%q open=%v", r.App.Page, r.App.PanelOpen)
			}
			active := r.App.Panel.Active
			if active.Kind != panel.Browser || active.ID == "" {
				t.Fatalf("expected scoped browser tab, got %+v", active)
			}
			tabID = active.ID
			tab := r.browser.tabs[tabID]
			if tab == nil || tab.node != peerNode || tab.conversation != peerSession.String() || tab.source != source {
				t.Fatalf("scoped tab missing explicit owner before navigation: %+v", tab)
			}
			if _, tracked := source.tabs[active]; !tracked {
				t.Fatalf("scoped browser tab was not tracked on source: %+v", source.tabs)
			}
			if len(r.App.ConversationTabs(localSession.String())) != 0 {
				t.Fatalf("scoped browser tab leaked into local conversation panel: %v", r.App.ConversationTabs(localSession.String()))
			}
		})

		// Guard stale async browserNavigate when source becomes dead before the queued callback runs.
		alive = false
		run(func(c *ui.Context) {
			drainRuntimeQueue(r, c)
		})
		if tab := r.browser.tabs[tabID]; tab == nil || tab.url != "" || tab.loading {
			t.Fatalf("stale queued navigation ran after source died: %+v", tab)
		}

		// Expired previously valid source and mismatched session MUST reject
		// across normal click, Cmd-click, Browser-unavailable, and direct callback.
		const (
			deadURL        = "https://dead-source.invalid/"
			deadCmdURL     = "https://dead-source-cmd.invalid/"
			deadUnavailURL = "https://dead-source-unavail.invalid/"
			mismatchURL    = "https://mismatch-source.invalid/"
			freshUnadmit   = "https://fresh-unadmitted.invalid/"
		)
		freshSource := &conversationResourceSource{
			owner:   peer,
			session: peerSession.String(),
		}
		beforeTabs := len(r.App.AllPanelTabs())
		run(func(c *ui.Context) {
			// Expired previously valid source: normal click rejected.
			r.routeChatLink(c, peerSession.String(), deadURL, peer, "", source)
			// Expired previously valid source: Browser unavailable still rejected.
			r.browser.available = false
			r.routeChatLink(c, peerSession.String(), deadUnavailURL, peer, "", source)
			r.browser.available = true
			// Direct Browser callback returns unavailable early for retired/mismatched previously admitted source.
			if err := r.openChatBrowserLink(c, source, peer, nil, peerSession.String(), deadURL); faultCode(err) != protocol.ErrorCodeUnavailable {
				t.Fatalf("openChatBrowserLink on expired source = %v, want unavailable", err)
			}
			// Live source with mismatched session is rejected.
			alive = true
			r.routeChatLink(c, localSession.String(), mismatchURL, peer, "", source)
			if err := r.openChatBrowserLink(c, source, peer, nil, localSession.String(), mismatchURL); faultCode(err) != protocol.ErrorCodeUnavailable {
				t.Fatalf("openChatBrowserLink on mismatched session = %v, want unavailable", err)
			}
			alive = false
			// Fresh unadmitted context (never valid, no id, not retired) is approved for external HTTP(S).
			r.routeChatLink(c, peerSession.String(), freshUnadmit, peer, "", freshSource)
		})
		// Expired previously valid source with Cmd/Ctrl modifier held is still rejected.
		cmdObserved := false
		onButton = func(c *ui.Context) {
			cmdObserved = conversation.External(c)
			r.routeChatLink(c, peerSession.String(), deadCmdURL, peer, "", source)
		}
		tester.Frame()
		if err := tester.ClickWith(ui.Cmd|ui.Ctrl, "cmd-link"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		onButton = nil
		if !cmdObserved {
			t.Fatal("expected Cmd/Ctrl click to set conversation.External(c)")
		}
		if r.App.Page != route || len(r.App.AllPanelTabs()) != beforeTabs || !slices.Equal(tester.OpenedURLs(), []string{freshUnadmit}) {
			t.Fatalf("stale vs fresh explicit source handling: page=%q tabs=%d/%d external=%v want=%v",
				r.App.Page, len(r.App.AllPanelTabs()), beforeTabs, tester.OpenedURLs(), []string{freshUnadmit})
		}

		// Guard stale async browserNavigate when the tab is removed before the queued callback runs.
		alive = true
		var removedID string
		run(func(c *ui.Context) {
			r.routeChatLink(c, peerSession.String(), "https://removed-before-load.invalid/", peer, "", source)
			removedID = r.App.Panel.Active.ID
			r.App.Panel.Close(r.App.Panel.Active)
			drainRuntimeQueue(r, c)
		})
		if r.browser.tabs[removedID] != nil {
			t.Fatalf("removed tab was recreated by stale queued navigation: %+v", r.browser.tabs[removedID])
		}
	})
}

func TestBrowserPopupAndToolCallsOnExplicitSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const route shell.Page = "example.com/desk"
		scope := "chat/1"
		page := shell.NativePage{
			Page:    route,
			Feature: shell.Feature{ID: string(route), Label: "Desk", Icon: icons.Terminal},
			BindWindow: func(shell.WindowContext) shell.WindowBinding {
				return shell.WindowBinding{
					Render: func(*ui.Context) {},
					Slots: func() shell.WorkspaceSlots {
						return shell.WorkspaceSlots{PanelScope: func() string { return scope }}
					},
				}
			},
		}
		r, _, _ := browserSourceFixture(t, page)
		peerNode := protocol.NodeID{2}
		peerSession := protocol.SessionID{20}
		peer := browserSourcePeerRuntime(t, r, peerNode, peerSession)

		r.App.Navigate(route)
		r.App.SyncNativePages()
		r.App.RevealDetails()
		host := r.App.CapturePanelHost(scope)
		alive := true
		source := &conversationResourceSource{
			host:    host,
			owner:   peer,
			session: peerSession.String(),
			valid:   func() bool { return alive && r.App.ShowsPanelHost(host) },
		}

		// Register source so first tool operation before any manual tab uses it.
		r.conversationResourceSources = map[*conversationResourceSource]struct{}{source: {}}
		firstFocus := r.planBrowserCall(peerNode, peerSession.String(), browserRequest{Action: "focus"})
		if firstFocus.result == nil || firstFocus.result.Ok == nil || r.App.Page != route || !r.App.PanelOpen || r.App.Panel.Active.Kind != panel.Browser {
			t.Fatalf("first tool call before manual tab did not open in scoped host: res=%+v page=%q open=%v active=%v",
				firstFocus.result, r.App.Page, r.App.PanelOpen, r.App.Panel.Active)
		}
		originTab := r.App.Panel.Active
		origin := r.browser.tabs[originTab.ID]
		if origin == nil || origin.source != source || origin.node != peerNode || origin.conversation != peerSession.String() {
			t.Fatalf("first tool tab owner mismatch: %+v", origin)
		}
		if _, tracked := source.tabs[originTab]; !tracked || len(r.App.ConversationTabs(peerSession.String())) != 0 {
			t.Fatalf("first tool tab not tracked or leaked: tracked=%v convTabs=%v", tracked, r.App.ConversationTabs(peerSession.String()))
		}
		tabOf := func(tab *browserTab) panel.Tab {
			return panel.Tab{Kind: panel.Browser, ID: strconv.FormatUint(tab.id, 10)}
		}

		// Foreground popup stays in scoped host and is tracked on source.
		front := r.browserPopup(origin, "https://popup-front.invalid/", true)
		if front == nil || front.source != source || front.node != peerNode || front.conversation != peerSession.String() || front.background {
			t.Fatalf("foreground scoped popup: %+v", front)
		}
		if r.App.Page != route || r.App.Panel.Active != tabOf(front) {
			t.Fatalf("foreground popup left module page or did not activate: page=%q active=%v", r.App.Page, r.App.Panel.Active)
		}
		if _, tracked := source.tabs[tabOf(front)]; !tracked {
			t.Fatal("foreground popup was not tracked on source")
		}

		// Background popup stays behind active tab without opening a collapsed panel.
		origin.background = true
		r.App.PanelOpen = false
		behind := r.browserPopup(origin, "https://popup-behind.invalid/", false)
		if behind == nil || !behind.background || behind.source != source || r.App.PanelOpen || r.App.Panel.Active != tabOf(front) {
			t.Fatalf("background scoped popup: %+v open=%v active=%v", behind, r.App.PanelOpen, r.App.Panel.Active)
		}
		if _, tracked := source.tabs[tabOf(behind)]; !tracked {
			t.Fatal("background popup was not tracked on source")
		}
		origin.background = false

		// Non-gesture cap applies in scoped host and does not reveal collapsed panel on rejection.
		for {
			if r.browserPopup(origin, "https://popup-script.invalid/", false) == nil {
				break
			}
		}
		if browserTabCount(r.App.Panel.Tabs) != browserPopupTabs {
			t.Fatalf("scoped popup count = %d, want %d", browserTabCount(r.App.Panel.Tabs), browserPopupTabs)
		}
		r.App.PanelOpen = false
		if r.browserPopup(origin, "https://popup-over-cap.invalid/", false) != nil || r.App.PanelOpen {
			t.Fatalf("over-cap non-gesture popup opened or revealed collapsed panel: open=%v", r.App.PanelOpen)
		}

		// Dead source rejects popups.
		alive = false
		if r.browserPopup(origin, "https://popup-dead.invalid/", true) != nil {
			t.Fatal("dead source should not open popups")
		}
		alive = true

		// Browser tool calls operate on live writable explicit-source tabs without leaving module page.
		var listed struct {
			Tabs []struct {
				ID uint64 `json:"id"`
			} `json:"tabs"`
		}
		plan := r.planBrowserCall(peerNode, peerSession.String(), browserRequest{Action: "tabs"})
		if plan.result == nil || plan.result.Ok == nil || json.Unmarshal(*plan.result.Ok, &listed) != nil || len(listed.Tabs) != browserPopupTabs {
			t.Fatalf("tabs call on live scoped source: %+v, count=%d", plan.result, len(listed.Tabs))
		}

		// Focus reveals the scoped tab via OpenScopedPanel without navigating to ConversationPage.
		r.App.PanelOpen = false
		focusPlan := r.planBrowserCall(peerNode, peerSession.String(), browserRequest{Action: "focus", Tab: &origin.id})
		if focusPlan.result == nil || focusPlan.result.Ok == nil || r.App.Page != route || !r.App.PanelOpen || r.App.Panel.Active != originTab {
			t.Fatalf("focus call on scoped source: res=%+v page=%q open=%v active=%v", focusPlan.result, r.App.Page, r.App.PanelOpen, r.App.Panel.Active)
		}

		// Background open stays in scoped host and tracks on source (never moved to ConversationTabs).
		r.browser.window = new(mygo.Window)
		closePlan := r.planBrowserCall(peerNode, peerSession.String(), browserRequest{Action: "close", Tab: &behind.id})
		if closePlan.result == nil || closePlan.result.Ok == nil || r.browser.tabs[tabOf(behind).ID] != nil || r.App.HasPanelTab(tabOf(behind)) {
			t.Fatalf("close call on scoped source: res=%+v", closePlan.result)
		}
		if len(r.App.ConversationTabs(peerSession.String())) != 0 {
			t.Fatalf("scoped browser calls leaked into ConversationTabs: %v", r.App.ConversationTabs(peerSession.String()))
		}

		// Read-only or dead explicit source is excluded from agent browser tool calls.
		source.readOnly = true
		roPlan := r.planBrowserCall(peerNode, peerSession.String(), browserRequest{Action: "tabs"})
		listed.Tabs = nil
		if roPlan.result == nil || roPlan.result.Ok == nil || json.Unmarshal(*roPlan.result.Ok, &listed) != nil || len(listed.Tabs) != 0 {
			t.Fatalf("read-only scoped source tabs should be hidden from browser calls: %+v", roPlan.result)
		}
		if closeRO := r.planBrowserCall(peerNode, peerSession.String(), browserRequest{Action: "close", Tab: &origin.id}); closeRO.result == nil || closeRO.result.Err == nil || closeRO.result.Err.Code != protocol.ErrorCodeNotFound {
			t.Fatalf("read-only scoped tab should not be closable by agent: %+v", closeRO.result)
		}
		source.readOnly = false

		alive = false
		deadPlan := r.planBrowserCall(peerNode, peerSession.String(), browserRequest{Action: "tabs"})
		listed.Tabs = nil
		if deadPlan.result == nil || deadPlan.result.Ok == nil || json.Unmarshal(*deadPlan.result.Ok, &listed) != nil || len(listed.Tabs) != 0 {
			t.Fatalf("dead scoped source tabs should be hidden from browser calls: %+v", deadPlan.result)
		}

		// Retiring source releases all tracked tabs in browserFrame.
		source.retired = true
		delete(r.conversationResourceSources, source)
		r.browserFrame()
		if len(r.browser.tabs) != 0 || len(r.App.Panel.Tabs) != 0 {
			t.Fatalf("retiring source left browser tabs behind: tabs=%d panel=%v", len(r.browser.tabs), r.App.Panel.Tabs)
		}
	})
}

func TestBrowserPickBindsExactScopedSourceAndGuardsReadOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const route shell.Page = "example.com/desk"
		scope := "chat/1"
		page := shell.NativePage{
			Page:    route,
			Feature: shell.Feature{ID: string(route), Label: "Desk", Icon: icons.Terminal},
			BindWindow: func(shell.WindowContext) shell.WindowBinding {
				return shell.WindowBinding{
					Render: func(*ui.Context) {},
					Slots: func() shell.WorkspaceSlots {
						return shell.WorkspaceSlots{PanelScope: func() string { return scope }}
					},
				}
			},
		}
		r, localSession, _ := browserSourceFixture(t, page)
		peerNode := protocol.NodeID{2}
		peerSession := protocol.SessionID{20}
		peer := browserSourcePeerRuntime(t, r, peerNode, peerSession)

		r.App.Navigate(route)
		r.App.SyncNativePages()
		r.App.RevealDetails()
		host := r.App.CapturePanelHost(scope)
		if host == (shell.PanelHost{}) {
			t.Fatal("failed to capture scoped panel host")
		}
		mountedTarget := &viewmodel.Conversation{ID: peerSession.String(), Node: peerNode.String()}
		alive, writable := true, true
		source := &conversationResourceSource{
			id:       "pick-gen",
			host:     host,
			owner:    peer,
			target:   mountedTarget,
			session:  peerSession.String(),
			valid:    func() bool { return alive && r.App.ShowsPanelHost(host) },
			canWrite: func() bool { return writable },
		}
		var open panel.Tab
		if !r.App.OpenScopedPanel(host, func(s *panel.State) { open = s.AddBrowser(true) }) {
			t.Fatal("failed to open scoped tab")
		}
		tab := r.bindBrowserTab(open.ID, peerNode, peerSession.String(), source)
		source.track(open)

		var jpegBuf bytes.Buffer
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		img.Set(0, 0, color.RGBA{R: 120, G: 180, B: 240, A: 255})
		if err := jpeg.Encode(&jpegBuf, img, nil); err != nil {
			t.Fatal(err)
		}
		picture := jpegBuf.Bytes()
		element := &browserElement{URL: "https://picked.invalid/", Title: "Picked", Selector: "#btn", Tag: "button", Text: "Save"}

		var step func(*ui.Context)
		tester := ui.NewTester(func(c *ui.Context) {
			if step != nil {
				fn := step
				step = nil
				fn(c)
			}
		}, 480, 320)
		run := func(fn func(*ui.Context)) {
			step = fn
			tester.Frame()
		}

		// Live writable scoped source attaches to mountedTarget's composer, not Sidebar.Selected.
		run(func(c *ui.Context) {
			if !r.browserAttachElement(c, tab, element, picture) {
				t.Fatal("writable scoped browserAttachElement failed")
			}
		})
		if got := len(r.App.Composer(peerSession.String()).Attachments); got != 2 {
			t.Fatalf("scoped composer attachments = %d, want 2", got)
		}
		if got := len(r.App.Composer(localSession.String()).Attachments); got != 0 {
			t.Fatalf("local focused conversation composer received scoped pick: %d", got)
		}

		// Unwritable (canWrite=false), readOnly, or dead scoped source refuses and ends pick.
		ended := 0
		for _, mutate := range []func(){
			func() { writable = false },
			func() { writable = true; source.readOnly = true },
			func() { source.readOnly = false; alive = false },
		} {
			mutate()
			tab.pick = &browserPick{token: "tok", cancel: func() { ended++ }}
			run(func(c *ui.Context) {
				if r.browserAttachElement(c, tab, element, picture) {
					t.Fatal("unsafe scoped browserAttachElement should be refused")
				}
			})
			if tab.pick != nil {
				t.Fatal("refused scoped pick was not ended")
			}
		}
		if ended != 3 || len(r.App.Composer(peerSession.String()).Attachments) != 2 {
			t.Fatalf("refused scoped picks changed composer or did not cancel: ended=%d attachments=%d", ended, len(r.App.Composer(peerSession.String()).Attachments))
		}
	})
}
