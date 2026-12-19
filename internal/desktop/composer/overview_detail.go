//go:build !mygo1

package composer

import (
	"cmp"
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Only identities and layout state survive a frame. The session owns
// thumbnail pixels and opens the original in its existing viewer on demand.
type overviewDetail struct {
	galleryWidth                  float32
	scroll, detailScroll          ui.ScrollState
	detailID, originID, restoreID string
	detailSource, focusBack       bool
}

func (o *Overview) previewable(a OverviewAsset) bool {
	if !a.Picture || a.ID == "" {
		return false
	}
	if a.Thumbnail != nil {
		return !a.Thumbnail.Missing && a.Thumbnail.Source != nil
	}
	return o.ResolveThumbnail != nil
}

func (s *OverviewState) openDetail(o *Overview, a OverviewAsset, source bool) {
	if !o.previewable(a) {
		if o.OpenAsset != nil {
			o.OpenAsset(a.ID)
		}
		return
	}
	s.detailID, s.originID, s.restoreID = a.ID, a.ID, ""
	s.detailSource, s.focusBack = source, true
	s.detailScroll = ui.ScrollState{}
}

func (s *OverviewState) restoreAsset(b ui.Element, id string) {
	if id != "" && s.restoreID == id {
		s.restoreID = ""
		b.Focus(ui.FocusOptions{PreventScroll: true})
	}
}

func (s *OverviewState) leaveDetail() {
	s.restoreID = s.originID
	s.detailID, s.originID = "", ""
}

func (s *OverviewState) showDetail(c *ui.Context, o *Overview) bool {
	if s.detailID == "" {
		return false
	}
	if s.foldCommand != nil {
		s.detailID, s.originID = "", ""
		return false
	}
	assets := o.Output
	if s.detailSource {
		assets = o.Sources
	}
	// Recompute the position by ID when the host adds or removes inventory.
	pictures := make([]int, 0, min(len(assets), 16))
	index := -1
	for i, a := range assets {
		if o.previewable(a) {
			if a.ID == s.detailID {
				index = len(pictures)
			}
			pictures = append(pictures, i)
		}
	}
	if index < 0 {
		s.detailID, s.originID = "", ""
		return false
	}
	s.hasGroups, s.anyOpen = true, true
	p := theme.Of(c)
	panel := ui.Scroll(c.Key("overview-detail")).TrackScroll(&s.detailScroll).Grow(1).Basis(0).FillWidth().MinHeight(0).
		Padding(21, OverviewInset).Scrollbars(false)
	selectImage := func(i int) {
		index = (i + len(pictures)) % len(pictures)
		s.detailID = assets[pictures[index]].ID
		s.detailScroll.Y = 0
	}
	switch {
	case panel.Shortcut(0, ui.KeyLeft):
		selectImage(index - 1)
	case panel.Shortcut(0, ui.KeyRight):
		selectImage(index + 1)
	case panel.Shortcut(0, ui.KeyEscape):
		s.leaveDetail()
		c.Invalidate()
	}
	current := assets[pictures[index]]
	panel.Children(func() {
		ui.Row(c.Key("head")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			label := i18n.T(c, "chat_assets_back")
			back := ui.ButtonBase(c.Key("return")).Label(label).OnClick(s.leaveDetail).Height(30).Gap(7).MinWidth(0).Shrink(1).
				Cursor(ui.CursorPointer).TextColor(p.MutedForeground)
			if s.focusBack {
				back.Focus(ui.FocusOptions{PreventScroll: true})
				s.focusBack = false
			}
			if back.Hovered() || back.FocusVisible() {
				back.TextColor(p.Foreground)
			}
			back.Children(func() {
				ui.Icon(c, icons.ChevronLeft).FontSize(14).Shrink(0)
				ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			})
			ui.Box(c).Grow(1)
			ui.Text(c, fmt.Sprintf("%d / %d", index+1, len(pictures))).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(p.SecondaryInk()).SingleLine().Shrink(0)
		})
		title := ui.Text(c.Key("name"), cmp.Or(current.Label, overviewFileName(current.Name))).FillWidth().MarginY(15).FontSize(16).SingleLine().Ellipsis("…").TextColor(p.Foreground)
		kit.Tooltip(c, title, current.Name)
		big := ui.ButtonBase(c.Key("preview")).FillWidth().AspectRatio(galleryAspect).Radius(10).Label(i18n.T(c, "chat_image_preview")).Disabled(o.OpenAsset == nil)
		if o.OpenAsset != nil {
			big.Cursor(ui.CursorPointer).OnClick(func() { o.OpenAsset(current.ID) })
		}
		overviewImage(c, o, current, big, ui.Contain)
		if len(pictures) < 2 {
			return
		}
		ui.Row(c.Key("nav")).FillWidth().Margin(15, 0, 24, 0).Gap(11).Center().Children(func() {
			kit.IconButton(c.Key("previous"), icons.ChevronLeft, i18n.T(c, "chat_image_previous"), 32, false).OnClick(func() { selectImage(index - 1) })
			kit.IconButton(c.Key("next"), icons.ChevronRight, i18n.T(c, "chat_image_next"), 32, false).OnClick(func() { selectImage(index + 1) })
		})
		grid := ui.Grid(c.Key("strip")).FillWidth().MinWidth(0)
		overviewGrid(c, grid, grid.LayoutBounds().W)
		grid.Children(func() {
			for i, pos := range pictures {
				a := assets[pos]
				b := ui.ButtonBase(c.Key(a.ID)).Label(a.Name).Selected(i == index).FillWidth().MinWidth(0).AspectRatio(galleryAspect).Radius(p.Radius).Cursor(ui.CursorPointer)
				b.OnClick(func() {
					selectImage(i)
					s.focusBack = true
				})
				b.Border(1, p.Border)
				if i == index || b.Hovered() || b.FocusVisible() {
					b.Border(1.5, p.Primary)
				}
				kit.Tooltip(c, b, a.Name)
				overviewThumbnail(c, o, a, b)
			}
		})
	})
	return true
}
