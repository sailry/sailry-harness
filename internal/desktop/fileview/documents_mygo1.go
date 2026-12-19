//go:build mygo1

package fileview

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// DrawPanel uses the complete panel viewport for rasterized PDF pages.
// Extracted office text retains its document margins for readability.
func (d Document) DrawPanel(c *ui.Context, key string) {
	d.draw(c, key, len(d.pages) > 0)
}

func (d Document) Draw(c *ui.Context, key string) { d.draw(c, key, false) }

func (d Document) draw(c *ui.Context, key string, fit bool) {
	ui.ScrollView().Key(key).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		body := ui.Column().Style(s.Width(s.Fill), s.Gap(16))
		if !fit {
			body.Style(s.Padding(16, 20))
		}
		body.Children(func() {
			for index, page := range d.pages {
				width, height := page.Size()
				img := kit.Image(c, page, kit.ImageProps{Fill: true, Contain: true, Variant: kit.ImageBorderless}).Key(index).
					Role(ui.RoleImage).Label(func() string { return i18n.T(c, "artifact_preview_page", "page", strconv.Itoa(index+1)) }).
					Style(s.Width(s.Fill), s.AspectRatio(float32(width)/float32(height)))
				if fit {
					img.Style(s.Radius(0))
				} else {
					img.Style(s.MaxWidth(float32(width)))
				}
			}
			for index, part := range d.sections {
				ui.Column().Key(index).Style(s.Gap(6)).Children(func() {
					if part.Name != "" {
						ui.Text(part.Name).Style(s.FontSize(kit.RowFont))
					}
					ui.Text(part.Text).Style(s.FontSize(kit.RowFont))
				})
			}
			if d.partial {
				notice := ui.Text(func() string { return i18n.T(c, "artifact_preview_partial") }).Style(s.FontSize(kit.RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
				if fit {
					notice.Style(s.MarginX(kit.PanelInset), s.MarginBottom(16))
				}
			}
		})
	})
}
