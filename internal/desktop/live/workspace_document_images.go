package live

import (
	"bytes"
	"image"
	"slices"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"golang.org/x/image/draw"
)

func (p *workspaceProject) documentMarkdown(path string) *markdown.Options {
	file, loaded := p.files[path]
	if !loaded {
		return nil
	}
	p.checkDocumentImagesRevision(path, file.Revision)
	if p.documentImages == nil {
		p.documentImages = map[string]*documentImages{}
	}
	images := p.documentImages[path]
	if images == nil {
		version := ""
		if file.Revision != nil {
			version = *file.Revision
		}
		descriptor := attachmentDescriptor{worktree: p.owner.ID, path: path, revision: file.Revision}
		images = newDocumentImages(p.runtime.ctx, p.runtime, descriptor, version)
		p.documentImages[path] = images
	}
	return images.markdownOptions()
}

// markdownOptions is for native Markdown documents only. Enable it before
// starting any image loads. HTML shares its own cache with its fallback.
func (d *documentImages) markdownOptions() *markdown.Options {
	if d.placements == nil {
		d.placements = make(map[string]*workspaceImage)
	}
	opts := d.options()
	opts.MountImage = d.mountImage
	return opts
}

func (p *workspaceProject) checkDocumentImagesRevision(path string, revision *string) {
	images := p.documentImages[path]
	if images == nil {
		return
	}
	version := ""
	if revision != nil {
		version = *revision
	}
	if images.version != version {
		images.cancel()
		delete(p.documentImages, path)
	}
}

func (p *workspaceProject) pruneDocumentImages() {
	if len(p.documentImages) == 0 {
		return
	}
	open := p.panel.Files.Open()
	for path, images := range p.documentImages {
		if !slices.Contains(open, path) {
			images.cancel()
			delete(p.documentImages, path)
		}
	}
}

func (p *workspaceProject) closeDocumentImages() {
	for _, images := range p.documentImages {
		images.cancel()
	}
	p.documentImages = nil
}

const workspaceImageEdge = 256

// Only the UI thread touches placements. The immutable poster and dimensions
// keep the layout steady while a returning view decodes the original offline.
type workspaceImage struct {
	source        *ui.Signal[ui.ImageSource]
	poster        ui.ImageSource
	width, height float32
	readers       int
	loading       bool
	needsDecode   bool
}

func (d *documentImages) mountImage(c *ui.Context, reference string) (ui.Reader[ui.ImageSource], float32, float32) {
	ref, use := d.markdownLocation(reference)
	entry := d.placements[ref]
	if entry == nil {
		entry = &workspaceImage{}
		d.placements[ref] = entry
	}
	entry.readers++
	ui.OnCleanup(func() {
		entry.readers--
		if entry.readers == 0 {
			entry.source = nil
			if entry.poster == nil && !entry.loading {
				delete(d.placements, ref)
			}
		}
	})
	if entry.source == nil {
		entry.source = ui.NewSignal(entry.poster)
		if !entry.loading && (entry.poster == nil || entry.needsDecode) {
			entry.loading = d.owner.async(func() {
				img := d.image(ref, use)
				full, err := img.original()
				if d.ctx.Err() != nil {
					return
				}
				c.Post(func() {
					entry.loading = false
					if d.ctx.Err() != nil || err != nil {
						if entry.readers == 0 {
							delete(d.placements, ref)
						}
						return
					}
					entry.poster = img.source
					entry.needsDecode = img.fallback != nil
					entry.width, entry.height = ui.ImageSize(full)
					if entry.readers > 0 {
						entry.source.Set(full)
					}
				})
			})
		}
	}
	return entry.source, entry.width, entry.height
}

// decodeWorkspaceImage runs inside the document's decoder slot, after its
// transfer and pixel limits. Deliver the full bitmap to the first caller and
// keep only the poster and the original bytes for later mounts.
func (d *documentImages) decodeWorkspaceImage(img *documentImage) {
	var initial atomic.Pointer[ui.Bitmap]
	if bytes.HasPrefix(img.data, []byte{0xff, 0xd8}) && bytes.Contains(img.data, []byte("Exif\x00\x00")) {
		// MyGo applies the camera orientation to both sizes.
		img.source, img.err = ui.DecodeBitmapScaled(img.data, workspaceImageEdge)
	} else {
		pixels, _, err := image.Decode(bytes.NewReader(img.data))
		if err != nil {
			img.err = err
			return
		}
		if err := d.ctx.Err(); err != nil {
			img.err = err
			return
		}
		w, h := pixels.Bounds().Dx(), pixels.Bounds().Dy()
		side := max(w, h)
		poster := image.NewRGBA(image.Rect(0, 0, max(1, w*workspaceImageEdge/side), max(1, h*workspaceImageEdge/side)))
		draw.ApproxBiLinear.Scale(poster, poster.Bounds(), pixels, pixels.Bounds(), draw.Src, nil)
		img.source = ui.NewBitmap(poster)
		initial.Store(ui.NewBitmap(pixels))
	}
	img.fallback = func() (*ui.Bitmap, error) {
		if first := initial.Swap(nil); first != nil {
			return first, nil
		}
		return d.decodeFallback(img.data)
	}
}
