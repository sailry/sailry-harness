package composer

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *OverviewState) galleryActions(c *ui.Context) {
	view := s.galleryList()
	for _, list := range []bool{false, true} {
		icon, key := icons.Grid, "directory_grid"
		if list {
			icon, key = icons.List, "directory_list"
		}
		b := kit.IconButton(c, icon, i18n.T(c, key), 32, false).Checked(func() bool { return view.Get() == list })
		b.Style(style.Dynamic(func() style.Attr {
			p := theme.Of(c)
			return style.Of(style.TextColor(p.MutedForeground), style.Hover(style.TextColor(p.Foreground)),
				style.Checked(style.Background(p.Foreground), style.TextColor(p.Background)))
		}))
		b.OnClick(func() { view.Set(list) })
	}
}

func (s *OverviewState) galleryList() *ui.Signal[bool] {
	if s.listView == nil {
		s.listView = ui.NewSignal(false)
	}
	return s.listView
}

const (
	galleryGap      = 9
	galleryMinWidth = 100
	galleryAspect   = 100.0 / 65
)

// Size the tracks from the pane so a partial row keeps the same tile widths.
func galleryColumns(width float32) int {
	if width <= 0 {
		return 3
	}
	// A 360-DIP pane may also reserve a one-DIP border on either side.
	const threeColumns = 3*galleryMinWidth + 2*galleryGap
	if width >= threeColumns-2 && width < threeColumns {
		return 3
	}
	return max(1, int((width+galleryGap)/(galleryMinWidth+galleryGap)))
}

func (s *OverviewState) gallery(c *ui.Context, o *Overview, count int) int {
	grid := ui.Box().Key("gallery").Style(style.Width(style.Fill), style.MinWidth(0))
	limit := overviewRows
	list := s.galleryList().Get()
	if list {
		grid.Style(style.Columns(style.Repeat(1, style.Fr(1))), style.GapY(2))
	} else {
		// Returning from detail remounts the grid. Its first layout must
		// use the previous track count so a short grid cannot clamp scroll.
		size := grid.Size()
		ui.Watch(func() float32 { return size.Get().Width }, func(width, _ float32) {
			if width <= 0 {
				return
			}
			prev := galleryColumns(s.galleryWidth)
			s.galleryWidth = width
			if galleryColumns(width) != prev {
				s.galleryRevision().Notify()
			}
		})
		limit = overviewGrid(c, grid.Style(style.PaddingTop(5)), s.galleryWidth)
	}
	shown := count
	if !s.all["output"] {
		shown = min(count, limit)
	}
	grid.Children(func() {
		output := overviewList(s, func() []OverviewAsset {
			s.galleryRevision().Get()
			if s.all["output"] {
				return o.Output
			}
			if list {
				return o.Output[:min(len(o.Output), overviewRows)]
			}
			return o.Output[:min(len(o.Output), galleryColumns(s.galleryWidth))]
		})
		ui.For(output, func(a OverviewAsset) string { return a.ID }, func(a OverviewAsset) {
			ui.Dynamic(func() { s.galleryAsset(c, o, a, list) })
		})
	})
	return shown
}

func overviewGrid(c *ui.Context, grid ui.Element, width float32) int {
	size := grid.Size()
	grid.Style(style.Columns(func() style.TrackList {
		w := size.Get().Width
		if w <= 0 {
			w = width
		}
		return style.Repeat(galleryColumns(w), style.Fr(1))
	}), style.GapX(galleryGap), style.GapY(11))
	return galleryColumns(width)
}

func (s *OverviewState) galleryAsset(c *ui.Context, o *Overview, a OverviewAsset, list bool) {
	p := theme.Of(c)
	b := ui.ButtonBase().Key("asset-"+a.ID).Label(a.Name).Style(style.Width(style.Fill), style.MinWidth(0), style.Radius(p.Radius), style.Cursor(style.CursorPointer))
	b.OnClick(func() { s.openDetail(o, a, false) })
	s.restoreAsset(b, a.ID)
	kit.Tooltip(c, b, a.Name)
	hover, focus := ui.NewSignal(false), ui.NewSignal(false)
	b.OnHover(hover.Set).OnFocus(func(on bool) { focus.Set(on && b.FocusVisible()) })
	active := func() bool { return hover.Get() || focus.Get() }
	if list {
		b.Style(style.Align(style.Center), style.Gap(12), style.Padding(6, 7))
		b.Style(style.When(active, style.Background(p.Hover)))
	} else {
		b.Style(style.Direction(style.Vertical), style.Gap(7))
	}
	b.Children(func() {
		tile := ui.Box().Key("picture").Style(style.AspectRatio(galleryAspect), style.Shrink(0), style.BorderWidth(1), style.BorderColor(p.Border))
		if list {
			tile.Style(style.Width(55), style.Radius(5))
		} else {
			tile.Style(style.Width(style.Fill), style.Radius(p.Radius))
		}
		tile.Style(style.When(active, style.BorderColor(p.Ring)))
		s.overviewThumbnail(c, o, a, tile)
		label := a.Label
		if label == "" {
			label = overviewFileName(a.Name)
		}
		caption := ui.Text(label).Style(style.FontSize(kit.RowFont), style.LineHeight(1.5), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.TextColor(p.MutedForeground), style.When(active, style.TextColor(p.Foreground)))
		if list {
			caption.Style(style.Grow(1), style.Shrink(1))
		} else {
			caption.Style(style.Width(style.Fill), style.TextAlign(style.Center))
		}
	})
}

// overviewThumbnail shares the visible-only loader across the gallery, source
// stack and preview. The caller owns the tile's geometry and border.
func (s *OverviewState) overviewThumbnail(c *ui.Context, o *Overview, a OverviewAsset, tile ui.Element) {
	s.overviewImage(theme.Of(c), o, a, tile, ui.Cover)
}

func (s *OverviewState) overviewImage(p *theme.Palette, o *Overview, a OverviewAsset, tile ui.Element, fit ui.Fit) {
	tile.Style(style.Align(style.Center), style.Justify(style.Center), style.Overflow(style.Clip), style.Background(p.Muted)).Children(func() {
		visible := tile.InView(ui.InViewOptions{})
		ui.Show(visible.Get, func() {
			// The row can outlive the host's thumbnail capability. Start or
			// release a visible reader only when that capability changes.
			available := overviewValue(s, func() bool { return o.ResolveThumbnail != nil })
			ui.DynamicOn(func() ui.ImageSource {
				thumbnail := a.Thumbnail
				if thumbnail == nil && available() && o.ResolveThumbnail != nil {
					thumbnail = o.ResolveThumbnail(a.ID, fit == ui.Contain)
				}
				if thumbnail != nil {
					return thumbnail.Source
				}
				return nil
			}, func(source ui.ImageSource) {
				if source != nil {
					ui.Image(func() ui.ImageSource { return source }).Fit(fit).Style(style.Size(style.Fill))
					return
				}
				icon := a.Icon
				if icon == nil {
					icon = icons.File
				}
				ui.Icon(icon).Style(style.FontSize(kit.IconFont), style.TextColor(p.SecondaryInk()))
			})
		})
	})
}
