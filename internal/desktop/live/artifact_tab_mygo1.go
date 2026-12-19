//go:build mygo1

package live

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func mountArtifactPreview(root *Runtime, state *crossArtifactPreview, draw func()) {
	type key struct{ loading, available bool }
	ui.DynamicOn(func() key {
		root.App.Observe()
		state.mu.Lock()
		defer state.mu.Unlock()
		return key{state.loading, root.browser != nil && root.browser.available}
	}, func(key) { draw() })
}

func drawArtifactPreview(c *ui.Context, v *fileview.View, id string, loading bool, errMsg string, file conversation.File, ready func() fileview.Callbacks) {
	if loading {
		ui.Column().Key("artifact-loading").Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Loader(c, 18) })
		return
	}
	if errMsg != "" || file.ID == "" {
		ui.Box().Key("artifact-error").Style(s.Size(s.Fill), s.Padding(16)).Children(func() { kit.EmptyBox(c, "empty", cmp.Or(errMsg, i18n.T(c, "unavailable"))) })
		return
	}
	drawDocumentPreview(c, v, id, file, ready(), false, false, nil)
}
