//go:build !mygo1

package conversation

import (
	"strings"
	"unsafe"

	"github.com/egoist/mygo/ui"
)

// Grouping rules as pure functions over the view models so tests can check
// them without a view.

// groupable reports a call that joins the calls around it into one block.
// A tool's declaration chooses it (grouping: standalone sets Standalone).
func groupable(c Call) bool { return !c.Terminal && !c.Standalone }

// Compact prepares a reply's blocks for display: blank text goes, calls
// that never group get blocks of their own, and adjacent tool blocks, and
// adjacent children blocks, join. The task's progress card keeps its place
// without splitting the run of calls around it: later calls join the block
// before it, so a growing run never adds a second block below the card.
// Failures stay at the end of the answer, outside the work region even when
// later work or children were projected.
// isCompact reports whether blocks are already in the form Compact produces,
// allowing Compact to reuse them without allocating.
func isCompact(blocks []Block) bool {
	seenError := false
	canJoinTools := false
	for i := range blocks {
		b := &blocks[i]
		if seenError && b.Kind != ErrorBlock {
			return false
		}
		switch b.Kind {
		case ErrorBlock:
			seenError = true
			canJoinTools = false
		case TextBlock:
			if strings.TrimSpace(b.Text) == "" {
				return false
			}
			canJoinTools = false
		case ToolsBlock:
			if len(b.Calls) == 0 {
				return false
			}
			if len(b.Calls) == 1 {
				g := groupable(b.Calls[0])
				if canJoinTools && g {
					return false
				}
				canJoinTools = g
				continue
			}
			if canJoinTools {
				return false
			}
			for j := range b.Calls {
				if !groupable(b.Calls[j]) {
					return false
				}
			}
			canJoinTools = true
		case ChildrenBlock:
			if len(b.Calls) > 0 || (b.Children != nil && len(b.Children) == 0) || (i+1 < len(blocks) && blocks[i+1].Kind == ChildrenBlock) {
				return false
			}
			canJoinTools = false
		case ProgressBlock:
		default:
			canJoinTools = false
		}
	}
	return true
}

// groupableRunLen counts consecutive groupable calls starting at
// blocks[blockIdx].Calls[callIdx] that will merge into one ToolsBlock.
func groupableRunLen(blocks []Block, blockIdx, callIdx int) int {
	count := 0
	for j := callIdx; j < len(blocks[blockIdx].Calls); j++ {
		if !groupable(blocks[blockIdx].Calls[j]) {
			return count
		}
		count++
	}
	for i := blockIdx + 1; i < len(blocks); i++ {
		b := &blocks[i]
		switch b.Kind {
		case ProgressBlock:
			continue
		case TextBlock:
			if strings.TrimSpace(b.Text) == "" {
				continue
			}
			return count
		case ToolsBlock:
			for j := range b.Calls {
				if !groupable(b.Calls[j]) {
					return count
				}
				count++
			}
		default:
			return count
		}
	}
	return count
}

func Compact(blocks []Block) []Block {
	if len(blocks) == 0 {
		return nil
	}
	if isCompact(blocks) {
		return blocks[:len(blocks):len(blocks)]
	}
	var out []Block
	var failures []Block
	joinFrom := 0
	appendChildCall := func(c Call, hint int, solo []Call) {
		n := len(out)
		for n > joinFrom && out[n-1].Kind == ProgressBlock {
			n--
		}
		if n > joinFrom {
			last := &out[n-1]
			if last.Kind == ToolsBlock && groupable(c) && groupable(last.Calls[len(last.Calls)-1]) {
				last.Calls = append(last.Calls, c)
				return
			}
		}
		if !groupable(c) {
			out = append(out, Block{Kind: ToolsBlock, Calls: solo})
			return
		}
		if hint < 1 {
			hint = 1
		}
		calls := make([]Call, 1, hint)
		calls[0] = c
		out = append(out, Block{Kind: ToolsBlock, Calls: calls})
	}
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		switch {
		case b.Kind == ErrorBlock:
			failures = append(failures, b)
			joinFrom = len(out)
		case b.Kind == TextBlock && strings.TrimSpace(b.Text) == "":
		case b.Kind == ToolsBlock:
			for j, c := range b.Calls {
				if !groupable(c) {
					out = append(out, Block{Kind: ToolsBlock, Calls: b.Calls[j : j+1 : j+1]})
					continue
				}
				n := len(out)
				for n > joinFrom && out[n-1].Kind == ProgressBlock {
					n--
				}
				if n > joinFrom {
					last := &out[n-1]
					if last.Kind == ToolsBlock && groupable(last.Calls[len(last.Calls)-1]) {
						last.Calls = append(last.Calls, c)
						continue
					}
				}
				run := groupableRunLen(blocks, i, j)
				if j == 0 && run == len(b.Calls) {
					out = append(out, Block{Kind: ToolsBlock, Calls: b.Calls[:len(b.Calls):len(b.Calls)]})
					break
				}
				calls := make([]Call, 1, run)
				calls[0] = c
				out = append(out, Block{Kind: ToolsBlock, Calls: calls})
			}
		case b.Kind == ChildrenBlock:
			// Consecutive launches share one count after their original call
			// disclosures. A later launch starts a new count, not a session total.
			joinFrom = len(out)
			var children []Child
			for {
				for j, c := range b.Calls {
					appendChildCall(c, len(b.Calls)-j, b.Calls[j:j+1:j+1])
				}
				children = append(children, b.Children...)
				if i+1 >= len(blocks) || blocks[i+1].Kind != ChildrenBlock {
					break
				}
				i++
				b = blocks[i]
			}
			out = append(out, Block{Kind: ChildrenBlock, Children: children})
		default:
			out = append(out, b)
		}
	}
	return append(out, failures...)
}

type replySections struct {
	work, answer, failures []Block
	hasWork, endsInRetry   bool
}

func (p replySections) runningToolVisible() bool {
	for _, section := range [][]Block{p.work, p.answer} {
		for _, block := range section {
			if block.Kind == ToolsBlock {
				for _, call := range block.Calls {
					if call.Running {
						return true
					}
				}
			}
		}
	}
	return false
}

func addressedText(b Block) bool {
	return b.Kind == TextBlock && b.Label != "" && strings.TrimSpace(b.Text) != ""
}

// partitionReply only groups visible blocks. Addressed replies and errors
// stay outside the work fold, as do trailing terminal calls.
func partitionReply(blocks []Block, expanded bool) replySections {
	var parts replySections
	var visible, addressed []Block
	if expanded {
		visible = Compact(blocks)
		start := AnswerFrom(visible)
		parts.work = visible[:start]
		for i, b := range visible[:start] {
			if addressedText(b) {
				if len(addressed) == 0 {
					parts.work = append(make([]Block, 0, start-1), visible[:i]...)
				}
				addressed = append(addressed, b)
			} else if len(addressed) > 0 {
				parts.work = append(parts.work, b)
			}
		}
		parts.hasWork = len(parts.work) > 0
		parts.endsInRetry = parts.hasWork && parts.work[len(parts.work)-1].Kind == RetryBlock
		visible = visible[start:]
	} else {
		start := AnswerFrom(blocks)
		parts.hasWork = start > 0
		parts.endsInRetry = start > 0 && blocks[start-1].Kind == RetryBlock
		for i := 0; i < start; i++ {
			if blocks[i].Kind == ErrorBlock {
				parts.failures = append(parts.failures, blocks[i])
			} else if addressedText(blocks[i]) {
				addressed = append(addressed, blocks[i])
			}
		}
		if start > 0 && blocks[start-1].Kind == ToolsBlock {
			calls := blocks[start-1].Calls
			first := len(calls)
			for first > 0 && calls[first-1].Terminal {
				first--
			}
			for i := first; i < len(calls); i++ {
				visible = append(visible, Block{Kind: ToolsBlock, Calls: calls[i : i+1 : i+1]})
			}
		}
		tail := Compact(blocks[start:])
		if len(visible) == 0 {
			visible = tail
		} else {
			visible = append(visible, tail...)
		}
	}
	end := len(visible)
	for end > 0 && visible[end-1].Kind == ErrorBlock {
		end--
	}
	parts.answer = visible[:end]
	if len(addressed) > 0 {
		parts.answer = append(addressed, parts.answer...)
	}
	if len(parts.failures) == 0 {
		parts.failures = visible[end:]
	} else {
		parts.failures = append(parts.failures, visible[end:]...)
	}
	parts.endsInRetry = parts.endsInRetry && len(parts.answer) == 0 && len(parts.failures) == 0
	return parts
}

type replyPartitionCache struct {
	valid        bool
	blocksPtr    *Block
	blocksLen    int
	stripSpeaker string
	expanded     bool
	sig          uint64
	streamTail   bool
	tailSig      uint64
	parts        replySections
}

// cachedPartitionReply reuses a reply's compacted sections across unchanged
// frames while the row stays mounted, falling back to partitionReply whenever
// the slice, stripped speaker, fold state, or any rendered block/call field changes.
func cachedPartitionReply(owner ui.Element, blocks []Block, stripSpeaker string, expanded bool) replySections {
	if len(blocks) == 0 {
		return replySections{}
	}
	cache := ui.Local(owner, "reply-parts", func() replyPartitionCache { return replyPartitionCache{} })
	if cache == nil {
		workBlocks := blocks
		if stripSpeaker != "" {
			workBlocks = withoutSpeaker(blocks, stripSpeaker)
		}
		return partitionReply(workBlocks, expanded)
	}
	return cache.partition(blocks, stripSpeaker, expanded)
}

func (cache *replyPartitionCache) partition(blocks []Block, stripSpeaker string, expanded bool) replySections {
	ptr := &blocks[0]
	// A nonblank final text block cannot change grouping. Reuse the compacted
	// tool history as the answer streams, but always read the current tail.
	last := len(blocks) - 1
	streamTail := expanded && stripSpeaker == "" && last > 0 && blocks[last].Kind == TextBlock && strings.TrimSpace(blocks[last].Text) != ""
	prefix := blocks
	var tailSig uint64
	if streamTail {
		prefix = blocks[:last]
		tailSig = blocksSignature(blocks[last:])
	}
	sig := blocksSignature(prefix)
	if cache.valid && cache.blocksPtr == ptr && cache.blocksLen == len(blocks) && cache.stripSpeaker == stripSpeaker && cache.expanded == expanded && cache.streamTail == streamTail && cache.sig == sig {
		if !streamTail || cache.tailSig == tailSig {
			return cache.parts
		}
		if len(cache.parts.answer) == 1 {
			cache.tailSig = tailSig
			cache.parts.answer = blocks[last:len(blocks):len(blocks)]
			return cache.parts
		}
	}
	workBlocks := blocks
	if stripSpeaker != "" {
		workBlocks = withoutSpeaker(blocks, stripSpeaker)
	}
	parts := partitionReply(workBlocks, expanded)
	*cache = replyPartitionCache{
		valid:        true,
		blocksPtr:    ptr,
		blocksLen:    len(blocks),
		stripSpeaker: stripSpeaker,
		expanded:     expanded,
		sig:          sig,
		streamTail:   streamTail,
		tailSig:      tailSig,
		parts:        parts,
	}
	return parts
}

const (
	fnvOffset64 = 14695981039346656037
	fnvPrime64  = 1099511628211
)

func mixU64(h, v uint64) uint64 {
	return (h ^ v) * fnvPrime64
}

func mixBool(h uint64, v bool) uint64 {
	if v {
		return mixU64(h, 1)
	}
	return mixU64(h, 0)
}

func mixStringHeader(h uint64, s string) uint64 {
	h = mixU64(h, uint64(len(s)))
	if len(s) == 0 {
		return h
	}
	return mixU64(h, uint64(uintptr(unsafe.Pointer(unsafe.StringData(s)))))
}

func blocksSignature(blocks []Block) uint64 {
	h := uint64(fnvOffset64)
	h = mixU64(h, uint64(len(blocks)))
	for i := range blocks {
		b := &blocks[i]
		h = mixU64(h, uint64(b.Kind))
		h = mixStringHeader(h, b.Text)
		h = mixStringHeader(h, b.SourceTurn)
		h = mixStringHeader(h, b.Label)
		if b.Kind == ErrorBlock {
			h = mixStringHeader(h, b.RecoveryHint)
		}
		h = mixU64(h, uint64(len(b.Fields)))
		if len(b.Fields) > 0 {
			h = mixU64(h, uint64(uintptr(unsafe.Pointer(&b.Fields[0]))))
		}
		h = mixU64(h, uint64(uintptr(unsafe.Pointer(b.Question))))
		h = mixU64(h, uint64(len(b.Children)))
		// Compact copies consecutive launches into one group. The live session
		// can enrich the original children in place after the first frame.
		for j := range b.Children {
			child := &b.Children[j]
			h = mixStringHeader(h, child.ID)
			h = mixStringHeader(h, child.Turn)
			h = mixStringHeader(h, child.Title)
			h = mixStringHeader(h, child.Bot)
			h = mixStringHeader(h, child.Model)
			h = mixStringHeader(h, child.Effort)
			h = mixStringHeader(h, child.Avatar)
			h = mixStringHeader(h, child.Error)
			h = mixU64(h, uint64(child.Status))
			h = mixBool(h, child.Unsynced)
		}
		h = mixU64(h, uint64(len(b.Steps)))
		if len(b.Steps) > 0 {
			h = mixU64(h, uint64(uintptr(unsafe.Pointer(&b.Steps[0]))))
		}
		h = mixU64(h, uint64(len(b.Images)))
		if len(b.Images) > 0 {
			h = mixU64(h, uint64(uintptr(unsafe.Pointer(&b.Images[0]))))
		}
		h = mixU64(h, uint64(len(b.Files)))
		for j := range b.Files {
			f := &b.Files[j]
			h = mixStringHeader(h, f.ID)
			h = mixU64(h, uint64(f.State))
			h = mixBool(h, f.Exportable)
		}
		h = mixU64(h, uint64(len(b.Sources)))
		h = mixU64(h, uint64(len(b.Suggestions)))
		h = mixU64(h, uint64(uintptr(unsafe.Pointer(b.Retry))))
		h = mixU64(h, uint64(uintptr(unsafe.Pointer(b.Visual))))
		h = mixU64(h, uint64(len(b.Calls)))
		for j := range b.Calls {
			c := &b.Calls[j]
			h = mixStringHeader(h, c.ID)
			h = mixStringHeader(h, c.Name)
			h = mixStringHeader(h, c.Label)
			h = mixStringHeader(h, c.LabelKey)
			h = mixStringHeader(h, c.Icon)
			h = mixStringHeader(h, c.Detail)
			h = mixStringHeader(h, c.Error)
			h = mixStringHeader(h, c.DetailRevision)
			flags := uint64(c.State)
			if c.Code {
				flags |= 1 << 8
			}
			if c.Failed {
				flags |= 1 << 9
			}
			if c.Warning {
				flags |= 1 << 10
			}
			if c.Pending {
				flags |= 1 << 11
			}
			if c.Running {
				flags |= 1 << 12
			}
			if c.AwaitingModel {
				flags |= 1 << 13
			}
			if c.Standalone {
				flags |= 1 << 14
			}
			if c.Terminal {
				flags |= 1 << 15
			}
			if c.wrap {
				flags |= 1 << 16
			}
			if c.Load != nil {
				flags |= 1 << 17
			}
			if c.BackgroundDetail != nil {
				flags |= 1 << 18
			}
			if c.EarlyPreview {
				flags |= 1 << 19
			}
			h = mixU64(h, flags)
			h = mixU64(h, uint64(uintptr(unsafe.Pointer(c.Output))))
			if out := c.Output; out != nil {
				h = mixStringHeader(h, out.Text)
				h = mixStringHeader(h, out.Failure)
				h = mixBool(h, out.Command)
				h = mixBool(h, out.ToolFailure)
				h = mixU64(h, uint64(len(out.Paths)))
				h = mixU64(h, uint64(len(out.Notices)))
				h = mixU64(h, uint64(len(out.Images)))
				h = mixU64(h, uint64(len(out.Publications)))
				h = mixU64(h, uint64(uintptr(unsafe.Pointer(out.Diff))))
				h = mixU64(h, uint64(uintptr(unsafe.Pointer(out.Table))))
			}
			h = mixU64(h, uint64(uintptr(unsafe.Pointer(c.Background))))
			if bg := c.Background; bg != nil {
				h = mixBool(h, bg.Running)
				h = mixU64(h, uint64(bg.Outcome))
				h = mixBool(h, bg.Waiting)
				h = mixStringHeader(h, bg.Preview)
				if bg.Exit != nil {
					h = mixU64(h, uint64(*bg.Exit)^0x8000000000000000)
				}
			}
		}
	}
	return h
}

// work reports a block that belongs in the collapsible work region:
// everything but text, questions, the answer's pictures, files and
// visuals, failures, the notice that the answer was cut, and tool blocks of
// interactions alone.
func work(b Block) bool {
	switch b.Kind {
	case TextBlock, QuestionBlock, ImagesBlock, FilesBlock, VisualBlock, ErrorBlock, LimitBlock, ScreenWaitBlock:
		return false
	case ToolsBlock:
		for _, c := range b.Calls {
			if !c.Terminal {
				return true
			}
		}
		return false
	}
	return true
}

// AnswerFrom is the index of the first block after the last work block:
// the blocks before it fold into the work region, the rest are the answer.
func AnswerFrom(blocks []Block) int {
	for i := len(blocks) - 1; i >= 0; i-- {
		if work(blocks[i]) {
			return i + 1
		}
	}
	return 0
}

// pathList reports a call whose body lists the paths it touched: two or
// more, or one other than its detail.
func pathList(c Call) bool {
	if c.Output == nil {
		return false
	}
	n := len(c.Output.Paths)
	return n >= 2 || n == 1 && c.Output.Paths[0] != c.Detail
}

// awaitingModel is a call whose row sweeps while the model's next output is
// awaited: a foreground call of the returned batch that did not fail, is
// not awaiting approval and takes no warning color.
func awaitingModel(call Call) bool {
	return call.AwaitingModel && call.Background == nil && !call.Failed && !call.Pending && !flagged(call)
}

// uniquePaths lists paths once each, in order: a path row is keyed by its
// path.
func uniquePaths(paths []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// lastLines keeps a command's last 100 lines, returning how many it hid.
func lastLines(text string) (string, int) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) <= 100 {
		return strings.Join(lines, "\n"), 0
	}
	return strings.Join(lines[len(lines)-100:], "\n"), len(lines) - 100
}

// previewText is what a closed preview of lines shows: a command's last
// previewLines, as its end is what it came to, and another text's first.
// Shown in full it is at most expandedLines. hidden is how many lines are
// left out.
func previewText[T any](lines []T, full, command bool) (shown []T, hidden int) {
	limit := previewLines
	if full {
		limit = expandedLines
	}
	if len(lines) <= limit {
		return lines, 0
	}
	if command {
		return lines[len(lines)-limit:], len(lines) - limit
	}
	return lines[:limit], len(lines) - limit
}
