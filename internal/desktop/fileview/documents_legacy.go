//go:build !mygo1

package fileview

import (
	"fmt"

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
	p := theme.Of(c)
	ui.Scroll(c.Key(key)).Grow(1).MinHeight(0).Children(func() {
		body := ui.Column(c).Gap(16)
		if fit {
			body.FillWidth()
		} else {
			body.Padding(16, 20)
		}
		body.Children(func() {
			for index, page := range d.pages {
				width, height := page.Size()
				img := kit.Image(c.Key(index), page, kit.ImageProps{Fill: true, Contain: true, Variant: kit.ImageBorderless,
					Alt: i18n.T(c, "artifact_preview_page", "page", fmt.Sprint(index+1))}).Role(ui.RoleImage).FillWidth().AspectRatio(float32(width) / float32(height))
				if fit {
					img.Radius(0)
				} else {
					img.MaxWidth(float32(width))
				}
			}
			for index, part := range d.sections {
				ui.Column(c.Key(index)).Gap(6).Children(func() {
					if part.Name != "" {
						ui.Text(c, part.Name)
					}
					ui.Text(c, part.Text).Wrap()
				})
			}
			if d.partial {
				if fit {
					ui.Row(c).PaddingX(kit.PanelInset).PaddingBottom(16).Children(func() {
						ui.Text(c, i18n.T(c, "artifact_preview_partial")).FontSize(kit.RowFont).TextColor(p.MutedForeground).Wrap()
					})
				} else {
					ui.Text(c, i18n.T(c, "artifact_preview_partial")).FontSize(kit.CaptionFont).TextColor(p.MutedForeground)
				}
			}
		})
	})
}
