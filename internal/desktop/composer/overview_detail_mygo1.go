//go:build mygo1

package composer

import (
	"cmp"
	"fmt"

	"github.com/egoist/mygo/style"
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
	scroll, detailScroll          *ui.ScrollState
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
	s.detailScroll = ui.NewScrollState()
	s.Refresh()
}

func (s *OverviewState) restoreAsset(b ui.Element, id string) {
	if id != "" && s.restoreID == id {
		s.restoreID = ""
		b.AutoFocus(ui.FocusOptions{PreventScroll: true})
	}
}

func (s *OverviewState) leaveDetail() {
	s.restoreID = s.originID
	s.detailID, s.originID = "", ""
	s.Refresh()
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
	panel := ui.ScrollView().Key("overview-detail").TrackScroll(s.detailScroll).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.MinHeight(0), style.Padding(21, OverviewInset)).Scrollbars(false)
	selectImage := func(i int) {
		index = (i + len(pictures)) % len(pictures)
		s.detailID = assets[pictures[index]].ID
		s.detailScroll.ScrollTo(0, 0)
		s.focusBack = true
		s.Refresh()
	}
	panel.OnShortcut(0, ui.KeyLeft, func() { selectImage(index - 1) }).
		OnShortcut(0, ui.KeyRight, func() { selectImage(index + 1) }).
		OnShortcut(0, ui.KeyEscape, s.leaveDetail)
	current := assets[pictures[index]]
	panel.Children(func() {
		ui.Row().Key("head").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			label := i18n.T(c, "chat_assets_back")
			back := ui.ButtonBase().Key("return").Label(label).OnClick(s.leaveDetail).Style(style.Height(30), style.Gap(7), style.MinWidth(0), style.Shrink(1), style.Cursor(style.CursorPointer), style.TextColor(p.MutedForeground))
			if s.focusBack {
				back.AutoFocus(ui.FocusOptions{PreventScroll: true})
				s.focusBack = false
			}
			back.Style(style.Hover(style.TextColor(p.Foreground)), style.FocusVisible(style.TextColor(p.Foreground)))
			back.Children(func() {
				ui.Icon(icons.ChevronLeft).Style(style.FontSize(14), style.Shrink(0))
				ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			})
			ui.Box().Style(style.Grow(1))
			ui.Text(fmt.Sprintf("%d / %d", index+1, len(pictures))).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.TextColor(p.SecondaryInk()), style.SingleLine(true), style.Shrink(0))
		})
		title := ui.Text(cmp.Or(current.Label, overviewFileName(current.Name))).Style(style.Width(style.Fill), style.MarginY(15), style.FontSize(16), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.Foreground))
		kit.Tooltip(c, title, current.Name)
		big := ui.ButtonBase().Key("preview").Style(style.Width(style.Fill), style.AspectRatio(galleryAspect), style.Radius(10)).Label(i18n.T(c, "chat_image_preview")).Disabled(o.OpenAsset == nil)
		if o.OpenAsset != nil {
			big.Style(style.Cursor(style.CursorPointer)).OnClick(func() { o.OpenAsset(current.ID) })
		}
		overviewImage(c, o, current, big, ui.Contain)
		if len(pictures) < 2 {
			return
		}
		ui.Row().Key("nav").Style(style.Width(style.Fill), style.Margin(15, 0, 24, 0), style.Gap(11), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			kit.IconButton(c, icons.ChevronLeft, i18n.T(c, "chat_image_previous"), 32, false).OnClick(func() { selectImage(index - 1) })
			kit.IconButton(c, icons.ChevronRight, i18n.T(c, "chat_image_next"), 32, false).OnClick(func() { selectImage(index + 1) })
		})
		grid := ui.Box().Key("strip").Style(style.Width(style.Fill), style.MinWidth(0))
		overviewGrid(c, grid, grid.LayoutBounds().W)
		grid.Children(func() {
			for i, pos := range pictures {
				a := assets[pos]
				b := ui.ButtonBase().Key(a.ID).Label(a.Name).Selected(i == index).Style(style.Width(style.Fill), style.MinWidth(0), style.AspectRatio(galleryAspect), style.Radius(p.Radius), style.Cursor(style.CursorPointer))
				b.OnClick(func() {
					selectImage(i)
					s.focusBack = true
				})
				b.Style(style.BorderWidth(1), style.BorderColor(p.Border))
				highlight := style.Of(style.BorderWidth(1.5), style.BorderColor(p.Primary))
				b.Style(style.Hover(highlight), style.FocusVisible(highlight))
				if i == index {
					b.Style(style.BorderWidth(1.5), style.BorderColor(p.Primary))
				}
				kit.Tooltip(c, b, a.Name)
				overviewThumbnail(c, o, a, b)
			}
		})
	})
	return true
}
