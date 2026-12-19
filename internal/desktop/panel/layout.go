//go:build !mygo1

package panel

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The side list's width beside its document: 220 at first, dragged between
// sideMin and sideMax, the main area keeping sideMin.
const (
	sideWidth = 220
	sideMin   = 180
	sideMax   = 480
	handle    = 6
	pairGap   = 10
)

// One rule lays out Files and Git lists inside the conversation panel's
// tabs. Full-page lists use the Shell's details column.
const (
	// stackBelow is the host width under which the list goes above the
	// document: the list's first width and a 500 DIP document no longer fit
	// side by side. The panel's first width (560) stacks.
	stackBelow = sideWidth + 500
	// stackSlack is how much wider a stacked host gets before it goes back
	// side by side, so the pointer resting at the threshold flips nothing.
	stackSlack = 8
	// diffSplitMin is the least document width that shows a diff side by
	// side: two columns of 320, about forty characters each past the gutter.
	diffSplitMin = 640
	// ListShare is the stacked list's first share of the height; a drag
	// keeps it between listShareMin and listShareMax.
	ListShare    = 0.38
	listShareMin = 0.2
	listShareMax = 0.7
	// A stacked list keeps its bars and three rows under a drag.
	filesLeast = barHeight + 3*rowHeight
	gitLeast   = 3*barHeight + 3*rowHeight
)

// hostLayout remembers the panel's width and whether its list stacks. A
// tab's box is new with every tab, so the layout belongs to the window.
type hostLayout struct {
	width          float32
	known, stacked bool
}

type hostKey struct{}

// layoutOf starts stacked until the panel has a measured width.
func layoutOf(c *ui.Context, box ui.Element) *hostLayout {
	h := ui.Local(c.Root(), hostKey{}, func() hostLayout { return hostLayout{stacked: true} })
	w := box.LayoutBounds().W
	if w <= 0 {
		return h
	}
	switch {
	case !h.known:
		h.stacked = w < stackBelow
	case h.stacked:
		h.stacked = w < stackBelow+stackSlack
	default:
		h.stacked = w < stackBelow
	}
	h.width, h.known = w, true
	return h
}

// listShare is a window's share of the height for a stacked list: its
// owner's (BindListShare) or, in a window without one, its own.
type listShare struct {
	bound *float32
	own   float32
}

type listShareKey struct{}

// BindListShare makes share the window's stacked list height, a share of
// the host's, which its owner keeps across launches; it runs before the
// window's panel and pages are built. 0 is ListShare.
func BindListShare(c *ui.Context, share *float32) {
	ui.Local(c.Root(), listShareKey{}, func() listShare { return listShare{} }).bound = share
}

func shareOf(c *ui.Context) *float32 {
	v := ui.Local(c.Root(), listShareKey{}, func() listShare { return listShare{} })
	s := &v.own
	if v.bound != nil {
		s = v.bound
	}
	if *s <= 0 {
		*s = ListShare
	}
	*s = min(max(*s, listShareMin), listShareMax)
	return s
}

// A full page owns its gutter. In a pair the host already insets the
// viewport, so Git only needs the same inner gutter as its controls.
const GitRowInset = 6

type documentLayout struct {
	inset             float32
	preview, fitFiles bool
}

func documentLayoutOf(c *ui.Context) *documentLayout {
	return ui.Local(c.Root(), documentLayout{}, func() documentLayout {
		return documentLayout{inset: kit.PanelInset}
	})
}

// pair lays out a list and its document in a host. With room they sit side
// by side: the main area, then the list at its own width past a drag
// handle. Custom, not MyGo's Split: that sizes its first pane, so keeping
// the list's width meant converting it from the last frame's layout, and a
// first frame (a page switched to, a tab chosen, the panel opening) drew
// the main area at its minimum. Under stackBelow they stack: the list on
// top, taking its share of the host height, then the
// same handle and the document in the rest. least is the list's least
// height under a drag: its bars and a few rows.
func pair(c *ui.Context, key string, side *float32, least float32, listOnlyWhenStacked bool, main func(narrow, stacked bool), list func(bool)) {
	box := ui.Box(c.Key(key)).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch).Clip()
	h := layoutOf(c, box)
	room := h.width
	if !h.stacked {
		room -= *side + pairGap
	}
	narrow := h.known && room < diffSplitMin || !h.known && h.stacked
	document := func() {
		doc := ui.Column(c.Key("main")).MinWidth(0).MinHeight(0).Radius(theme.Of(c).Radius).Clip()
		preview := h.stacked && key == "changes"
		if preview {
			doc.Shrink(0).MaxHeightPercent(100 - max(.5, *shareOf(c))*100)
		} else {
			doc.Grow(1)
		}
		doc.Children(func() {
			layout := documentLayoutOf(c)
			previous := *layout
			defer func() { *layout = previous }()
			*layout = documentLayout{}
			if key == "changes" {
				*layout = documentLayout{inset: GitRowInset, preview: preview}
			}
			main(narrow, h.stacked)
			if preview && !layout.fitFiles {
				doc.BasisPercent(100)
			}
		})
	}
	if !h.stacked {
		box.Row().Children(func() {
			document()
			divider(c, side, h.width-pairGap)
			ui.Column(c.Key("side")).Width(*side).Shrink(0).MinHeight(0).Children(func() { list(false) })
		})
		return
	}
	share := shareOf(c)
	height := box.LayoutBounds().H
	if key == "files" {
		// Move a full-size document with the tree's lower edge. The exit
		// copy lets the editor release its resources immediately on close.
		target := float32(1)
		if listOnlyWhenStacked {
			target = 0
		}
		slide := ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0, 0, 1)}
		box.Column().Children(func() {
			stack := ui.Column(c.Key("stacked-files")).Fill().MinWidth(0).MinHeight(0).Clip()
			progress := stack.AnimateTo("document", target, slide)
			stack.Children(func() {
				listHeight := *share + (1-progress)*(1-*share)
				top := ui.Column(c.Key("side")).HeightPercent(listHeight * 100).Shrink(0).MinHeight(0).Clip()
				top.Children(func() { list(true) })
				if listOnlyWhenStacked {
					return
				}
				ui.Column(c.Key("drawer")).HeightPercent((1 - *share) * 100).Shrink(0).MinWidth(0).MinHeight(0).Transition(ui.ElementTransition{
					Animation: &slide, Colors: true, Exit: &ui.Motion{YPercent: 100, Opacity: 1},
				}).Children(func() {
					grip(c, share, top.LayoutBounds().H, height, least, true)
					document()
				})
			})
		})
		return
	}
	box.Column().Children(func() {
		// Keep at least half the panel for the repository, including its
		// commit controls. A drag can give it more room.
		top := ui.Column(c.Key("side")).Shrink(0).MinHeight(0)
		if key == "changes" {
			top.Grow(1).Height(0).Clip()
			least = max(least, height/2)
		} else {
			top.MaxHeightPercent(*share * 100)
		}
		top.Children(func() { list(true) })
		grip(c, share, top.LayoutBounds().H, height, least, false)
		document()
	})
}

// The gutter reserves its own width so the drag target never covers the
// document scrollbar or the list controls.
func divider(c *ui.Context, side *float32, w float32) {
	p := theme.Of(c)
	h := ui.Box(c.Key("divider")).Width(pairGap).Cursor(ui.CursorResizeEW).Shrink(0).Center()
	if h.Hovered() || h.Pressed() {
		h.Children(func() { ui.Box(c).Size(3, 40).Radius(2).Background(p.MutedForeground) })
	}
	if dx, _, ok := h.Dragged(); ok {
		limit := float32(sideMax)
		if w > 0 {
			limit = min(limit, max(w-sideMin, sideMin))
		}
		*side = min(max(*side-dx, sideMin), limit)
	}
}

// grip is divider between a stacked list and its document: dragging down
// gives the list more of the height, from the height it has (a list of few
// rows is no higher than they are), and a double click puts the first share
// back.
func grip(c *ui.Context, share *float32, list, height, least float32, persistent bool) {
	p := theme.Of(c)
	h := ui.Box(c.Key("divider")).Cursor(ui.CursorResizeNS).Shrink(0).Role(ui.RoleSplitter).Center()
	if persistent {
		// Leave six pixels on either side of the bar, clear of both controls.
		h.Height(15)
	} else {
		h.Height(handle).Margin(-handle/2, 0).ZIndex(1)
	}
	active := h.Hovered() || h.Pressed()
	if persistent || active {
		color := p.MutedForeground
		if active && persistent {
			color = p.Foreground
		}
		h.Children(func() { ui.Box(c).Size(40, 3).Radius(2).Background(color).PassThrough() })
	}
	if _, dy, ok := h.Dragged(); ok && dy != 0 && height > 0 {
		lo := min(max(listShareMin, least/height), listShareMax)
		*share = min(max((list+dy)/height, lo), listShareMax)
	}
	if h.DoubleClicked() {
		*share = ListShare
	}
}
