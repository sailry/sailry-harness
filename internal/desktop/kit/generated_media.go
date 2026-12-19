//go:build !mygo1

package kit

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// GeneratedMediaRow lays out one ordered run of visual results in a turn.
// Keep the same parent path when more calls arrive: each child owns its
// asynchronous state. Scrolling starts only when the previews no longer fit.
func GeneratedMediaRow(c *ui.Context, kind string, count int, draw func(*ui.Context, int)) {
	if count <= 0 || draw == nil {
		return
	}
	minimum := float32(136)
	if kind == "video" {
		minimum = 176
	}
	if count == 1 {
		minimum = 0
	}
	const gap = 10
	row := ui.ScrollHorizontal(c.Key("media-row")).FillWidth().MinWidth(0).Shrink(0).AlignItems(ui.Start).Scrollbars(false)
	// A horizontal scroller measures children with unbounded width; divide
	// the viewport, not the content's intrinsic width, into equal slots.
	viewport := row.LayoutBounds().W
	if viewport <= 0 {
		viewport = 720
		c.Invalidate()
	}
	cols := float32(min(count, 4))
	width := max(minimum, (viewport-gap*(cols-1))/cols)
	row.Gap(gap).Children(func() {
		for i := range count {
			cell := c.Key(strconv.Itoa(i))
			slot := ui.Column(cell).Width(width).Shrink(0).AlignItems(ui.Start)
			slot.Children(func() { draw(cell, i) })
		}
	})
}

// GeneratedMediaStage defines the shared frame for every lifecycle state.
// The caller owns the preview data, playback and localized status text.
func GeneratedMediaStage(c *ui.Context, width, height float32) ui.Element {
	return ui.Box(c.Key("media-stage")).WidthPercent(100).MaxWidth(width).AspectRatio(width / height).Radius(GeneratedMediaRadius).Clip().Center()
}

const GeneratedMediaRadius = 16

// GeneratedMediaCover shares the image loading and reveal treatment with video.
func GeneratedMediaCover(c *ui.Context, stage ui.Element, loading bool) {
	mediaCover(c, stage, GeneratedMediaRadius, loading, stage.InView())
}

// GeneratedMediaPlaceholder deliberately has no action. A failed generation
// is not necessarily replayable and must not look like a clickable preview.
func GeneratedMediaPlaceholder(c *ui.Context, stage ui.Element, icon *ui.SVG, label string) {
	pal := theme.Of(c)
	// A terminal status keeps the texture still and its explanation readable.
	paintMosaic(c, stage, GeneratedMediaRadius, time.Time{}, 0)
	stage.Role(ui.RoleImage).Label(label).Children(func() {
		ui.Column(c).MaxWidthPercent(100).Padding(8, 12).Radius(pal.RadiusLg).Background(pal.Surface.Alpha(.9)).Gap(8).Center().Children(func() {
			if icon != nil {
				ui.Icon(c, icon).FontSize(24).TextColor(pal.MutedForeground)
			}
			ui.Text(c, label).FontSize(RowFont).TextColor(pal.MutedForeground).SingleLine().Ellipsis("…")
		})
	})
}
