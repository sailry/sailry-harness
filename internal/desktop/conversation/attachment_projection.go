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
	t.Reply.Changes, t.Reply.Citations = p.changes, p.citations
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
