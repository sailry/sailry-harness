package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// imageEntry is an image loading or loaded.
type imageEntry struct {
	imageWaiters
	mu   sync.Mutex
	src  ui.ImageSource
	err  error
	done bool
}

// FileImages returns a LoadImage for the files of directory dir, which
// paths without a scheme are relative to: PNG, JPEG, GIF, WebP, BMP and
// SVG. Other addresses do not load.
func FileImages(dir string) func(url string) (ui.ImageSource, error) {
	return func(url string) (ui.ImageSource, error) {
		if strings.Contains(url, "://") || strings.HasPrefix(url, "data:") {
			return nil, os.ErrNotExist
		}
		path := strings.TrimPrefix(url, "file:")
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, filepath.FromSlash(path))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(filepath.Ext(path), ".svg") {
			return ui.ParseSVG(data)
		}
		return ui.DecodeBitmap(data)
	}
}

func (o *Options) imageDimensions(src ui.ImageSource, dest string) (width, height, ratio float32) {
	var w, h float32
	switch s := src.(type) {
	case *ui.Bitmap:
		iw, ih := s.Size()
		w, h = float32(iw), float32(ih)
	case *ui.SVG:
		w, h = s.Size()
	}
	var reqW, reqH float32
	if o.ImageSize != nil {
		reqW, reqH = o.ImageSize(dest)
	}

	if reqW > 0 && reqH > 0 {
		return reqW, reqH, reqW / reqH
	}
	if w > 0 && h > 0 {
		ratio = w / h
		if reqW > 0 {
			reqH = reqW * h / w
		} else if reqH > 0 {
			reqW = reqH * w / h
		}
	}
	return reqW, reqH, ratio
}

// imageEntry starts one load per URL across all views using these options.
// The host decides how to notify the mounted views when it completes.
func (o *Options) imageEntry(c *ui.Context, url string) *imageEntry {
	if o.LoadImage == nil || url == "" {
		return nil
	}
	if e, ok := o.images.Load(url); ok {
		return e.(*imageEntry)
	}
	v, loaded := o.images.LoadOrStore(url, &imageEntry{})
	e := v.(*imageEntry)
	if !loaded {
		load, notify := o.LoadImage, e.notifier(c)
		go func() {
			src, err := load(url)
			e.mu.Lock()
			e.src, e.err, e.done = src, err, true
			e.mu.Unlock()
			notify(src)
		}()
	}
	return e
}

func (st *viewState) imageInlines(i int) ([]parser.Inline, int) {
	in := st.doc.Inlines(i)
	count := 0
	if st.o.ImagePlaceholder != nil {
		for k := 0; k < len(in); k = in[k].Next {
			if in[k].Kind == parser.Image {
				count++
			}
		}
	}
	return in, count
}
