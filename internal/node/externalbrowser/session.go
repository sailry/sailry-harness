package externalbrowser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	viewportWidth  = 1280
	viewportHeight = 900
	pageTimeout    = 25 * time.Second
	scriptTimeout  = 15 * time.Second
	// stagedUploads is how many uploaded files a browser keeps for its pages.
	stagedUploads = 16
)

// sharedBrowser holds the Node's single shared external browser connection:
// either attached via CDP to the user's running browser (never killed on
// close) or a managed local browser using the Node's shared persistent profile.
type sharedBrowser struct {
	browsers    *Browsers
	allocCtx    context.Context
	allocCancel context.CancelFunc
	rootCtx     context.Context
	rootCancel  context.CancelFunc
	rootTarget  target.ID
	attached    bool
	profile     string
	group       *processGroup
	downloads   *managedDownloads
	refs        int
	rootInUse   bool
	closing     sync.Once
}

// Hold the launch lock through final cleanup. Otherwise a replacement can
// start on the same profile while shutdown is still removing its processes.
func (sb *sharedBrowser) release(usesRoot, graceful bool) {
	browsers := sb.browsers
	if browsers == nil {
		sb.shutdown(graceful)
		return
	}
	browsers.sharedMu.Lock()
	defer browsers.sharedMu.Unlock()
	browsers.mu.Lock()
	if usesRoot {
		sb.rootInUse = false
	}
	sb.refs--
	last := sb.refs == 0
	if last && browsers.shared == sb {
		browsers.shared = nil
	}
	browsers.mu.Unlock()
	if last {
		sb.shutdown(graceful)
	}
}

func (sb *sharedBrowser) stoppingManagedBrowser() bool {
	return !sb.attached && sb.browsers != nil && sb.browsers.ctx != nil && sb.browsers.ctx.Err() != nil
}

func (sb *sharedBrowser) shutdown(graceful bool) {
	if sb == nil {
		return
	}
	sb.closing.Do(func() {
		if sb.attached {
			// Attached mode: disconnect our WebSocket cleanly and NEVER close
			// or kill the user's browser process.
			if sb.rootCancel != nil {
				sb.rootCancel()
			}
			if sb.allocCancel != nil {
				sb.allocCancel()
			}
			return
		}
		if graceful && sb.rootCtx != nil && sb.rootCtx.Err() == nil {
			timeout := 5 * time.Second
			if sb.stoppingManagedBrowser() {
				// Leave time for process cleanup and the remaining Node services.
				timeout = 2 * time.Second
			}
			limited, cancel := context.WithTimeout(sb.rootCtx, timeout)
			_ = chromedp.Cancel(limited)
			cancel()
		}
		if sb.rootCancel != nil {
			sb.rootCancel()
		}
		if sb.allocCancel != nil {
			sb.allocCancel()
		}
		if sb.group != nil {
			sb.group.kill()
		}
		if sb.rootCtx != nil {
			if allocated := chromedp.FromContext(sb.rootCtx); allocated != nil && allocated.Allocator != nil {
				allocated.Allocator.Wait()
			}
		}
		if sb.downloads != nil {
			sb.downloads.close()
		}
		if sb.profile != "" {
			deadline := time.Now().Add(3 * time.Second)
			for killProcessesUsing(sb.profile) > 0 && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
		}
	})
}

// session is one conversation session's handle on the Node's shared browser.
type session struct {
	ctx         context.Context // the browser; done when its process/connection exits
	cancel      context.CancelFunc
	shared      *sharedBrowser
	appleScript *appleScriptSession
	tab         *tabGrant
	usesRoot    bool
	attached    bool
	profile     string // user data directory (managed mode)
	temporary   string // uploads and downloads, removed with the session
	group       *processGroup
	closing     sync.Once
	clock       clockwork.Clock
	// resumed says the shared profile already existed when this managed
	// browser started.
	resumed bool
	// uploads are the staged upload directories, oldest first. A page reads
	// a selected file when it submits or sends it, which is a later call, so
	// the copies stay until the session closes. Operations of a session run
	// one at a time, so nothing else guards the list.
	uploads []string

	windows      map[target.ID]*window
	ownedTargets map[target.ID]bool
	current      *window

	mu     sync.Mutex
	dialog dialogs
}

// window is one page target. Its frames lead from the page to the frame
// that selectors and scripts currently address.
type window struct {
	id     target.ID
	ctx    context.Context
	cancel context.CancelFunc
	frames []frame
}

type frame struct {
	// ctx is the target that renders the frame's document. A cross-site
	// frame is its own target; cancel detaches from it.
	ctx    context.Context
	cancel context.CancelFunc
	// owner is the frame element inside ctx. It is nil at a target's root.
	owner *chromedp.Node
}

// dialogs is how JavaScript dialogs are answered. A dialog blocks its page,
// so each one is answered as it opens.
type dialogs struct {
	accept bool
	text   string
	seen   bool // a dialog opened since the policy was last set
}

func (browsers *Browsers) tryAttachCDP(ctx context.Context) *sharedBrowser {
	browsers.mu.Lock()
	if browsers.shared != nil && browsers.shared.rootCtx.Err() == nil && browsers.shared.attached {
		browsers.shared.refs++
		sb := browsers.shared
		browsers.mu.Unlock()
		return sb
	}
	browsers.mu.Unlock()

	if browsers.options.DisableAttach || browsers.discover == nil {
		return nil
	}
	browsers.sharedMu.Lock()
	defer browsers.sharedMu.Unlock()

	browsers.mu.Lock()
	if browsers.shared != nil && browsers.shared.rootCtx.Err() == nil && browsers.shared.attached {
		browsers.shared.refs++
		sb := browsers.shared
		browsers.mu.Unlock()
		return sb
	}
	browsers.mu.Unlock()

	probeCtx, probeCancel := context.WithTimeout(ctx, 300*time.Millisecond)
	wsURL := browsers.discover(probeCtx)
	probeCancel()
	if wsURL == "" {
		return nil
	}
	allocCtx, allocCancel := remote.NewAllocator(browsers.processes, wsURL, remote.WithDialTimeout(3*time.Second))
	rootCtx, rootCancel := chromedp.NewContext(allocCtx, chromedp.WithDetachOnCancel())
	ready := make(chan error, 1)
	go func() {
		_, err := chromedp.Targets(rootCtx)
		ready <- err
	}()
	var err error
	select {
	case err = <-ready:
	case <-ctx.Done():
		rootCancel()
		allocCancel()
		<-ready
		return nil
	case <-browsers.ctx.Done():
		rootCancel()
		allocCancel()
		<-ready
		return nil
	}
	if err != nil {
		rootCancel()
		allocCancel()
		return nil
	}
	sb := &sharedBrowser{
		browsers:    browsers,
		allocCtx:    allocCtx,
		allocCancel: allocCancel,
		rootCtx:     rootCtx,
		rootCancel:  rootCancel,
		attached:    true,
		refs:        1,
	}
	browsers.mu.Lock()
	if browsers.shared != nil && browsers.shared.rootCtx.Err() == nil {
		browsers.shared.refs++
		existing := browsers.shared
		browsers.mu.Unlock()
		sb.shutdown(false)
		return existing
	}
	browsers.shared = sb
	browsers.mu.Unlock()
	return sb
}

func waitKillProcessesUsing(profileDir string) {
	if profileDir == "" {
		return
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for killProcessesUsing(profileDir) > 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
}

func (browsers *Browsers) acquireManaged(ctx context.Context, executable string) (*sharedBrowser, bool, bool, error) {
	browsers.mu.Lock()
	if browsers.shared != nil && browsers.shared.rootCtx.Err() == nil {
		browsers.shared.refs++
		sb := browsers.shared
		browsers.mu.Unlock()
		return sb, false, false, nil
	}
	browsers.mu.Unlock()

	browsers.sharedMu.Lock()
	defer browsers.sharedMu.Unlock()

	browsers.mu.Lock()
	if browsers.shared != nil {
		if browsers.shared.rootCtx.Err() == nil {
			browsers.shared.refs++
			sb := browsers.shared
			browsers.mu.Unlock()
			return sb, false, false, nil
		}
		stale := browsers.shared
		browsers.shared = nil
		browsers.mu.Unlock()
		stale.shutdown(false)
	} else {
		browsers.mu.Unlock()
	}

	// Fallback: launch a local browser with a shared persistent profile.
	failed := func(err error) (*sharedBrowser, bool, bool, error) {
		return nil, false, false, unavailable("managed browser startup failed: " + err.Error())
	}
	if strings.HasPrefix(executable, "ws://") || strings.HasPrefix(executable, "wss://") {
		executable = browsers.find()
	}
	if executable == "" {
		return nil, false, false, fault(protocol.ErrorCodeNotConfigured, "no supported browser is installed on the execution Node; install Google Chrome, Microsoft Edge, Brave, Arc or Chromium")
	}
	profileDir := browsers.sharedProfileDir()
	_, absent := os.Stat(profileDir)
	if err := core.PrivateDirectory(profileDir); err != nil {
		return failed(err)
	}
	options := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	options = append(options,
		chromedp.ExecPath(executable),
		chromedp.UserDataDir(profileDir),
		chromedp.ModifyCmdFunc(configureProcess),
	)
	if shouldUseVisibleWindow(browsers.options) {
		options = append(options, chromedp.VisibleWindow)
	} else {
		options = append(options, chromedp.WindowSize(viewportWidth, viewportHeight))
	}
	allocCtx, allocCancel := chromedp.NewExecAllocator(browsers.processes, options...)
	rootCtx, rootCancel := chromedp.NewContext(allocCtx)
	ready := make(chan error, 1)
	go func() { ready <- chromedp.Do(rootCtx) }()
	var err error
	select {
	case err = <-ready:
	case <-ctx.Done():
		rootCancel()
		allocCancel()
		<-ready
		if allocated := chromedp.FromContext(rootCtx); allocated != nil && allocated.Allocator != nil {
			allocated.Allocator.Wait()
		}
		waitKillProcessesUsing(profileDir)
		return nil, false, false, fault(protocol.ErrorCodeCancelled, "external browser startup cancelled")
	case <-browsers.ctx.Done():
		rootCancel()
		allocCancel()
		<-ready
		if allocated := chromedp.FromContext(rootCtx); allocated != nil && allocated.Allocator != nil {
			allocated.Allocator.Wait()
		}
		waitKillProcessesUsing(profileDir)
		return nil, false, false, unavailable("execution Node is shutting down")
	}
	var group *processGroup
	if err == nil {
		group, err = retainProcess(chromedp.FromContext(rootCtx).Browser.Process())
	}
	if err != nil {
		rootCancel()
		allocCancel()
		if group != nil {
			group.kill()
		}
		if allocated := chromedp.FromContext(rootCtx); allocated != nil && allocated.Allocator != nil {
			allocated.Allocator.Wait()
		}
		waitKillProcessesUsing(profileDir)
		return failed(err)
	}
	var rootTarget target.ID
	if c := chromedp.FromContext(rootCtx); c != nil && c.Target != nil {
		rootTarget = c.Target.TargetID
	}
	sb := &sharedBrowser{
		browsers:    browsers,
		allocCtx:    allocCtx,
		allocCancel: allocCancel,
		rootCtx:     rootCtx,
		rootCancel:  rootCancel,
		rootTarget:  rootTarget,
		attached:    false,
		profile:     profileDir,
		group:       group,
		refs:        1,
	}
	if err := sb.configureDownloads(ctx); err != nil {
		sb.shutdown(false)
		return failed(err)
	}
	browsers.mu.Lock()
	if browsers.shared != nil && browsers.shared.rootCtx.Err() == nil {
		browsers.shared.refs++
		existing := browsers.shared
		browsers.mu.Unlock()
		sb.shutdown(false)
		return existing, false, false, nil
	}
	browsers.shared = sb
	browsers.mu.Unlock()
	return sb, true, absent == nil, nil
}

func (browsers *Browsers) start(ctx context.Context, id protocol.SessionID, executable string) (*session, error) {
	failed := func(err error) (*session, error) {
		return nil, unavailable("managed browser startup failed: " + err.Error())
	}
	// 1. Priority #1: attach to a running local browser via CDP (background tab).
	shared := browsers.tryAttachCDP(ctx)
	createdShared, profileExisted := false, false
	// 2. Priority #2 (macOS): attach to a running local browser via AppleScript
	//    background tab when "Allow JavaScript from Apple Events" is enabled.
	if shared == nil && !browsers.options.DisableAttach && browsers.discoverAppleScript != nil && browsers.startAppleScript != nil {
		if app := browsers.discoverAppleScript(ctx); app != "" {
			if as, err := browsers.startAppleScript(ctx, app, browsers.clock); err == nil {
				return &session{
					ctx:         browsers.ctx,
					cancel:      func() {},
					attached:    true,
					appleScript: as,
					clock:       browsers.clock,
				}, nil
			}
		}
	}
	// 3. Priority #3: launch a managed local browser with a shared persistent profile.
	if shared == nil {
		var err error
		shared, createdShared, profileExisted, err = browsers.acquireManaged(ctx, executable)
		if err != nil {
			return nil, err
		}
	}
	tempRoot, err := core.Temporary(browsers.options.Profile)
	if err != nil {
		shared.release(false, false)
		return nil, err
	}
	temporary, err := os.MkdirTemp(tempRoot, "browser-"+id.String()+"-")
	if err != nil {
		shared.release(false, false)
		return failed(err)
	}
	downloads := filepath.Join(temporary, "downloads")
	if err := os.Mkdir(downloads, 0o700); err != nil {
		_ = os.RemoveAll(temporary)
		shared.release(false, false)
		return failed(err)
	}
	started := &session{
		ctx:          shared.rootCtx,
		cancel:       func() {},
		shared:       shared,
		attached:     shared.attached,
		profile:      shared.profile,
		temporary:    temporary,
		group:        shared.group,
		clock:        browsers.clock,
		resumed:      !shared.attached && createdShared && profileExisted,
		windows:      map[target.ID]*window{},
		ownedTargets: map[target.ID]bool{},
	}

	browsers.mu.Lock()
	claimRoot := !shared.rootInUse
	var initialTarget target.ID
	if claimRoot {
		shared.rootInUse = true
		if !shared.attached && shared.rootTarget != "" {
			initialTarget = shared.rootTarget
			shared.rootTarget = ""
		}
	}
	browsers.mu.Unlock()

	if shared.attached {
		// Failure to create a dedicated page never grants access to existing tabs.
		_, err = started.openWithContext(ctx, false)
	} else {
		if claimRoot && initialTarget != "" {
			started.usesRoot = true
			started.ownedTargets[initialTarget] = true
			err = started.adopt(&window{id: initialTarget, ctx: shared.rootCtx, cancel: func() {}})
		} else {
			// Keep managed sessions in separate windows so one session's
			// active tab cannot suppress animation frames in another.
			_, err = started.openWithContext(ctx, true)
		}
	}
	if claimRoot && !started.usesRoot {
		browsers.mu.Lock()
		shared.rootInUse = false
		if initialTarget != "" && shared.rootTarget == "" {
			shared.rootTarget = initialTarget
		}
		browsers.mu.Unlock()
	}
	if err != nil {
		started.close(false)
		return failed(err)
	}
	return started, nil
}

// close ends this session's tabs/handles and reclaims its temporary directory.
// When the last session on a managed shared browser closes, the managed browser
// exits cleanly while keeping its persistent profile on disk. When attached to
// a user's running browser, only our CDP WebSocket disconnects and the user's
// browser process and pre-existing tabs are never closed.
func (session *session) close(graceful bool) {
	session.closing.Do(func() {
		if session.tab != nil {
			session.tab.close()
			return
		}
		if session.appleScript != nil {
			session.appleScript.close()
			return
		}
		if session.shared != nil && session.shared.downloads != nil {
			session.shared.downloads.forget(session.temporary)
		}
		// Node shutdown closes the managed browser as a whole. Closing its
		// last page first can race Chromium's own shutdown and stall Browser.close.
		// Attached browsers always need explicit cleanup of our pages.
		if session.shared != nil && session.shared.rootCtx != nil && session.shared.rootCtx.Err() == nil && !session.shared.stoppingManagedBrowser() {
			// A popup can outlive its opener even when never selected.
			// Discover descendants before closing any of their openers.
			closeCtx, cancel := context.WithTimeout(session.shared.rootCtx, 2*time.Second)
			if !session.attached {
				_, _ = session.pages(closeCtx)
			}
			for id := range session.ownedTargets {
				_, _ = chromedp.CallBrowser(closeCtx, target.CloseTarget, target.CloseTargetParams{TargetID: id})
			}
			cancel()
		}
		for _, w := range session.windows {
			w.leave(0)
			if w.cancel != nil && w.ctx != session.ctx {
				w.cancel()
			}
		}
		if session.shared != nil {
			session.shared.release(session.usesRoot, graceful)
		} else if session.cancel != nil {
			session.cancel()
		}
		if session.temporary != "" {
			_ = os.RemoveAll(session.temporary)
		}
	})
}

// adopt registers a page target, makes it current and answers its dialogs.
func (session *session) adopt(opened *window) error {
	var downloads *managedDownloads
	if session.shared != nil {
		downloads = session.shared.downloads
	}
	if downloads != nil {
		downloads.frame(cdp.FrameID(opened.id), session.temporary)
	}
	err := chromedp.Listen(opened.ctx, func(event any) {
		if downloads != nil {
			switch e := event.(type) {
			case *page.EventFrameAttached:
				downloads.frame(e.FrameID, session.temporary)
			case *page.EventFrameDetached:
				downloads.frame(e.FrameID, "")
			}
		}
		dialog, ok := event.(*page.EventJavascriptDialogOpening)
		if !ok {
			return
		}
		session.mu.Lock()
		session.dialog.seen = true
		answer := page.HandleJavaScriptDialogParams{Accept: session.dialog.accept}
		if dialog.Type == page.DialogTypePrompt && answer.Accept {
			answer.PromptText = session.dialog.text
		}
		session.mu.Unlock()
		// The listener runs on the reader of this target and must not wait.
		go func() { _, _ = chromedp.Call(opened.ctx, page.HandleJavaScriptDialog, answer) }()
	})
	if err != nil {
		return err
	}
	session.windows[opened.id] = opened
	session.current = opened
	return nil
}

// pages includes script-opened pages only in the managed browser. On an
// attached browser only this session's explicitly created tabs are in scope.
func (session *session) pages(ctx context.Context) ([]*target.Info, error) {
	infos, err := chromedp.Targets(ctx)
	if err != nil {
		return nil, err
	}
	return session.ownedPages(infos), nil
}

func (session *session) ownedPages(infos []*target.Info) []*target.Info {
	if !session.attached {
		// A shared login profile does not imply shared page ownership.
		// Follow Chrome's opener links even if a nested popup is listed
		// first. Drop closed targets on every successful refresh.
		children := make(map[target.ID][]target.ID)
		live := make(map[target.ID]bool)
		var pending []target.ID
		for _, info := range infos {
			if info.Type != "page" {
				continue
			}
			if session.ownedTargets[info.TargetID] || (info.OpenerID != "" && session.ownedTargets[info.OpenerID]) {
				live[info.TargetID] = true
				pending = append(pending, info.TargetID)
			} else if info.OpenerID != "" {
				children[info.OpenerID] = append(children[info.OpenerID], info.TargetID)
			}
		}
		for len(pending) > 0 {
			last := len(pending) - 1
			opener := pending[last]
			pending = pending[:last]
			for _, id := range children[opener] {
				live[id] = true
				pending = append(pending, id)
			}
		}
		session.ownedTargets = live
	}
	var listed []*target.Info
	for _, info := range infos {
		if info.Type == "page" && session.ownedTargets[info.TargetID] {
			listed = append(listed, info)
		}
	}
	return listed
}

// open creates a page target and switches to it. When attached to a user's
// running browser and opening a tab (not a separate window), it creates a
// background tab so the browser does not steal foreground focus.
func (session *session) open(separate bool) (*window, error) {
	return session.openWithContext(session.ctx, separate)
}

func (session *session) openWithContext(callCtx context.Context, separate bool) (*window, error) {
	if callCtx == nil {
		callCtx = session.ctx
	}
	if err := callCtx.Err(); err != nil {
		return nil, err
	}
	if session.attached {
		bg := !separate
		callOpCtx, cancelCallOp := context.WithCancel(session.ctx)
		stopCallOp := context.AfterFunc(callCtx, cancelCallOp)
		created, err := chromedp.CallBrowser(callOpCtx, target.CreateTarget, target.CreateTargetParams{
			URL:        "about:blank",
			Background: &bg,
			NewWindow:  &separate,
		})
		stopCallOp()
		cancelCallOp()
		if err == nil && created.TargetID != "" {
			if callErr := callCtx.Err(); callErr != nil {
				closeCtx, closeCancel := context.WithTimeout(session.ctx, 2*time.Second)
				_, _ = chromedp.CallBrowser(closeCtx, target.CloseTarget, target.CloseTargetParams{TargetID: created.TargetID})
				closeCancel()
				return nil, callErr
			}
			ctx, cancel := chromedp.NewContext(session.ctx, chromedp.WithTargetID(created.TargetID), chromedp.WithDetachOnCancel())
			stopDo := context.AfterFunc(callCtx, cancel)
			doErr := chromedp.Do(ctx)
			if !stopDo() && doErr == nil {
				doErr = callCtx.Err()
			}
			if doErr == nil {
				opened := &window{id: created.TargetID, ctx: ctx, cancel: cancel}
				if session.ownedTargets == nil {
					session.ownedTargets = map[target.ID]bool{}
				}
				session.ownedTargets[opened.id] = true
				if err := session.adopt(opened); err != nil {
					cancel()
					return nil, err
				}
				return opened, nil
			}
			closeCtx, closeCancel := context.WithTimeout(session.ctx, 2*time.Second)
			_, _ = chromedp.CallBrowser(closeCtx, target.CloseTarget, target.CloseTargetParams{TargetID: created.TargetID})
			closeCancel()
			cancel()
		}
		if err := callCtx.Err(); err != nil {
			return nil, err
		}
		return nil, unavailable("failed to create a dedicated browser target")
	}
	if err := callCtx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := chromedp.NewContext(session.ctx, chromedp.WithNewWindow(separate))
	stopDo := context.AfterFunc(callCtx, cancel)
	err := chromedp.Do(ctx)
	if !stopDo() && err == nil {
		err = callCtx.Err()
	}
	if err != nil {
		cancel()
		return nil, err
	}
	opened := &window{id: chromedp.FromContext(ctx).Target.TargetID, ctx: ctx, cancel: cancel}
	if session.ownedTargets == nil {
		session.ownedTargets = map[target.ID]bool{}
	}
	session.ownedTargets[opened.id] = true
	if err := session.adopt(opened); err != nil {
		cancel()
		return nil, err
	}
	return opened, nil
}

// switchTo makes a page target current by handle, attaching to it when a
// page opened it.
func (session *session) switchTo(ctx context.Context, handle string) error {
	if !session.ownedTargets[target.ID(handle)] && (session.attached || session.windows[target.ID(handle)] != nil) {
		return fault(protocol.ErrorCodePermissionDenied, "only this session's own CDP tabs can be selected")
	}
	if known := session.windows[target.ID(handle)]; known != nil && known.ctx.Err() == nil {
		session.current = known
		return nil
	}
	infos, err := session.pages(ctx)
	if err != nil {
		return err
	}
	for _, info := range infos {
		if string(info.TargetID) != handle {
			continue
		}
		opts := []chromedp.ContextOption{chromedp.WithTargetID(info.TargetID)}
		if session.attached {
			opts = append(opts, chromedp.WithDetachOnCancel())
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		attached, cancel := chromedp.NewContext(session.ctx, opts...)
		stopDo := context.AfterFunc(ctx, cancel)
		err := chromedp.Do(attached)
		if !stopDo() && err == nil {
			err = ctx.Err()
		}
		if err != nil {
			cancel()
			return err
		}
		return session.adopt(&window{id: info.TargetID, ctx: attached, cancel: cancel})
	}
	return unavailable("Failed to switch window: no such window")
}

// scope is where selectors and scripts apply: the current frame's target and
// its owner element, or the page itself.
func (session *session) scope() (context.Context, *chromedp.Node, error) {
	current := session.current
	if current == nil || current.ctx.Err() != nil {
		return nil, nil, unavailable("no browser window is open; open a new tab")
	}
	if len(current.frames) == 0 {
		return current.ctx, nil, nil
	}
	innermost := current.frames[len(current.frames)-1]
	stale := innermost.ctx.Err() != nil
	if innermost.owner != nil {
		select {
		case <-innermost.owner.Invalidated:
			stale = true
		default:
		}
	}
	if stale {
		current.leave(0)
		return nil, nil, unavailable("the selected frame is gone; switched to default content")
	}
	return innermost.ctx, innermost.owner, nil
}

// leave drops the frames above depth.
func (window *window) leave(depth int) {
	for index := len(window.frames) - 1; index >= depth; index-- {
		if window.frames[index].cancel != nil {
			window.frames[index].cancel()
		}
	}
	window.frames = window.frames[:depth]
}
