package externalbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/sailry/sailry-harness/internal/core"
)

// Chrome configures downloads per browser context. Managed sessions share
// that context for sign-in, so use a private staging area and route each
// completed GUID to the initiating frame's session, never the newest tab.
type managedDownloads struct {
	staging string
	mu      sync.Mutex
	frames  map[cdp.FrameID]string
	pending map[string]downloadDestination
	closed  bool
	writes  sync.WaitGroup
}

type downloadDestination struct {
	dir, name string
}

func (sb *sharedBrowser) configureDownloads(ctx context.Context) error {
	root, err := core.Temporary(sb.browsers.options.Profile)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, "browser-downloads-")
	if err != nil {
		return err
	}
	d := &managedDownloads{staging: dir, frames: map[cdp.FrameID]string{}, pending: map[string]downloadDestination{}}
	sb.downloads = d
	if err := chromedp.ListenBrowser(sb.rootCtx, d.event); err != nil {
		return err
	}
	bound, cancel := bind(ctx, sb.rootCtx, 10*time.Second)
	defer cancel()
	events := true
	_, err = chromedp.CallBrowser(bound, browser.SetDownloadBehavior, browser.SetDownloadBehaviorParams{
		Behavior: browser.SetDownloadBehaviorBehaviorAllowAndName, DownloadPath: dir, EventsEnabled: &events,
	})
	return err
}

func (d *managedDownloads) close() {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.writes.Wait()
	_ = os.RemoveAll(d.staging)
}

func (d *managedDownloads) forget(dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for frame, owner := range d.frames {
		if owner == dir {
			delete(d.frames, frame)
		}
	}
	for guid, dst := range d.pending {
		if dst.dir == dir {
			delete(d.pending, guid)
		}
	}
}

func (d *managedDownloads) frame(id cdp.FrameID, dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if dir == "" {
		delete(d.frames, id)
	} else {
		d.frames[id] = dir
	}
}

func (d *managedDownloads) event(event any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	switch e := event.(type) {
	case *target.EventTargetCreated:
		if info := e.TargetInfo; info != nil && info.Type == "page" {
			if owner := d.frames[cdp.FrameID(info.OpenerID)]; owner != "" {
				d.frames[cdp.FrameID(info.TargetID)] = owner
			}
		}
	case *target.EventTargetDestroyed:
		delete(d.frames, cdp.FrameID(e.TargetID))
	case *browser.EventDownloadWillBegin:
		if dir := d.frames[e.FrameID]; dir != "" {
			d.pending[e.GUID] = downloadDestination{dir: dir, name: e.SuggestedFilename}
		}
	case *browser.EventDownloadProgress:
		if e.State == browser.DownloadProgressStateInProgress {
			return
		}
		dst := d.pending[e.GUID]
		delete(d.pending, e.GUID)
		if e.State == browser.DownloadProgressStateCompleted && safeDownloadName(e.GUID) {
			// Do filesystem work off Chrome's protocol reader. Unknown
			// owners and late completions can only discard their own file.
			d.writes.Go(func() { dst.deliver(filepath.Join(d.staging, e.GUID)) })
		}
	}
}

func safeDownloadName(name string) bool {
	return name != "." && filepath.IsLocal(name) && !strings.ContainsAny(name, "/\\:\x00")
}

func (dst downloadDestination) deliver(src string) {
	defer os.Remove(src)
	if dst.dir == "" || !safeDownloadName(dst.name) || strings.HasSuffix(dst.name, ".crdownload") {
		return
	}
	ext := filepath.Ext(dst.name)
	for i := 0; i < 10000; i++ {
		name := dst.name
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(dst.name, ext), i, ext)
		}
		// Both directories are private siblings on the same filesystem.
		// Link atomically publishes a complete file without overwriting.
		err := os.Link(src, filepath.Join(dst.dir, "downloads", name))
		if !errors.Is(err, os.ErrExist) {
			return
		}
	}
}
