//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// GeneratedMediaRow lays out one ordered run of visual results in a turn.
// Sizing follows the viewport without remounting the asynchronous previews.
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
	row := ui.Row().Key("media-row").Style(s.Overflow(s.ScrollX), s.Width(s.Fill), s.MinWidth(0), s.Shrink(0), s.Align(s.Start), s.Gap(gap)).Scrollbars(false)
	// A horizontal scroller measures children with unbounded width; divide
	// the viewport, not the content's intrinsic width, into equal slots.
	size := row.Size()
	cols := float32(min(count, 4))
	width := func() float32 {
		viewport := size.Get().Width
		if viewport <= 0 {
			viewport = 720
		}
		return max(minimum, (viewport-gap*(cols-1))/cols)
	}
	row.Children(func() {
		for i := range count {
			ui.Column().Key(i).Style(s.Width(width), s.Shrink(0), s.Align(s.Start)).Children(func() { draw(c, i) })
		}
	})
}

// GeneratedMediaStage defines the shared frame for every lifecycle state.
// The caller owns the preview data, playback and localized status text.
func GeneratedMediaStage(c *ui.Context, width, height float32) ui.Element {
	return ui.Box().Key("media-stage").Style(s.Width(s.Fill), s.MaxWidth(width), s.AspectRatio(width/height), s.Radius(GeneratedMediaRadius), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center))
}

const GeneratedMediaRadius = 16

// GeneratedMediaCover follows loading on a retained stage so the same
// painter can reveal the first video frame without restarting playback.
func GeneratedMediaCover(c *ui.Context, stage ui.Element, loading func() bool) {
	mediaCover(c, stage, GeneratedMediaRadius, loading, stage.InView(ui.InViewOptions{}).Get)
}

// GeneratedMediaPlaceholder deliberately has no action. A failed generation
// is not necessarily replayable and must not look like a clickable preview.
func GeneratedMediaPlaceholder(c *ui.Context, stage ui.Element, icon *ui.SVG, label string) {
	// A terminal status keeps the texture still and its explanation readable.
	paintMosaic(c, stage, GeneratedMediaRadius, nil)
	stage.Role(ui.RoleImage).Label(label).Children(func() {
		ui.Column().Style(s.MaxWidth(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
			pal := theme.Of(c)
			return s.Of(s.Radius(pal.RadiusLg), s.Background(pal.Surface.Alpha(.9)), s.TextColor(pal.MutedForeground))
		})).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.FontSize(24))
			}
			ui.Text(label).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"))
		})
	})
}
