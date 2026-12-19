package live

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/docviewer"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"lukechampine.com/blake3"
)

type richDocumentSource struct {
	edges     previewEdges
	id        string
	name      string
	digest    string
	data      []byte
	immutable bool
	resource  *conversationResourceSource
}

type richDocumentPayload struct {
	name        string
	digest      string
	data        []byte
	fallback    fileview.Document
	hasFallback bool
}

type cachedDocDigest struct {
	ptr    uintptr
	length int
	head   [64]byte
	mid    [64]byte
	tail   [64]byte
	digest string
}

type richDocView struct {
	view             *mygo.WebView
	name             string
	digest           string
	viewerURL        string
	resource         *conversationResourceSource
	release          func()
	shown            bool
	loaded           bool
	syncing          bool
	loadGen          uint64
	dark             bool
	locale           string
	background       string
	themeJSON        string
	appliedDark      bool
	appliedThemeJSON string
	appliedLocale    string
	lastPalette      *theme.Palette
	lastFontSize     float32
}

func (d *richDocView) close() {
	if d.release != nil {
		d.release()
		d.release = nil
	}
	if d.view != nil && !d.view.IsDestroyed() {
		d.view.Destroy()
	}
}

func richDocumentDigest(data []byte) string {
	return fmt.Sprintf("%x", blake3.Sum256(data))
}

func cachedRichDocumentDigest(state *browserState, id string, data []byte) string {
	if len(data) == 0 {
		return ""
	}
	// Use uintptr so the cache never pins caller backing arrays in the Go heap.
	ptr := uintptr(unsafe.Pointer(unsafe.SliceData(data)))
	var head, mid, tail [64]byte
	copy(head[:], data)
	if len(data) > len(mid) {
		start := (len(data) - len(mid)) / 2
		copy(mid[:], data[start:start+len(mid)])
		copy(tail[:], data[len(data)-len(tail):])
	} else {
		copy(mid[:], data)
		copy(tail[:], data)
	}
	if state != nil {
		if prev, ok := state.docDigests[id]; ok && prev.ptr == ptr && prev.length == len(data) &&
			bytes.Equal(prev.head[:], head[:]) && bytes.Equal(prev.mid[:], mid[:]) && bytes.Equal(prev.tail[:], tail[:]) {
			return prev.digest
		}
	}
	digest := richDocumentDigest(data)
	if state != nil {
		if state.docDigests == nil {
			state.docDigests = map[string]cachedDocDigest{}
		}
		state.docDigests[id] = cachedDocDigest{ptr: ptr, length: len(data), head: head, mid: mid, tail: tail, digest: digest}
	}
	return digest
}

func (r *Runtime) richDocumentAvailable() bool {
	root := r.localRuntime()
	return root.browserAvailable.Load() && docviewer.BundleReady()
}

func flushRichDocState(root *Runtime, state *browserState, id string, entry *richDocView) {
	if entry == nil || !entry.loaded || entry.syncing || entry.view == nil || entry.view.IsDestroyed() {
		return
	}
	if entry.dark == entry.appliedDark && entry.themeJSON == entry.appliedThemeJSON && entry.locale == entry.appliedLocale {
		return
	}
	dark, themeJSON, locale := entry.dark, entry.themeJSON, entry.locale
	gen := entry.loadGen
	page := entry.view.Page()
	locArg, _ := json.Marshal(locale)
	script := fmt.Sprintf("window.sailryDocViewer?.setState(%t,%s,%s)", dark, themeJSON, string(locArg))
	entry.syncing = true
	root.async(func() {
		if entry.view != nil && !entry.view.IsDestroyed() {
			_, _ = page.Eval(script)
		}
		root.enqueue(func(*ui.Context) {
			entry.syncing = false
			if root.ctx.Err() != nil || root.browser != state || state.docViews[id] != entry {
				return
			}
			if entry.loadGen == gen {
				entry.appliedDark = dark
				entry.appliedThemeJSON = themeJSON
				entry.appliedLocale = locale
			}
			flushRichDocState(root, state, id, entry)
		})
	})
}

func (r *Runtime) ensureDocViewerServer() (*docviewer.Server, error) {
	root := r.localRuntime()
	if root.browser == nil {
		return nil, fmt.Errorf("browser state unavailable")
	}
	if root.browser.docServer != nil {
		return root.browser.docServer, nil
	}
	srv, err := docviewer.Start()
	if err != nil {
		return nil, err
	}
	root.browser.docServer = srv
	return srv, nil
}

// richDocumentView renders a rich document (PDF, Office, OFD, eBook, etc.)
// inside an isolated loopback-only WebView powered by flyfish-dev/file-viewer.
// It returns false when WebView or the embedded bundle is unavailable so
// callers can fall back to native rendering.
func (r *Runtime) richDocumentView(c *ui.Context, source richDocumentSource) bool {
	if source.id == "" || len(source.data) == 0 {
		return false
	}
	if source.resource != nil && !source.resource.alive() {
		return false
	}
	root := r.localRuntime()
	state := root.browser
	if state == nil || !state.available || state.docServerFailed || !docviewer.BundleReady() {
		return false
	}
	id := source.id
	if state.docSeen == nil {
		state.docSeen = make(map[string]bool)
	}
	state.docSeen[id] = true
	if state.docFailed != nil && state.docFailed[id] == source.digest {
		return false
	}
	if state.docViews == nil {
		state.docViews = map[string]*richDocView{}
	}
	return root.mountPreviewPage(c, state, previewPlacement{id: id, rich: true}, func(active func() bool, refresh func()) {
		root.drawRichPage(c, state, source, id, active, refresh)
	})
}

func (root *Runtime) drawRichPage(c *ui.Context, state *browserState, source richDocumentSource, id string, active func() bool, refresh func()) {
	entry := state.docViews[id]
	// Non-destructive modal occlusion: keep background WebViews alive (preserving
	// scroll/page/sheet state) without mounting them underneath an active dialog.
	if fp := root.filePreview; fp != nil && fp.open && !strings.HasPrefix(id, "dialog-preview/") {
		if entry != nil {
			entry.shown = true
		}
		previewLoading(c, "rich-document-occluded", false)
		return
	}
	p := theme.Of(c)
	fontSize := c.Theme().FontSize
	dark := p.Dark
	locale := c.Locale()
	themeName := "light"
	if dark {
		themeName = "dark"
	}
	var bg, themeJSON string
	themeDirty := entry == nil || entry.view == nil || entry.view.IsDestroyed() || entry.lastPalette != p || entry.lastFontSize != fontSize
	if themeDirty {
		themeVars := documentTheme(p, fontSize)
		bg = themeVars["background"]
		themeEncoded, _ := json.Marshal(themeVars)
		themeJSON = string(themeEncoded)
	} else {
		bg = entry.background
		themeJSON = entry.themeJSON
	}
	navigating := entry == nil || entry.view == nil || entry.view.IsDestroyed() || entry.digest != source.digest || entry.name != source.name
	if navigating {
		root.enqueue(func(*ui.Context) {
			defer refresh()
			if !active() || root.ctx.Err() != nil || root.browser != state || state.window == nil || state.window.IsDestroyed() || !state.available || state.docServerFailed {
				return
			}
			if source.resource != nil && !source.resource.alive() {
				return
			}
			if state.docFailed != nil && state.docFailed[id] == source.digest {
				return
			}
			srv, err := root.ensureDocViewerServer()
			if err != nil {
				state.docServerFailed = true
				root.Report(err)
				return
			}
			current := state.docViews[id]
			if current != nil && current.view != nil && !current.view.IsDestroyed() && current.digest == source.digest && current.name == source.name {
				return
			}
			register := srv.Register
			if source.immutable {
				register = srv.RegisterImmutable
			}
			docURL, release := register(source.name, source.data)
			viewerURL := srv.ViewerURL(docURL, source.name, themeName, locale, bg, themeJSON)
			if current != nil && current.view != nil && !current.view.IsDestroyed() {
				if current.release != nil {
					current.release()
				}
				current.name = source.name
				current.digest = source.digest
				current.viewerURL = viewerURL
				current.resource = source.resource
				current.release = release
				current.loaded = false
				current.loadGen++
				current.dark = dark
				current.locale = locale
				current.background = bg
				current.themeJSON = themeJSON
				current.appliedDark = dark
				current.appliedThemeJSON = themeJSON
				current.appliedLocale = locale
				current.lastPalette = p
				current.lastFontSize = fontSize
				_ = current.view.SetBackgroundColor(bg)
				if err := current.view.Page().LoadURL(viewerURL); err != nil {
					if state.docFailed == nil {
						state.docFailed = map[string]string{}
					}
					state.docFailed[id] = source.digest
					current.close()
					delete(state.docViews, id)
					root.Report(err)
				}
				return
			}
			view, err := state.window.NewWebView(mygo.WebViewOptions{
				Page:            documentOptions(),
				BackgroundColor: bg,
			})
			if err != nil {
				release()
				state.available = false
				root.browserAvailable.Store(false)
				root.Report(err)
				return
			}
			newEntry := &richDocView{
				view:             view,
				name:             source.name,
				digest:           source.digest,
				viewerURL:        viewerURL,
				resource:         source.resource,
				release:          release,
				loadGen:          1,
				dark:             dark,
				locale:           locale,
				background:       bg,
				themeJSON:        themeJSON,
				appliedDark:      dark,
				appliedThemeJSON: themeJSON,
				appliedLocale:    locale,
				lastPalette:      p,
				lastFontSize:     fontSize,
			}
			page := view.Page()
			page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
			page.OnWillNavigate(func(event *mygo.NavigateEvent) {
				if !srv.AllowedOrigin(event.URL) {
					event.PreventDefault()
				}
			})
			page.OnDidFinishLoad(func() {
				root.enqueue(func(*ui.Context) {
					if root.ctx.Err() != nil || root.browser != state || state.docViews[id] != newEntry {
						return
					}
					if curURL := page.URL(); curURL != "" && strings.SplitN(curURL, "#", 2)[0] != strings.SplitN(newEntry.viewerURL, "#", 2)[0] {
						return
					}
					newEntry.loaded = true
					flushRichDocState(root, state, id, newEntry)
				})
			})
			if err := page.LoadURL(viewerURL); err != nil {
				release()
				view.Destroy()
				if state.docFailed == nil {
					state.docFailed = map[string]string{}
				}
				state.docFailed[id] = source.digest
				root.Report(err)
				return
			}
			state.docViews[id] = newEntry
		})
		if entry == nil || entry.view == nil || entry.view.IsDestroyed() {
			previewLoading(c, "rich-document-loading", false)
			return
		}
	}
	entry.shown = true
	if !navigating {
		stateChanged := false
		if themeDirty {
			entry.lastPalette = p
			entry.lastFontSize = fontSize
			if entry.dark != dark || entry.background != bg || entry.themeJSON != themeJSON {
				entry.dark = dark
				entry.background = bg
				entry.themeJSON = themeJSON
				_ = entry.view.SetBackgroundColor(bg)
				stateChanged = true
			}
		}
		if entry.locale != locale {
			entry.locale = locale
			stateChanged = true
		}
		if stateChanged && entry.loaded {
			flushRichDocState(root, state, id, entry)
		}
	}
	previewWebView(c, "rich-document", entry.view, source.edges)

}
