package conversation

import "github.com/egoist/mygo/ui"

// Compact can copy several launches into one disclosure. The catalog can
// still enrich the original children without a new transcript publication.
// Keep only positions in the mounted turn, never pointers to an old page.
type childPositions struct {
	byTurn   map[string]childPosition
	revision uint64
}

type childPosition struct{ block, index int }

func (p childPositions) lookup(blocks []Block, k Child) *Child {
	at, ok := p.byTurn[k.Turn]
	if !ok || at.block >= len(blocks) || at.index >= len(blocks[at.block].Children) {
		return nil
	}
	current := &blocks[at.block].Children[at.index]
	if current.ID != k.ID || current.Turn != k.Turn {
		return nil
	}
	return current
}

func (cache *turnCache) childIdentity(k Child) Child {
	if cache == nil || cache.mount == nil || k.Turn == "" || k.ID == "" {
		return k
	}
	m := cache.mount
	rev := m.revision.Get()
	i := cache.index()
	if i < 0 {
		return k
	}
	blocks := m.turns[i].Reply.Blocks
	p := &cache.children
	current := p.lookup(blocks, k)
	if current == nil && (p.byTurn == nil || p.revision != rev) {
		p.revision = rev
		p.byTurn = make(map[string]childPosition)
		for bi := range blocks {
			for ci := range blocks[bi].Children {
				p.byTurn[blocks[bi].Children[ci].Turn] = childPosition{bi, ci}
			}
		}
		current = p.lookup(blocks, k)
	}
	if current != nil {
		k.Model, k.Effort, k.Avatar = current.Model, current.Effort, current.Avatar
	}
	return k
}

func (cache *turnCache) childRow(c *ui.Context, k Child, actions Actions) {
	current := ui.NewMemo(func() Child { return cache.childIdentity(k) })
	ui.Dynamic(func() { child(c, current.Get(), actions) })
}

// Only the three fields observed by childIdentity are independent of the
// surrounding group. Status and task identity still change the disclosure.
func sameBoundChild(a, b Child) bool {
	if a.ID != "" && a.Turn != "" {
		a.Model, a.Effort, a.Avatar = b.Model, b.Effort, b.Avatar
	}
	return a == b
}
