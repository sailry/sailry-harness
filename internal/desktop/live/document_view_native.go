package live

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func previewWebView(c *ui.Context, key string, view ui.NativeWebView, edges previewEdges) {
	page := ui.WebView(view).Key(key).Style(s.Grow(1))
	if edges == 0 {
		return
	}
	page.Style(s.Dynamic(func() s.Attr {
		radius := kit.WorkspaceInnerRadius(theme.Of(c))
		// MyGo beta.14 derives the native hole and hit mask from the scalar
		// radius minus padding, ignoring per-corner radii. Extend the box on
		// a square edge so its padding leaves the page's content box intact.
		switch edges {
		case previewTop:
			return s.Of(s.Radius(radius), s.PaddingBottom(radius), s.MarginBottom(-radius))
		case previewBottom:
			return s.Of(s.Radius(radius), s.PaddingTop(radius), s.MarginTop(-radius))
		default:
			return s.Radius(radius)
		}
	}))
}

func previewLoading(c *ui.Context, key string, spinner bool) {
	row := ui.Row().Key(key).Style(s.Grow(1))
	if spinner {
		row.Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Loader(c, 20) })
	}
}

type previewSurface struct {
	html    *documentView
	rich    *richDocView
	palette *theme.Palette
	font    float32
	locale  string
	covered bool
}

// Hold the page outside the changing surface. An occluding dialog replaces
// the surface only, not the server registration, scroll state or relay.
func (r *Runtime) mountPreviewPage(c *ui.Context, state *browserState, key previewPlacement, draw func(previewSurface, func() bool, func())) bool {
	if state.placements == nil {
		state.placements = make(map[previewPlacement]int)
	}
	state.placements[key]++
	mounted := true
	ui.OnCleanup(func() {
		mounted = false
		if state.placements[key] > 1 {
			state.placements[key]--
			return
		}
		delete(state.placements, key)
		state.releasePlacement(key)
	})
	// The view may be created by a standalone probe without a mounted shell.
	changed := ui.NewSignal(uint64(0))
	ui.DynamicOn(func() previewSurface {
		changed.Get()
		if r.App != nil {
			r.App.Observe()
		}
		v := previewSurface{palette: theme.Of(c), font: c.Theme().FontSize, locale: c.Locale()}
		if key.rich {
			v.rich = state.docViews[key.id]
			v.covered = r.filePreview != nil && r.filePreview.open && !strings.HasPrefix(key.id, "dialog-preview/")
		} else {
			v.html = state.documents[key.id]
		}
		return v
	}, func(surface previewSurface) {
		current := true
		ui.OnCleanup(func() { current = false })
		draw(surface, func() bool { return mounted && current }, func() {
			if mounted && current {
				changed.Set(changed.Peek() + 1)
			}
		})
	})
	return true
}

func (r *Runtime) bindDocumentState(c *ui.Context, doc *documentView) {
	ui.Effect(func() {
		if r.App != nil {
			r.App.Observe()
		}
		if !doc.view.IsDestroyed() {
			r.syncDocument(c, doc)
		}
	})
}
