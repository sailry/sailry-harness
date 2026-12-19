//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Session is what a session's hover card shows. Branch and Path are ""
// where the card does not show them.
type Session struct {
	Title, Project, Branch, Path string
}

// SessionCard places the activity strip's preview or the detailed sidebar
// preview next to anchor. MyGo owns the delay, attachment and flipped origin.
func SessionCard(c *ui.Context, anchor ui.Element, session Session, detailed bool, side Placement, place func(card ui.Element)) {
	window := c.Size()
	// The activity strip aligns the card's trailing edge; sidebar cards
	// center on the row. Attachment belongs to the anchor in MyGo 1.
	placement := ui.Placement{Side: side.side(), Align: s.End, Offset: 12}
	if detailed {
		placement.Align, placement.Offset = s.Center, 8
	}
	anchor.TooltipPlacement(placement)
	ui.TooltipBase(anchor, session.Title, func(card ui.Element) {
		if TipsHidden(c) {
			card.Hidden(true)
			return
		}
		Anchored(card, anchor, CardLayer)
		if place != nil {
			place(card)
		}
		width := float32(280)
		if detailed {
			width = 320
		}
		muted := s.TextColor(func() s.Color { return theme.Of(c).MutedForeground })
		Floating(c, card).Style(TipMotion(side), s.Width(func() float32 {
			return min(width, window.Get().Width-48) + 2*12
		}), s.Padding(12), s.Gap(8))
		card.Children(func() {
			if !detailed {
				ui.Text(session.Title).Style(s.FontSize(RowFont), s.LineHeight(20.0/14), s.MaxLines(2))
				ui.Text(session.Project).Style(s.FontSize(CaptionFont), s.SingleLine(true), muted)
				return
			}
			ui.Text(session.Title).Style(s.FontSize(RowFont), s.MaxLines(3))
			if session.Project == "" && session.Branch == "" && session.Path == "" {
				return
			}
			ui.Column().Style(s.Gap(4), muted).Children(func() {
				line := func(icon *ui.SVG, text string, mono bool) {
					if text == "" {
						return
					}
					row := ui.Row().Style(s.Gap(6), s.MinWidth(0))
					if mono {
						row.Style(s.Align(s.Center))
					}
					row.Children(func() {
						ui.Icon(icon).Style(s.FontSize(14), s.Shrink(0))
						label := ui.Text(text).Style(s.FontSize(RowFont), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						if mono {
							label.Style(s.Font("monospace"))
						} else {
							label.Style(s.SingleLine(true))
						}
					})
				}
				line(icons.Folder, session.Project, false)
				line(icons.GitBranch, session.Branch, false)
				line(icons.FolderOpen, session.Path, true)
			})
		})
	})
}
