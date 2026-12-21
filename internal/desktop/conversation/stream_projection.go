package conversation

import (
	"reflect"
	"slices"
)

// A feed can re-create the work preceding a streaming answer on every token.
// Compare the visible values, not the backing addresses used by the partition
// cache. Keep a private snapshot so an in-place edit is visible as well.
func (v *mountedStream) capturePrefix(blocks []Block) bool {
	if v.text.Peek() != "" {
		blocks = blocks[:len(blocks)-1]
	}
	if len(blocks) > maxProjectedItems {
		return false
	}
	v.prefix = slices.Clone(blocks)
	for i := range v.prefix {
		b := &v.prefix[i]
		if b.Question != nil || b.Visual != nil || b.Retry != nil || len(b.Fields)+len(b.Sources)+len(b.Suggestions) != 0 {
			return false
		}
		b.Steps, b.Children = slices.Clone(b.Steps), slices.Clone(b.Children)
		var group projectedAttachments
		if !group.capture(b.Images, b.Files) {
			return false
		}
		b.Images, b.Files = group.images, group.files
		b.Calls = slices.Clone(b.Calls)
		for j := range b.Calls {
			call := &b.Calls[j]
			if (call.Load != nil || call.BackgroundDetail != nil) && v.shape.resource == 0 {
				return false
			}
			if call.Background != nil {
				bg := *call.Background
				if bg.Exit != nil {
					exit := *bg.Exit
					bg.Exit = &exit
				}
				call.Background = &bg
			}
			if call.Output != nil {
				out := *call.Output
				// Large expanded details and custom callbacks have their own lifecycle.
				if out.Diff != nil || out.Table != nil || out.Copy != nil || out.AttachCards != nil {
					return false
				}
				out.Paths, out.Notices = slices.Clone(out.Paths), slices.Clone(out.Notices)
				var assets projectedAttachments
				if !assets.capture(out.Images, out.Publications) {
					return false
				}
				out.Images, out.Publications = assets.images, assets.files
				call.Output = &out
			}
		}
	}
	return true
}

func (v *mountedStream) matchesPrefix(blocks []Block) bool {
	if v.text.Peek() != "" {
		blocks = blocks[:len(blocks)-1]
	}
	if len(v.prefix) != len(blocks) {
		return false
	}
	for i, b := range blocks {
		p := v.prefix[i]
		if projectBlock(&b) != projectBlock(&p) || b.RecoveryHint != p.RecoveryHint || b.Question != nil || b.Visual != nil || b.Retry != nil || len(b.Fields)+len(b.Sources)+len(b.Suggestions) != 0 ||
			!slices.Equal(p.Steps, b.Steps) || !slices.Equal(p.Children, b.Children) || len(p.Calls) != len(b.Calls) {
			return false
		}
		group := projectedAttachments{images: p.Images, files: p.Files}
		if !group.matches(b.Images, b.Files) {
			return false
		}
		for j, call := range b.Calls {
			prev := p.Calls[j]
			// Live loaders are scoped to the same page, call and detail revision.
			if (prev.Load == nil) != (call.Load == nil) || (prev.BackgroundDetail == nil) != (call.BackgroundDetail == nil) {
				return false
			}
			prev.Load, call.Load, prev.BackgroundDetail, call.BackgroundDetail = nil, nil, nil, nil
			if !reflect.DeepEqual(prev, call) {
				return false
			}
		}
	}
	return true
}
