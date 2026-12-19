//go:build !mygo1

package live

import (
	"cmp"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func mountArtifactPreview(_ *Runtime, _ *crossArtifactPreview, draw func()) { draw() }
func drawArtifactPreview(c *ui.Context, v *fileview.View, pageID string, loading bool, errMsg string, file conversation.File, ready func() fileview.Callbacks) {
	if loading {
		ui.Column(c.Key("artifact-loading")).Fill().Center().Children(func() {
			kit.Loader(c, 18)
		})
		return
	}
	if errMsg != "" || file.ID == "" {
		ui.Box(c.Key("artifact-error")).Fill().Padding(16).Children(func() {
			kit.EmptyBox(c, "empty", cmp.Or(errMsg, i18n.T(c, "unavailable")))
		})
		return
	}
	drawDocumentPreview(c, v, pageID, file, ready(), false, false, nil)
}
