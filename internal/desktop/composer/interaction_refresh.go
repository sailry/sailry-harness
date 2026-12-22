package composer

import (
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
)

// A newly offered request switches the active popover. After that each
// interaction owns its trigger, so a background approval update cannot
// disturb a question's native text selection.
func (s *State) interactions(c *ui.Context, ctx *Context, actions Actions) {
	offer := ui.NewSignal(uint64(0))
	ui.Watch(func() uint64 { return s.observe(InteractionPart) }, func(_, _ uint64) {
		if s.offer(ctx.Interactions.Approvals, ctx.Interactions.Question) {
			offer.Set(offer.Peek() + 1)
		}
	})
	approvals := ui.NewMemoFunc(func() []Approval {
		s.observe(InteractionPart)
		return ctx.approvalSnapshot()
	}, func(a, b []Approval) bool {
		return slices.EqualFunc(a, b, func(x, y Approval) bool {
			if (x.Reload == nil) != (y.Reload == nil) || (x.Again == nil) != (y.Again == nil) {
				return false
			}
			x.Reload, y.Reload, x.Again, y.Again = nil, nil, nil, nil
			return reflect.DeepEqual(x, y)
		})
	})
	receipts := ui.NewMemoFunc(func() []QuestionReceipt {
		s.observe(InteractionPart)
		list := slices.Clone(ctx.Interactions.QuestionReceipts)
		for i, r := range list {
			if r.Check != nil {
				id := r.ID
				list[i].Check = func() {
					for _, cur := range ctx.Interactions.QuestionReceipts {
						if cur.ID == id && cur.Check != nil && !cur.Busy {
							cur.Check()
							return
						}
					}
				}
			}
		}
		return list
	}, func(a, b []QuestionReceipt) bool {
		return slices.EqualFunc(a, b, func(x, y QuestionReceipt) bool {
			return x.ID == y.ID && x.Prompt == y.Prompt && x.Busy == y.Busy && (x.Check == nil) == (y.Check == nil)
		})
	})
	question := ui.NewMemoFunc(func() *Ask {
		s.observe(InteractionPart)
		return ctx.questionSnapshot()
	}, func(a, b *Ask) bool {
		if a == nil || b == nil {
			return a == b
		}
		if (a.Check == nil) != (b.Check == nil) {
			return false
		}
		x, y := *a, *b
		x.Check, y.Check = nil, nil
		return reflect.DeepEqual(x, y)
	})
	ui.Dynamic(func() {
		offer.Get()
		if list := approvals.Get(); len(list) > 0 {
			s.approvals(c, list, actions)
		} else {
			s.in.approvals = false
		}
	})
	ui.Dynamic(func() {
		offer.Get()
		s.questionReceipts(c, receipts.Get())
	})
	connected := ui.NewMemo(func() bool {
		s.observe(InteractionPart)
		s.observe(ActivityPart)
		return ctx.Activity.Connected && !ctx.Activity.Unsynced
	})
	ui.Dynamic(func() {
		offer.Get()
		if q := question.Get(); q != nil {
			s.ask(c, q, actions)
			return
		}
		if connected.Get() && s.in.asked != "" {
			s.in.question, s.in.asked, s.in.text = false, "", ""
			s.in.choices, s.in.fields = nil, nil
		}
	})
}

// Keep display values independent of in-place host edits. Callbacks resolve
// the latest controller at activation, even if only its closure changed.
func (ctx *Context) approvalSnapshot() []Approval {
	list := slices.Clone(ctx.Interactions.Approvals)
	for i := range list {
		a := &list[i]
		a.Changes = slices.Clone(a.Changes)
		a.Notices = slices.Clone(a.Notices)
		a.Trust = copyValue(a.Trust)
		id := a.ID
		if a.Reload != nil {
			a.Reload = func() {
				for _, cur := range ctx.Interactions.Approvals {
					if cur.ID == id && cur.Failed && cur.Reload != nil {
						cur.Reload()
						return
					}
				}
			}
		}
		if a.Again != nil {
			a.Again = func() {
				for _, cur := range ctx.Interactions.Approvals {
					if cur.ID == id && !cur.Busy && cur.Again != nil {
						cur.Again()
						return
					}
				}
			}
		}
	}
	return list
}

func copyValue[T any](v *T) *T {
	if v == nil {
		return nil
	}
	return new(*v)
}

func (ctx *Context) questionSnapshot() *Ask {
	q := copyValue(ctx.Interactions.Question)
	if q == nil {
		return nil
	}
	q.Options = slices.Clone(q.Options)
	q.Fields = slices.Clone(q.Fields)
	for i := range q.Fields {
		f := &q.Fields[i]
		f.Options = slices.Clone(f.Options)
		f.Minimum, f.Maximum = copyValue(f.Minimum), copyValue(f.Maximum)
		f.MinItems, f.MaxItems = copyValue(f.MinItems), copyValue(f.MaxItems)
		f.MinLength, f.MaxLength = copyValue(f.MinLength), copyValue(f.MaxLength)
	}
	if q.Check != nil {
		id := q.ID
		q.Check = func() {
			if cur := ctx.Interactions.Question; cur != nil && cur.ID == id && cur.Check != nil && !cur.Busy && !cur.Disabled {
				cur.Check()
			}
		}
	}
	return q
}
