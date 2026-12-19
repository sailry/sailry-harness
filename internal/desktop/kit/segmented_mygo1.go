//go:build mygo1

// Adapted from Lobe MyGo's action.Segmented; see segmented.go for the MIT license.

package kit

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func segmentWidth(c *ui.Context, label string, icon bool, size Size) float32 {
	_, px, font := segmentMetrics(size)
	w := c.ShapeText(label, style.FontSize(font), 0).Width + 2*px
	if icon {
		w += font + 6
	}
	return float32(math.Ceil(float64(w)))
}

type segmentedMatch struct{ group uint64 }

var segmentPress = ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: EaseOut}, Pose: true}

// Segmented binds the choice to selected. The native group owns the keyboard,
// checked state and OnChange; only the moving indicator switches branches.
func Segmented(c *ui.Context, key any, selected *ui.Signal[int], options []string, o SegmentedProps) ui.Element {
	py, px, font := segmentMetrics(o.Size)
	parts := ui.SegmentedBase(selected)
	const inset = 3
	track := parts.Group.Key(key).Disabled(o.Disabled).Style(
		style.Padding(inset), style.Gap(4), style.When(o.Block, style.AlignSelf(style.Stretch)),
		style.Disabled(style.Opacity(0.5)), style.Dynamic(func() style.Attr {
			p := theme.Of(c)
			return style.Of(style.Radius(p.Radius), style.Background(p.Muted))
		}))
	slide := &ui.Transition{Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: EaseOut}, Match: segmentedMatch{track.ID()}}
	inner := func() float32 { return max(theme.Of(c).Radius-inset, 2) }
	return track.Children(func() {
		for i, option := range options {
			hasIcon := i < len(o.Icons) && o.Icons[i] != nil
			seg := parts.Segment().Label(option).Style(
				style.Padding(py, px), style.Radius(inner), style.FontSize(font), style.Cursor(style.CursorPointer),
				style.Align(style.Center), style.Justify(style.Center), style.Gap(6),
				style.Pressed(style.Scale(0.98)), ui.Animate(&segmentPress),
				style.Dynamic(func() style.Attr {
					p := theme.Of(c)
					return style.Of(style.TextColor(p.MutedForeground), style.Hover(style.TextColor(p.Foreground)),
						style.Checked(style.TextColor(p.Background)))
				}))
			if o.Block {
				seg.Style(style.Grow(1), style.Basis(0))
				if o.Natural {
					seg.Style(style.MinWidth(func() float32 { return segmentWidth(c, option, hasIcon, o.Size) }))
				}
			}
			seg.Children(func() {
				ui.Show(func() bool { return selected.Get() == i }, func() {
					ui.Box().IgnoreInput(true).Style(style.Position(style.Absolute), style.Insets(0), style.ZIndex(-1),
						style.Radius(inner), style.Background(func() style.Color { return theme.Of(c).Foreground }), ui.Animate(slide))
				})
				if hasIcon {
					ui.Icon(o.Icons[i]).Style(style.FontSize(font), style.Shrink(0))
				}
				ui.Text(option).Style(style.SingleLine(true))
			})
		}
	})
}
