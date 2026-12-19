//go:build mygo1

package kit

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// TimelineItem is one chronological entry rendered by Timeline.
type TimelineItem struct {
	Key   any
	Title string
	Time  string
	Note  string
	Icon  *ui.SVG
	Tone  s.Color // zero falls back to MutedForeground
	Node  func()  // optional custom node rendered inside the 22 DIP rail slot
}

// Timeline renders a chronological list with a 1 DIP rail, an aligned title
// and timestamp, and optional selectable notes.
func Timeline(c *ui.Context, key any, label string, items []TimelineItem) ui.Element {
	const nodeSize = 22
	border := s.BorderColor(func() s.Color { return theme.Of(c).Border })
	return ui.Column().Key(key).Role(ui.RoleList).Label(label).Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		for i, it := range items {
			last := i == len(items)-1
			bottomPad := float32(14)
			if last {
				bottomPad = 0
			}
			rowKey := it.Key
			if rowKey == nil {
				rowKey = i
			}
			tone := func() s.Color {
				if it.Tone != (s.Color{}) {
					return it.Tone
				}
				return theme.Of(c).MutedForeground
			}
			ui.Row().Key(rowKey).Role(ui.RoleListItem).Style(s.Width(s.Fill), s.Shrink(0), s.Gap(12), s.Align(s.Stretch)).Children(func() {
				ui.Column().Key("rail").Style(s.Width(nodeSize), s.Shrink(0), s.Align(s.Center)).Children(func() {
					node := ui.Box().Key("node").Style(s.Size(nodeSize), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center))
					switch {
					case it.Node != nil:
						node.Children(it.Node)
					case it.Icon != nil:
						node.Style(s.Radius(nodeSize/2), s.Background(func() s.Color { return theme.Of(c).Secondary }), s.BorderWidth(1), border).Children(func() {
							ui.Icon(it.Icon).Style(s.FontSize(12), s.TextColor(tone))
						})
					default:
						node.Children(func() { ui.Box().Key("dot").Style(s.Size(8), s.Radius(4), s.Background(tone)) })
					}
					if !last {
						ui.Box().Key("line").Style(s.Width(1), s.Grow(1), s.MarginY(4), s.Background(func() s.Color { return theme.Of(c).Border }))
					}
				})
				ui.Column().Key("content").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(6), s.PaddingBottom(bottomPad)).Children(func() {
					ui.Row().Key("head").Style(s.Width(s.Fill), s.MinHeight(nodeSize), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(it.Title).Key("title").Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).Foreground }),
							s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						if it.Time != "" {
							ui.Text(it.Time).Key("time").Style(s.FontSize(CaptionFont), s.FontFeatures("tnum"),
								s.TextColor(func() s.Color { return theme.Of(c).Description() }), s.SingleLine(true), s.Shrink(0))
						}
					})
					if note := strings.TrimSpace(it.Note); note != "" {
						ui.Column().Key("note").Style(s.Width(s.Fill), s.Padding(8, 12), s.BorderWidth(1), border, s.Dynamic(func() s.Attr {
							p := theme.Of(c)
							return s.Of(s.Radius(p.Radius), s.Background(p.Foreground.Alpha(0.03)))
						})).Children(func() {
							ui.Text(note).Key("text").Style(s.Width(s.Fill), s.FontSize(RowFont), s.LineHeight(1.55),
								s.TextColor(func() s.Color { return theme.Of(c).MutedForeground })).Selectable()
						})
					}
				})
			})
		}
	})
}
