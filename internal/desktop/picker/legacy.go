//go:build !mygo1

package picker

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/rows"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// arrangement is every input of the rows shown: the listing, the filter, the
// hidden-files toggle, the order, and the language the kinds are sorted in.
type arrangement struct {
	built    bool
	revision int
	filter   string
	hidden   bool
	sort     ui.SortOrder
	locale   string
}

type viewState struct {
	moved    [2]float32 // the top band's drag offset from the window centre
	typing   bool       // the address field has held keyboard focus
	arranged arrangement

	crumbs ui.ScrollState
	chosen rows.Selection[string]
	// refused is the frame in which a click or a key landed on an entry
	// the mode cannot choose.
	refused time.Time
	list    ui.ListState
	grid    ui.GridState
}

func (s *State) startView() {}

func (s *State) resetScroll(changed bool) {
	s.crumbs.X = math.MaxFloat32
	if changed {
		s.list.ScrollTo(0, ui.Start)
		s.grid.ScrollTo(0, ui.Start)
	}
}

func (s *State) deferIcon(c *ui.Context) { c.After(time.Millisecond) }

// tile is an entry's icon: the system's, image across, where the desktop
// provides it, else a glyph side across in the status color of the entry's
// class. A system icon draws its own shape inside its square, so it takes
// more room than a glyph. A chosen row or cell is filled with the neutral
// selected color, over which the icon keeps its own.
func (s *State) tile(c *ui.Context, e Entry, side, image float32) ui.Element {
	if icon, ok := s.systemImage(c, e, image); ok {
		return ui.Image(c, icon).Size(image, image).Shrink(0).Fit(ui.Contain)
	}
	p := theme.Of(c)
	icon, ink := icons.File, p.MutedForeground
	switch Class(e) {
	case "folder":
		icon, ink = icons.Folder, p.Warning
	case "text":
		icon = icons.FileText
	case "pdf":
		icon, ink = icons.FileText, p.Danger
	case "sheet":
		icon, ink = icons.FileText, p.Success
	case "code":
		icon, ink = icons.FileCode, p.Primary
	case "image":
		icon, ink = icons.FileImage, p.Success
	case "archive":
		icon, ink = icons.Archive, p.Warning
	case "package":
		icon, ink = icons.Package, p.Magenta
	case "audio":
		icon, ink = icons.Volume, p.Danger
	case "video":
		icon, ink = icons.Video, p.Danger
	}
	// The glyph alone, in its class's color: no wash behind it.
	return ui.Box(c).Size(side, side).Shrink(0).Center().Children(func() {
		ui.Icon(c, icon).FontSize(side).TextColor(ink)
	})
}
