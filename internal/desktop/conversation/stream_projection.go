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
	return captureBlocks(&v.prefix, blocks, v.shape.resource)
}

func captureBlocks(dst *[]Block, blocks []Block, resource uint64) bool {
	prefix := slices.Clone(blocks)
	for i := range prefix {
		b := &prefix[i]
		if b.Question != nil {
			q := *b.Question
			q.Answers, q.Options = slices.Clone(q.Answers), slices.Clone(q.Options)
			b.Question = &q
		}
		if b.Retry != nil {
			retry := *b.Retry
			b.Retry = &retry
		}
		if b.Visual != nil {
			visual := *b.Visual
			b.Visual = &visual
		}
		b.Fields, b.Sources, b.Suggestions = slices.Clone(b.Fields), slices.Clone(b.Sources), slices.Clone(b.Suggestions)
		b.Steps, b.Children = slices.Clone(b.Steps), slices.Clone(b.Children)
		var group projectedAttachments
		if !group.capture(b.Images, b.Files) {
			return false
		}
		b.Images, b.Files = group.images, group.files
		b.Calls = slices.Clone(b.Calls)
		for j := range b.Calls {
			call := &b.Calls[j]
			if (call.Load != nil || call.BackgroundDetail != nil) && resource == 0 {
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
				if out.Copy != nil || out.AttachCards != nil {
					return false
				}
				if out.Diff != nil {
					d := *out.Diff
					if len(d.Lines) > maxProjectedItems {
						return false
					}
					d.Lines = slices.Clone(d.Lines)
					out.Diff = &d
				}
				if out.Table != nil {
					table := *out.Table
					if len(table.Rows) > maxProjectedItems || len(table.Columns) > maxProjectedItems {
						return false
					}
					table.Columns, table.Rows = slices.Clone(table.Columns), slices.Clone(table.Rows)
					for k, row := range table.Rows {
						if len(row) > maxProjectedItems {
							return false
						}
						table.Rows[k] = slices.Clone(row)
					}
					out.Table = &table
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
	*dst = prefix
	return true
}

func (v *mountedStream) matchesPrefix(blocks []Block) bool {
	if v.text.Peek() != "" {
		blocks = blocks[:len(blocks)-1]
	}
	return matchesBlocks(v.prefix, blocks)
}

func matchesBlocks(prefix, blocks []Block) bool {
	if len(prefix) != len(blocks) {
		return false
	}
	for i, b := range blocks {
		p := prefix[i]
		if projectBlock(&b) != projectBlock(&p) || b.RecoveryHint != p.RecoveryHint || !reflect.DeepEqual(p.Question, b.Question) || !reflect.DeepEqual(p.Retry, b.Retry) || !reflect.DeepEqual(p.Visual, b.Visual) ||
			!slices.Equal(p.Fields, b.Fields) || !slices.Equal(p.Sources, b.Sources) || !slices.Equal(p.Suggestions, b.Suggestions) ||
			!slices.Equal(p.Steps, b.Steps) || !slices.Equal(p.Children, b.Children) || len(p.Calls) != len(b.Calls) {
			return false
		}
		group := projectedAttachments{images: p.Images, files: p.Files}
		if !group.matches(b.Images, b.Files) {
			return false
		}
		for j, call := range b.Calls {
			if !sameCall(p.Calls[j], call) {
				return false
			}
		}
	}
	return true
}

// Live loaders are scoped to the same page, call and detail revision.
func sameCall(prev, call Call) bool {
	if (prev.Load == nil) != (call.Load == nil) || (prev.BackgroundDetail == nil) != (call.BackgroundDetail == nil) {
		return false
	}
	prev.Load, call.Load, prev.BackgroundDetail, call.BackgroundDetail = nil, nil, nil, nil
	return reflect.DeepEqual(prev, call)
}
