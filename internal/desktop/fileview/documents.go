package fileview

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/office"
	"github.com/sailry/sailry-harness/internal/pdfrender"
)

const (
	pdfPreviewPages = 8
	pdfPreviewEdge  = 1200
	// DocumentLimit is the maximum size loaded for rich document previews (64 MiB).
	DocumentLimit = viewapi.RichDocumentLimit
)

// IsRichDocument reports whether name is a rich document format handled by
// the embedded document previewer (PDF, Office, OFD, eBook, email, mindmap,
// etc.; excludes media, images, HTML, Markdown, and source code).
func IsRichDocument(name string) bool {
	return viewapi.IsRichDocument(name)
}

type Document struct {
	sections []office.Part
	pages    []*ui.Bitmap
	partial  bool
}

func ReadDocument(ctx context.Context, name string, data []byte) (Document, error) {
	var document Document
	if strings.HasSuffix(strings.ToLower(name), ".pdf") {
		pdf, err := pdfrender.OpenPDF(ctx, data)
		if err != nil {
			return Document{}, err
		}
		defer pdf.Close()
		if pdf.Pages() == 0 {
			return Document{}, fmt.Errorf("PDF has no pages")
		}
		document.partial = pdf.Pages() > pdfPreviewPages
		for index := range min(pdf.Pages(), pdfPreviewPages) {
			if err := ctx.Err(); err != nil {
				return Document{}, err
			}
			page, err := pdf.RenderImage(index, pdfPreviewEdge)
			if err != nil {
				return Document{}, err
			}
			document.pages = append(document.pages, ui.NewBitmap(page))
		}
		return document, nil
	}
	parts, err := office.Parts(name, data)
	if err != nil {
		return Document{}, err
	}
	budget := Limit
	for index, part := range parts {
		if index == 128 || budget == 0 {
			document.partial = true
			break
		}
		if end := min(len(part.Text), office.TextLimit, budget); end < len(part.Text) {
			for end > 0 && !utf8.RuneStart(part.Text[end]) {
				end--
			}
			part.Text = strings.Clone(part.Text[:end])
			document.partial = true
		}
		budget -= len(part.Text)
		document.sections = append(document.sections, part)
	}
	return document, nil
}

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
