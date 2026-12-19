//go:build mygo1

package live

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Only a finished read, a change of renderer or a source toggle replaces the
// body. In particular, progress and unrelated panel changes keep the editor.
type previewKey struct {
	state                     conversation.PreviewState
	available, failed, source bool
}

func (root *Runtime) previewKey(id string, state conversation.PreviewState) previewKey {
	key := previewKey{state: state}
	if b := root.browser; b != nil {
		key.available = b.available
		_, failed := b.docFailed[id]
		key.failed = b.docServerFailed || failed
	}
	return key
}

// A failed rich preview falls back to text. Keep the failure until that
// tab leaves, otherwise disposing the native branch would retry every update.
func (root *Runtime) retainPreviewFallback(id string) {
	b := root.browser
	if b == nil {
		return
	}
	if b.fallbacks == nil {
		b.fallbacks = make(map[string]int)
	}
	b.fallbacks[id]++
	ui.OnCleanup(func() {
		if b.fallbacks[id] > 1 {
			b.fallbacks[id]--
			return
		}
		delete(b.fallbacks, id)
		delete(b.docFailed, id)
	})
}

func (root *Runtime) mountDocumentPreview(state *documentTabPreview, id string, source func() bool, draw func()) {
	root.retainPreviewFallback(id)
	ui.DynamicOn(func() previewKey {
		root.App.Observe()
		state.mu.Lock()
		defer state.mu.Unlock()
		key := root.previewKey(id, state.file.State)
		key.source = source()
		return key
	}, func(previewKey) { draw() })
}

func (root *Runtime) notifyPreviewChange()                  { root.App.Notify() }
func (state *documentTabPreview) setProgress(share float64) { state.view.SetProgress(share) }

func drawDocumentPreview(c *ui.Context, v *fileview.View, id string, file conversation.File, callbacks fileview.Callbacks, htmlPreview, source bool, toggle func()) {
	ui.Column().Key(id).Style(s.Size(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		ui.Row().Key("toolbar").Style(s.Height(36), s.PaddingX(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Of(c).Border })).Label(i18n.T(c, "content_preview")).Children(func() {
			fileview.Title(c, file)
			if htmlPreview {
				icon, label := icons.FileCode, "content_source"
				if source {
					icon, label = icons.Eye, "content_preview"
				}
				kit.IconButton(c, icon, i18n.T(c, label), 32, false).Key("html-mode").OnClick(toggle)
			}
			fileview.Tools(c, file, callbacks)
		})
		fileview.Content(c, v, id, file, callbacks)
	})
}
