//go:build mygo1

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
			src := o.image(c, n.Dest)
			ui.Dynamic(func() {
				source := src.Get()
				if source == nil || n.Pending {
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
				img := ui.Image(func() ui.ImageSource { return source }).Fit(ui.Contain).Style(s.MaxWidth(s.Percent(100)), s.Radius(th.em(.3))).Label(alt)
				w, h, ratio := o.imageDimensions(source, n.Dest)
				if w > 0 {
					img.Style(s.Width(w))
				}
				if h > 0 {
					img.Style(s.Height(h))
				}
				if ratio > 0 {
					img.Style(s.AspectRatio(ratio))
				}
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
