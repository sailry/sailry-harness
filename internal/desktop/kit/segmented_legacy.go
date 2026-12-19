//go:build !mygo1

package kit

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// segmentWidth is a segment's width with its label whole.
func segmentWidth(c *ui.Context, label string, icon bool, size Size) float32 {
	_, px, font := segmentMetrics(size)
	w, _ := c.MeasureText(0, ui.Span{Text: label, Size: font, Weight: 500})
	w += 2 * px
	if icon {
		w += font + 6
	}
	return float32(math.Ceil(float64(w)))
}

type segmentedMatch struct{ selected *int }

var segmentPress = ui.Animation{Duration: 120 * time.Millisecond, Ease: EaseOut}

// Segmented is a choice among a few labels on MyGo's SegmentedBase, which
// keeps the tab semantics and the keyboard: a track on the muted surface
// with the chosen segment's indicator sliding to it, inverted (the
// foreground behind the background's color), the others' labels muted
// until hovered, a press scaling a segment down. Its Changed reports a
// new choice; Label names it.
func Segmented(c *ui.Context, key any, selected *int, options []string, o SegmentedProps) ui.Element {
	p := theme.Of(c)
	py, px, font := segmentMetrics(o.Size)
	parts := ui.SegmentedBase(c.Key(key), selected, len(options))
	// The track is a control, so it takes the buttons' radius beside it; a
	// segment's corners stay concentric with the track's inside its inset.
	const inset = 3
	inner := max(p.Radius-inset, 2)
	track := parts.Track.Padding(inset).Gap(4).Radius(p.Radius).Background(p.Muted)
	if o.Block {
		track.AlignSelf(ui.Stretch)
	}
	if o.Disabled {
		track.Disabled(true).Opacity(0.5)
	}
	slide := ui.ElementTransition{Duration: 240 * time.Millisecond, Ease: EaseOut, Match: segmentedMatch{selected}}
	track.Children(func() {
		for i, option := range options {
			seg := parts.Segment(i).PaddingY(py).PaddingX(px).Radius(inner).FontSize(font).
				Cursor(ui.CursorPointer).Center().Gap(6)
			if o.Block {
				seg.Grow(1).Basis(0)
				if o.Natural {
					seg.MinWidth(segmentWidth(c, option, i < len(o.Icons) && o.Icons[i] != nil, o.Size))
				}
			}
			text := p.MutedForeground
			switch {
			case i == *selected:
				text = p.Background
			case seg.Hovered():
				text = p.Foreground
			}
			pose := ui.Pose{}
			if seg.Pressed() {
				pose.Scale = 0.98
			}
			seg.TextColor(text).AnimatePose(pose, segmentPress)
			seg.Children(func() {
				if i == *selected {
					ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
						Radius(inner).Background(p.Foreground).ZIndex(-1).IgnoreInput(true).Transition(slide)
				}
				if i < len(o.Icons) && o.Icons[i] != nil {
					ui.Icon(c, o.Icons[i]).FontSize(font).Shrink(0)
				}
				ui.Text(c, option).SingleLine()
			})
		}
	})
	return track
}
