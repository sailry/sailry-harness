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

// Share the cost of one square table (cells, headers and row descriptors)
// across all tool details in the snapshot. A tall, narrow table or a diff
// can then exceed the row count without losing the whole turn's snapshot.
const maxProjectedDetails = maxProjectedItems * (maxProjectedItems + 2)

func captureBlocks(dst *[]Block, blocks []Block, resource uint64) bool {
	return blockBindings{}.capture(dst, blocks, resource)
}

func (bound blockBindings) capture(dst *[]Block, blocks []Block, resource uint64) bool {
	remaining := maxProjectedDetails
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
		// The work disclosure owns published tool details. Opaque output
		// callbacks still require the normal snapshot checks below.
		if bound.work && b.Kind == ToolsBlock && boundCalls(b.Calls) {
			b.Calls = nil
			continue
		}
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
					remaining -= len(d.Lines)
					if remaining < 0 {
						return false
					}
					d.Lines = slices.Clone(d.Lines)
					out.Diff = &d
				}
				if out.Table != nil {
					table := *out.Table
					remaining -= len(table.Rows) + len(table.Columns)
					if remaining < 0 {
						return false
					}
					cells := 0
					for _, row := range table.Rows {
						cells += len(row)
						if cells > remaining {
							return false
						}
					}
					remaining -= cells
					// Pack the cell descriptors together instead of making
					// a separate allocation for every short row.
					data := make([]string, cells)
					table.Columns, table.Rows = slices.Clone(table.Columns), slices.Clone(table.Rows)
					for k, row := range table.Rows {
						n := copy(data, row)
						table.Rows[k] = data[:n:n]
						data = data[n:]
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
	return compareBlocks(prefix, blocks, blockBindings{})
}

type blockBindings struct {
	children, work bool
}

func boundCalls(calls []Call) bool {
	for i := range calls {
		call := &calls[i]
		if call.Terminal || call.Output != nil && (call.Output.Copy != nil || call.Output.AttachCards != nil) {
			return false
		}
	}
	return len(calls) != 0
}

func compareBlocks(prefix, blocks []Block, bound blockBindings) bool {
	if len(prefix) != len(blocks) {
		return false
	}
	for i, b := range blocks {
		p := prefix[i]
		if projectBlock(&b) != projectBlock(&p) || b.RecoveryHint != p.RecoveryHint || !reflect.DeepEqual(p.Question, b.Question) || !reflect.DeepEqual(p.Retry, b.Retry) || !reflect.DeepEqual(p.Visual, b.Visual) ||
			!slices.Equal(p.Fields, b.Fields) || !slices.Equal(p.Sources, b.Sources) || !slices.Equal(p.Suggestions, b.Suggestions) ||
			!slices.Equal(p.Steps, b.Steps) {
			return false
		}
		if bound.children {
			if !slices.EqualFunc(p.Children, b.Children, sameBoundChild) {
				return false
			}
		} else if !slices.Equal(p.Children, b.Children) {
			return false
		}
		group := projectedAttachments{images: p.Images, files: p.Files}
		if !group.matches(b.Images, b.Files) {
			return false
		}
		if bound.work && b.Kind == ToolsBlock && len(p.Calls) == 0 {
			if !boundCalls(b.Calls) {
				return false
			}
			continue
		}
		if len(p.Calls) != len(b.Calls) {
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

// Compare the common fields directly. Boxing two Call values per tool on
// every text delta otherwise allocates in proportion to the entire history.
// Live loaders are scoped to the same page, call and detail revision.
func sameCall(a, b Call) bool {
	return a.ID == b.ID && a.Name == b.Name && a.State == b.State && a.DetailRevision == b.DetailRevision &&
		a.Running == b.Running && a.AwaitingModel == b.AwaitingModel && a.Pending == b.Pending &&
		a.Label == b.Label && a.LabelKey == b.LabelKey && a.Icon == b.Icon && a.Detail == b.Detail &&
		a.Code == b.Code && a.Error == b.Error && a.Failed == b.Failed && a.Warning == b.Warning &&
		a.ConfigureMCP == b.ConfigureMCP && a.Standalone == b.Standalone && a.Terminal == b.Terminal && a.Lines == b.Lines && a.Hits == b.Hits &&
		a.Publication == b.Publication && a.EarlyPreview == b.EarlyPreview &&
		a.wrap == b.wrap && a.count == b.count && a.steady == b.steady &&
		(a.Load == nil) == (b.Load == nil) && (a.BackgroundDetail == nil) == (b.BackgroundDetail == nil) &&
		(a.Background == b.Background || reflect.DeepEqual(a.Background, b.Background)) &&
		sameCallOutput(a.Output, b.Output)
}

func sameCallOutput(a, b *Output) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Copy != nil || b.Copy != nil || a.AttachCards != nil || b.AttachCards != nil {
		return false
	}
	assets := projectedAttachments{images: a.Images, files: a.Publications}
	return a.Text == b.Text && a.Command == b.Command && a.Failure == b.Failure && a.ToolFailure == b.ToolFailure &&
		slices.Equal(a.Paths, b.Paths) && slices.Equal(a.Notices, b.Notices) && assets.matches(b.Images, b.Publications) &&
		sameDiff(a.Diff, b.Diff) && sameTable(a.Table, b.Table)
}

func sameDiff(a, b *Diff) bool {
	return a == b || a != nil && b != nil && a.Path == b.Path && a.Added == b.Added && a.Removed == b.Removed &&
		slices.Equal(a.Lines, b.Lines)
}

func sameTable(a, b *Table) bool {
	return a == b || a != nil && b != nil && slices.Equal(a.Columns, b.Columns) &&
		slices.EqualFunc(a.Rows, b.Rows, slices.Equal[[]string])
}
