//go:build !mygo1

package composer

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *OverviewState) galleryActions(c *ui.Context) {
	p := theme.Of(c)
	for _, list := range []bool{false, true} {
		icon, key := icons.Grid, "directory_grid"
		if list {
			icon, key = icons.List, "directory_list"
		}
		selected := s.listView == list
		b := kit.IconButton(c.Key(key), icon, i18n.T(c, key), 32, false).Selected(selected)
		if selected {
			b.Background(p.Selected()).TextColor(p.Foreground)
		} else if !b.Hovered() {
			b.TextColor(p.MutedForeground)
		}
		b.OnClick(func() { s.listView = list })
	}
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
	grid := ui.Grid(c.Key("gallery")).FillWidth().MinWidth(0)
	limit := overviewRows
	if s.listView {
		grid.Columns(1).GapY(2)
	} else {
		// Returning from detail remounts the grid. Its first layout must
		// use the previous track count so a short grid cannot clamp scroll.
		if width := grid.LayoutBounds().W; width > 0 {
			s.galleryWidth = width
		}
		limit = overviewGrid(c, grid.PaddingTop(5), s.galleryWidth)
	}
	shown := count
	if !s.all["output"] {
		shown = min(count, limit)
	}
	grid.Children(func() {
		for _, a := range o.Output[:shown] {
			s.galleryAsset(c, o, a)
		}
	})
	return shown
}

func overviewGrid(c *ui.Context, grid ui.Element, width float32) int {
	columns := galleryColumns(width)
	grid.Columns(columns).GapX(galleryGap).GapY(11)
	// LayoutBounds is one frame behind. Finish a resize even if no
	// other control asks the window for another frame.
	window := c.Services()
	grid.Draw(func(_ *ui.Painter, bounds ui.Rect) {
		if bounds.W > 0 && galleryColumns(bounds.W) != columns {
			window.Invalidate()
		}
	})
	return columns
}

func (s *OverviewState) galleryAsset(c *ui.Context, o *Overview, a OverviewAsset) {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key("asset-" + a.ID)).Label(a.Name).FillWidth().MinWidth(0).Radius(p.Radius).Cursor(ui.CursorPointer)
	b.OnClick(func() { s.openDetail(o, a, false) })
	s.restoreAsset(b, a.ID)
	kit.Tooltip(c, b, a.Name)
	active := b.Hovered() || b.FocusVisible()
	if s.listView {
		b.AlignItems(ui.Center).Gap(12).Padding(6, 7)
		if active {
			b.Background(p.Hover)
		}
	} else {
		b.Column().Gap(7)
	}
	b.Children(func() {
		tile := ui.Box(c.Key("picture")).AspectRatio(galleryAspect).Shrink(0).Border(1, p.Border)
		if s.listView {
			tile.Width(55).Radius(5)
		} else {
			tile.FillWidth().Radius(p.Radius)
		}
		ink := p.MutedForeground
		if active {
			tile.BorderColor(p.Ring)
			ink = p.Foreground
		}
		overviewThumbnail(c, o, a, tile)
		label := a.Label
		if label == "" {
			label = overviewFileName(a.Name)
		}
		caption := ui.Text(c, label).FontSize(kit.RowFont).LineHeight(1.5).SingleLine().Ellipsis("…").MinWidth(0).TextColor(ink)
		if s.listView {
			caption.Grow(1).Shrink(1)
		} else {
			caption.FillWidth().TextAlign(ui.Center)
		}
	})
}

// overviewThumbnail shares the visible-only loader across the gallery, source
// stack and preview. The caller owns the tile's geometry and border.
func overviewThumbnail(c *ui.Context, o *Overview, a OverviewAsset, tile ui.Element) {
	overviewImage(c, o, a, tile, ui.Cover)
}

func overviewImage(c *ui.Context, o *Overview, a OverviewAsset, tile ui.Element, fit ui.Fit) {
	p := theme.Of(c)
	tile.Center().Clip().Background(p.Muted).Children(func() {
		if !tile.InView() {
			return
		}
		thumbnail := a.Thumbnail
		if thumbnail == nil && o.ResolveThumbnail != nil {
			thumbnail = o.ResolveThumbnail(a.ID)
		}
		if thumbnail != nil && thumbnail.Source != nil {
			ui.Image(c, thumbnail.Source).Fill().Fit(fit)
			return
		}
		icon := a.Icon
		if icon == nil {
			icon = icons.File
		}
		ui.Icon(c, icon).FontSize(kit.IconFont).TextColor(p.SecondaryInk())
	})
}
