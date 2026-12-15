package conversation

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// Zoom limits of the image viewer.
const (
	MinZoom = kit.MinZoom
	MaxZoom = kit.MaxZoom
)

// Viewer is the image viewer's state over a message's pictures: Kit's Viewer,
// whose methods zoom, pan, turn, flip and step it.
type Viewer = kit.Viewer[Image]

// viewer draws the image viewer over the window while open (kit's
// ImageViewer). Copy, Save and Open go to the shell.
func (s *State) viewer(c *ui.Context, session string, actions Actions, sess *Session) {
	kit.ImageViewer(c, s.viewOf(session), func(im Image) kit.ViewerItem {
		// Hand playback to the viewer without retaining a player in the gallery.
		if sess != nil && sess.ResolveImage != nil && im.Source == nil {
			tile := sess.ResolveImage(session, im)
			if tile.Animation != nil && (im.OriginalRevision == "" || tile.OriginalRevision == im.OriginalRevision) {
				return kit.ViewerItem{Source: tile.Source, Animation: tile.Animation, Name: im.Name}
			}
		}
		source := im.Source
		if sess != nil && sess.ResolveViewerImage != nil {
			source = sess.ResolveViewerImage(session, im)
		}
		return kit.ViewerItem{Source: source, Name: im.Name}
	}, actions.ImageAction)
}
