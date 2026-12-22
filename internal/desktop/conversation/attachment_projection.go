package conversation

import (
	"reflect"
	"slices"
)

// Keep descriptor values, not the host's mutable slices and file thumbnails.
// Bitmap and player handles are identities: never compare decoded pixels or
// invoke a resolver from a row memo (it may subscribe or start a load).
type projectedAttachments struct {
	images []Image
	files  []File
}

// bind supplies the row's private Turn copy with stable action arguments.
// In particular, a file menu can outlive the projection that owned its
// thumbnail pointer. Never rewrite the host's block slice in place.
func (p *textProjection) bind(t *Turn) {
	t.Reply.Citations = p.citations
	t.Images, t.Files = p.input.images, p.input.files
	cloned := false
	for i := range p.blocks {
		group := p.blocks[i].attachments
		if group == nil {
			continue
		}
		if !cloned {
			t.Reply.Blocks = slices.Clone(t.Reply.Blocks)
			cloned = true
		}
		b := &t.Reply.Blocks[i]
		b.Images, b.Files = group.images, group.files
	}
}

func (a *projectedAttachments) capture(images []Image, files []File) bool {
	for i := range images {
		if !comparableImage(images[i]) {
			return false
		}
	}
	a.images, a.files = slices.Clone(images), slices.Clone(files)
	for i, f := range a.files {
		if f.Image != nil {
			if !comparableImage(*f.Image) {
				return false
			}
			im := *f.Image
			a.files[i].Image = &im
		}
	}
	return true
}

func comparableImage(im Image) bool {
	return im.Source == nil || reflect.ValueOf(im.Source).Comparable()
}

func (a *projectedAttachments) matches(images []Image, files []File) bool {
	if len(a.images) != len(images) || len(a.files) != len(files) {
		return false
	}
	for i, im := range images {
		if !comparableImage(im) || im != a.images[i] {
			return false
		}
	}
	for i, f := range files {
		old := a.files[i]
		if old.Image != nil && f.Image != nil {
			if !comparableImage(*f.Image) || *old.Image != *f.Image {
				return false
			}
			old.Image, f.Image = nil, nil
		}
		if old != f {
			return false
		}
	}
	return true
}

// A provisional feed may vouch for individual image resolvers before it
// publishes a page. The key must cover the callback owner and the immutable
// source. Never call ResolveImage here: it subscribes and can start a load.
type transcriptImageSource interface {
	TranscriptImageSource(id string) any
}

func (m *sessionMount) provisionalImageSources(images []Image, blocks []Block) []any {
	host, ok := m.actions.(transcriptImageSource)
	if !ok || m.session == nil || m.session.ResolveImage == nil {
		return nil
	}
	var sources []any
	add := func(images []Image) bool {
		if len(images) > maxProjectedItems-len(sources) {
			return false
		}
		for _, im := range images {
			key := host.TranscriptImageSource(im.ID)
			if key == nil || !reflect.ValueOf(key).Comparable() {
				return false
			}
			sources = append(sources, key)
		}
		return true
	}
	if !add(images) {
		return nil
	}
	for i := range blocks {
		b := &blocks[i]
		if b.Kind == ImagesBlock && !add(b.Images) {
			return nil
		}
	}
	return sources
}
