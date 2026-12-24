package composer

import (
	"cmp"
	"fmt"
	"slices"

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
	galleryWidth                        float32
	scroll, detailScroll, historyScroll *ui.ScrollState
	detailID, originID, restoreID       string
	detailSource, focusBack             bool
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

type overviewSelection struct {
	scroll   *ui.ScrollState
	pictures []OverviewAsset
	index    int
	canOpen  bool
}

// Recompute the position by ID when the host adds or removes inventory.
func (s *OverviewState) detailSelection(o *Overview) *ui.Memo[overviewSelection] {
	var pictures []OverviewAsset
	return ui.NewMemoFunc(func() overviewSelection {
		s.observeOverview()
		if s.detailID == "" || s.foldCommand != nil || o.CustomBody != nil {
			pictures = nil
			return overviewSelection{}
		}
		assets := o.Output
		if s.detailSource {
			assets = o.Sources
		} else if s.historyScroll == nil {
			assets = assets[:min(len(assets), recentOutputs)]
		}
		// Status and progress updates republish the mutable overview. Keep
		// the last filtered snapshot immutable and copy only on a change.
		index, n := -1, 0
		var changed []OverviewAsset
		for _, a := range assets {
			if !o.previewable(a) {
				continue
			}
			if a.ID == s.detailID {
				index = n
			}
			if changed == nil && (n >= len(pictures) || pictures[n] != a) {
				changed = make([]OverviewAsset, n, len(assets))
				copy(changed, pictures)
			}
			if changed != nil {
				changed = append(changed, a)
			}
			n++
		}
		if index < 0 {
			pictures = nil
			return overviewSelection{}
		}
		if changed != nil {
			pictures = changed
		} else if n < len(pictures) {
			pictures = slices.Clone(pictures[:n])
		}
		return overviewSelection{s.detailScroll, pictures, index, o.OpenAsset != nil}
	}, func(a, b overviewSelection) bool {
		return a.scroll == b.scroll && a.index == b.index && a.canOpen == b.canOpen && slices.Equal(a.pictures, b.pictures)
	})
}

func (s *OverviewState) showDetail(c *ui.Context, o *Overview, detail *ui.Memo[overviewSelection], scroll *ui.ScrollState) {
	s.hasGroups, s.anyOpen = true, true
	p := theme.Of(c)
	panel := ui.ScrollView().Key("overview-detail").TrackScroll(scroll).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.MinHeight(0), style.Padding(21, OverviewInset)).Scrollbars(false)
	var back ui.Element
	selectImage := func(id string) {
		s.detailID = id
		scroll.ScrollTo(0, 0)
		back.Focus(ui.FocusOptions{PreventScroll: true})
		s.Publish()
	}
	move := func(delta int) {
		d := detail.Peek()
		if n := len(d.pictures); n > 0 {
			selectImage(d.pictures[(d.index+delta+n)%n].ID)
		}
	}
	panel.OnShortcut(0, ui.KeyLeft, func() { move(-1) }).
		OnShortcut(0, ui.KeyRight, func() { move(1) }).
		OnShortcut(0, ui.KeyEscape, s.leaveDetail)
	current := ui.NewMemo(func() OverviewAsset {
		d := detail.Get()
		if len(d.pictures) == 0 {
			return OverviewAsset{}
		}
		return d.pictures[d.index]
	})
	panel.Children(func() {
		ui.Row().Key("head").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			label := i18n.T(c, "chat_assets_back")
			if s.historyScroll != nil {
				label = i18n.T(c, "composer_back")
			}
			back = s.backButton(c, label, s.leaveDetail)
			ui.Box().Style(style.Grow(1))
			ui.Text(func() string {
				d := detail.Get()
				return fmt.Sprintf("%d / %d", d.index+1, len(d.pictures))
			}).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.TextColor(p.SecondaryInk()), style.SingleLine(true), style.Shrink(0))
		})
		canOpen := ui.NewMemo(func() bool { return detail.Get().canOpen })
		ui.Dynamic(func() {
			a := current.Get()
			title := ui.Text(cmp.Or(a.Label, overviewFileName(a.Name))).Style(style.Width(style.Fill), style.MarginY(15), style.FontSize(16), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.Foreground))
			kit.Tooltip(c, title, a.Name)
			big := ui.ButtonBase().Key("preview").Style(style.Width(style.Fill), style.AspectRatio(galleryAspect), style.Radius(10)).Label(i18n.T(c, "chat_image_preview")).Disabled(!canOpen.Get())
			if canOpen.Get() {
				big.Style(style.Cursor(style.CursorPointer)).OnClick(func() {
					if o.OpenAsset != nil {
						o.OpenAsset(a.ID)
					}
				})
			}
			s.overviewImage(p, o, a, big, ui.Contain)
		})
		multiple := ui.NewMemo(func() bool { return len(detail.Get().pictures) > 1 })
		ui.Dynamic(func() {
			if !multiple.Get() {
				return
			}
			ui.Row().Key("nav").Style(style.Width(style.Fill), style.Margin(15, 0, 24, 0), style.Gap(11), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				kit.IconButton(c, icons.ChevronLeft, i18n.T(c, "chat_image_previous"), 32, false).OnClick(func() { move(-1) })
				kit.IconButton(c, icons.ChevronRight, i18n.T(c, "chat_image_next"), 32, false).OnClick(func() { move(1) })
			})
			grid := ui.Column().Key("strip").Style(style.Width(style.Fill), style.MinWidth(0))
			grid.Children(func() {
				pictures := ui.NewMemoFunc(func() []OverviewAsset { return detail.Get().pictures }, slices.Equal[[]OverviewAsset])
				s.galleryRows(grid, pictures.Get, false, false, func(a OverviewAsset) {
					selected := func() bool { return current.Get().ID == a.ID }
					b := ui.ButtonBase().Key(a.ID).Label(a.Name).Selected(selected).Style(style.Width(style.Fill), style.MinWidth(0), style.AspectRatio(galleryAspect), style.Radius(p.Radius), style.Cursor(style.CursorPointer))
					b.OnClick(func() { selectImage(a.ID) })
					b.Style(style.BorderWidth(1), style.BorderColor(p.Border))
					highlight := style.Of(style.BorderWidth(1.5), style.BorderColor(p.Primary))
					b.Style(style.Hover(highlight), style.FocusVisible(highlight), style.When(selected, highlight))
					kit.Tooltip(c, b, a.Name)
					s.overviewImage(p, o, a, b, ui.Cover)
				})
			})
		})
		if s.historyScroll != nil || s.detailSource {
			s.historyEdge(c, o, func() int { return len(detail.Get().pictures) })
			s.galleryRetry(c, o)
		}
	})
}

func (s *OverviewState) backButton(c *ui.Context, label string, click func()) ui.Element {
	p := theme.Of(c)
	back := ui.ButtonBase().Key("return").Label(label).OnClick(click).Style(style.Height(30), style.Gap(7), style.MinWidth(0), style.Shrink(1), style.Cursor(style.CursorPointer), style.TextColor(p.MutedForeground))
	if s.focusBack {
		back.AutoFocus(ui.FocusOptions{PreventScroll: true})
		s.focusBack = false
	}
	back.Style(style.Hover(style.TextColor(p.Foreground)), style.FocusVisible(style.TextColor(p.Foreground)))
	back.Children(func() {
		ui.Icon(icons.ChevronLeft).Style(style.FontSize(14), style.Shrink(0))
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
	})
	return back
}

func (s *OverviewState) galleryRetry(c *ui.Context, o *Overview) {
	ui.Show(overviewValue(s, func() bool { return o.Failed }), func() {
		kit.Secondary(c, i18n.T(c, "chat_retry")).OnClick(func() {
			if o.Load != nil {
				o.Load(s.more)
			}
		})
	})
}
