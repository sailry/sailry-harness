package panel

import (
	"time"

	"github.com/egoist/mygo/style"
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
const GitRowInset = 6

var shares = make(map[*ui.Context]*ui.Signal[float32])

// BindListShare installs the window's persisted stacked list height before mounting its pages.
func BindListShare(c *ui.Context, share *ui.Signal[float32]) {
	shares[c] = share
	ui.OnCleanup(func() {
		if shares[c] == share {
			delete(shares, c)
		}
	})
}

func shareOf(c *ui.Context) *ui.Signal[float32] {
	share := shares[c]
	if share == nil {
		share = ui.NewSignal(float32(ListShare))
		BindListShare(c, share)
	}
	return share
}

// ClampListShare resolves missing or out-of-range preferences before layout.
func ClampListShare(v float32) float32 {
	if v <= 0 {
		return ListShare
	}
	return min(max(v, listShareMin), listShareMax)
}

type documentLayout struct {
	inset             float32
	preview, fitFiles bool
}

// A document's immediate children report whether their file list fits the
// stacked preview. The scope ends as soon as its own mount returns.
var documents = make(map[*ui.Context]*documentLayout)

func documentLayoutOf(c *ui.Context) *documentLayout {
	if d := documents[c]; d != nil {
		return d
	}
	return &documentLayout{inset: kit.PanelInset}
}

func pair(c *ui.Context, key string, side *float32, least float32, listOnlyWhenStacked bool, main func(bool, bool), list func(bool)) {
	mountPair(c, key, side, least, func() bool { return listOnlyWhenStacked }, main, list)
}

func mountPair(c *ui.Context, key string, side *float32, least float32, listOnly func() bool, main func(bool, bool), list func(bool)) {
	box := ui.Box().Key(key).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Align(style.Stretch), style.Overflow(style.Clip))
	size := box.Size()
	width := ui.NewSignal(*side)
	share := shareOf(c)
	fraction := func() float32 { return ClampListShare(share.Get()) }
	stacked := ui.NewSignal(true)
	known := false
	ui.Watch(func() float32 { return size.Get().Width }, func(w, _ float32) {
		if w <= 0 {
			return
		}
		threshold := float32(stackBelow)
		if known && stacked.Peek() {
			threshold += stackSlack
		}
		known = true
		stacked.Set(w < threshold)
	})
	box.Style(style.Direction(func() style.Axis {
		if stacked.Get() {
			return style.Vertical
		}
		return style.Horizontal
	}))
	box.Children(func() {
		ui.DynamicOn(stacked.Get, func(vertical bool) {
			document := func() {
				doc := ui.Column().Key("main").Style(style.MinWidth(0), style.MinHeight(0), style.Radius(func() float32 { return theme.Of(c).Radius }), style.Overflow(style.Clip))
				layout := &documentLayout{}
				if key == "changes" {
					layout.inset = GitRowInset
					layout.preview = vertical
				}
				if layout.preview {
					doc.Style(style.Shrink(0), style.MaxHeight(func() style.Length { return style.Percent(100 - 100*max(.5, fraction())) }))
				} else {
					doc.Style(style.Grow(1))
				}
				doc.Children(func() {
					ui.DynamicOn(func() bool {
						if key == "files" {
							return false
						}
						room := size.Get().Width
						if !vertical {
							room -= width.Get() + pairGap
						}
						return room < diffSplitMin
					}, func(narrow bool) {
						prev := documents[c]
						documents[c] = layout
						defer func() {
							if prev == nil {
								delete(documents, c)
							} else {
								documents[c] = prev
							}
						}()
						layout.fitFiles = false
						main(narrow, vertical)
						if layout.preview && !layout.fitFiles {
							doc.Style(style.Basis(style.Fill))
						}
					})
				})
			}
			if !vertical {
				document()
				divider(c, false, false, func(delta float32) {
					limit := min(float32(sideMax), max(sideMin, size.Peek().Width-pairGap-sideMin))
					*side = min(max(width.Peek()-delta, sideMin), limit)
					width.Set(*side)
				}, nil)
				ui.Column().Key("side").Style(style.Width(width), style.Shrink(0), style.MinHeight(0)).Children(func() { list(false) })
				return
			}
			top := ui.Column().Key("side").Style(style.Shrink(0), style.MinHeight(0), style.Overflow(style.Clip))
			grip := func() {
				divider(c, true, key == "files", func(delta float32) {
					height := size.Peek().Height
					if height <= 0 || delta == 0 {
						return
					}
					lo := max(float32(listShareMin), least/height)
					if key == "changes" {
						lo = max(lo, .5)
					}
					share.Set(min(max((top.LayoutBounds().H+delta)/height, lo), listShareMax))
				}, func() { share.Set(ListShare) })
			}
			if key == "files" {
				slide := ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.CubicBezier(.2, 0, 0, 1)}
				progress := ui.AnimateTo(func() float32 {
					if listOnly() {
						return 0
					}
					return 1
				}, slide)
				top.Style(style.Height(func() style.Length { return style.Percent(100 * (1 - progress.Get()*(1-fraction()))) }))
				top.Children(func() { list(true) })
				ui.Show(func() bool { return !listOnly() }, func() {
					ui.Column().Key("drawer").Style(style.Height(func() style.Length { return style.Percent((1 - fraction()) * 100) }), style.Shrink(0), style.MinHeight(0), style.MinWidth(0), style.Exit(style.TranslatePercent(0, 100)), ui.Animate(&ui.Transition{Animation: slide, Pose: true})).Children(func() { grip(); document() })
				})
				return
			}
			if key == "changes" {
				top.Style(style.Grow(1), style.Height(0))
			} else {
				top.Style(style.MaxHeight(func() style.Length { return style.Percent(fraction() * 100) }))
			}
			top.Children(func() { list(true) })
			grip()
			document()
		})
	})
}

func divider(c *ui.Context, vertical, persistent bool, move func(float32), reset func()) {
	h := ui.Box().Key("divider").Role(ui.RoleSplitter).Style(style.Shrink(0), style.Align(style.Center), style.Justify(style.Center))
	w, height := float32(3), float32(40)
	if vertical {
		w, height = 40, 3
		h.Style(style.Cursor(style.CursorResizeNS))
		if persistent {
			h.Style(style.Height(15))
		} else {
			h.Style(style.Height(handle), style.Margin(-handle/2, 0), style.ZIndex(1))
		}
	} else {
		h.Style(style.Width(pairGap), style.Cursor(style.CursorResizeEW))
	}
	hover, drag := ui.NewSignal(false), ui.NewSignal(false)
	var last float32
	h.OnHover(hover.Set).OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		at := ev.Window.X
		if vertical {
			at = ev.Window.Y
		}
		switch ev.Kind {
		case ui.PointerPress:
			last = at
			drag.Set(true)
			if ev.Clicks == 2 && reset != nil {
				reset()
			}
		case ui.PointerMove:
			if drag.Peek() {
				move(at - last)
				last = at
			}
		case ui.PointerCancel, ui.PointerRelease:
			drag.Set(false)
		}
	}).Children(func() {
		ui.Box().PassThrough(true).Style(style.Width(w), style.Height(height), style.Radius(2), style.Background(func() style.Color {
			p := theme.Of(c)
			if hover.Get() || drag.Get() {
				if persistent {
					return p.Foreground
				}
				return p.MutedForeground
			}
			if persistent {
				return p.MutedForeground
			}
			return p.MutedForeground.Alpha(0)
		}))
	})
}
