package markdown

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Only mounted images subscribe to the shared, per-Options load result.
func (o *Options) image(c *ui.Context, url string) ui.Reader[ui.ImageSource] {
	e := o.imageEntry(c, url)
	if e == nil {
		return ui.NewSignal[ui.ImageSource](nil)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done {
		return ui.NewSignal(e.src)
	}
	out := ui.NewSignal[ui.ImageSource](nil)
	if e.wait == nil {
		e.wait = make(map[*ui.Signal[ui.ImageSource]]func(ui.ImageSource))
	}
	active := true
	e.wait[out] = func(src ui.ImageSource) {
		c.Post(func() {
			if active {
				out.Set(src)
			}
		})
	}
	ui.OnCleanup(func() {
		active = false
		e.mu.Lock()
		delete(e.wait, out)
		e.mu.Unlock()
	})
	return out
}

type imageWaiters struct {
	wait map[*ui.Signal[ui.ImageSource]]func(ui.ImageSource)
}

func (st *viewState) images(c *ui.Context, i int) {
	in, count := st.imageInlines(i)
	th, o := &st.th, st.o
	ui.Row().Style(s.Wrap(true), s.Gap(th.em(.5))).Children(func() {
		for k := 0; k < len(in); k = in[k].Next {
			n := in[k]
			if n.Kind != parser.Image {
				continue
			}
			alt := parser.PlainText(in[k+1 : n.Next])
			var src ui.Reader[ui.ImageSource]
			var width, height float32
			if o.MountImage != nil {
				src, width, height = o.MountImage(c, n.Dest)
			} else {
				src = o.image(c, n.Dest)
			}
			// A restored full-resolution image replaces just the pixels.
			ui.DynamicOn(func() bool { return !n.Pending && src.Get() != nil }, func(ready bool) {
				if !ready {
					label := alt
					if label == "" {
						label = localized(c.Locale()).image
					}
					if o.ImagePlaceholder != nil {
						o.ImagePlaceholder(c, label, count)
						return
					}
					ui.Row().Style(s.Padding(th.em(.5), th.em(.75)), s.Radius(th.em(.3)), s.Background(th.CodeBackground)).Role(ui.RoleImage).Label(alt).Children(func() { ui.Text(label).Style(s.TextColor(th.Muted), s.FontSize(th.FontSize)) })
					return
				}
				img := ui.Image(src.Get).Fit(ui.Contain).Style(s.MaxWidth(s.Percent(100)), s.Radius(th.em(.3))).Label(alt)
				// A host can replace a thumbnail with a different resolution
				// or crop without unmounting the image or its tooltip.
				type size struct{ w, h, ratio float32 }
				dimensions := ui.NewMemo(func() size {
					iw, ih := width, height
					if iw == 0 || ih == 0 {
						pixels := src.Get()
						if pixels == nil {
							return size{}
						}
						iw, ih = ui.ImageSize(pixels)
					}
					w, h, ratio := o.imageDimensions(iw, ih, n.Dest)
					if w == 0 && h == 0 && width > 0 {
						w, h = width, height
					}
					return size{w, h, ratio}
				})
				img.Style(s.Dynamic(func() s.Attr {
					v := dimensions.Get()
					var attrs [3]s.Attr
					if v.w > 0 {
						attrs[0] = s.Width(v.w)
					}
					if v.h > 0 {
						attrs[1] = s.Height(v.h)
					}
					if v.ratio > 0 {
						attrs[2] = s.AspectRatio(v.ratio)
					}
					return s.Of(attrs[:]...)
				}))
				if n.Title != "" {
					img.Tooltip(n.Title)
				}
			})
		}
	})
}

func (e *imageEntry) notifier(*ui.Context) func(ui.ImageSource) {
	return func(src ui.ImageSource) {
		e.mu.Lock()
		wait := e.wait
		e.wait = nil
		e.mu.Unlock()
		for _, notify := range wait {
			notify(src)
		}
	}
}
