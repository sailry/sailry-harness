//go:build !mygo1

package markdown

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// image returns the image at url once loaded, starting to load it the
// first time.
func (st *viewState) image(c *ui.Context, url string) ui.ImageSource {
	e := st.o.imageEntry(c, url)
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.src
}

// images builds a paragraph of images alone: each as large as it is, at
// most as wide as the view, its description showing until it loads.
func (st *viewState) images(c *ui.Context, i int) ui.Element {
	th := &st.th
	in, count := st.imageInlines(i)
	row := ui.Row(c).Wrap().Gap(th.em(0.5)).AlignSelf(ui.Stretch)
	return row.Children(func() {
		for k := 0; k < len(in); k = in[k].Next {
			n := &in[k]
			if n.Kind != parser.Image {
				continue
			}
			alt := parser.PlainText(in[k+1 : n.Next])
			src := st.image(c, n.Dest)
			if src == nil || n.Pending {
				label := alt
				if label == "" {
					label = localized(c.Locale()).image
				}
				if st.o.ImagePlaceholder != nil {
					st.o.ImagePlaceholder(c.Key(k), label, count)
					continue
				}
				ph := ui.Row(c).Padding(th.em(0.5), th.em(0.75)).Radius(th.em(0.3)).Background(th.CodeBackground)
				ph.Role(ui.RoleImage).Label(alt)
				ph.Children(func() { ui.Text(c, label).TextColor(th.Muted).FontSize(th.FontSize) })
				continue
			}
			img := ui.Image(c, src).Radius(th.em(0.3)).MaxWidthPercent(100).Label(alt)
			w, h, ratio := st.o.imageDimensions(src, n.Dest)
			if w > 0 {
				img.Width(w)
			}
			if h > 0 {
				img.Height(h)
			}
			if ratio > 0 {
				img.AspectRatio(ratio)
			}
			if n.Title != "" {
				img.Tooltip(n.Title)
			}
		}
	})
}

type imageWaiters struct{}

func (e *imageEntry) notifier(c *ui.Context) func(ui.ImageSource) {
	services := c.Services()
	return func(ui.ImageSource) { services.Invalidate() }
}
