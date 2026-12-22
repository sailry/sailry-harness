package composer

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// Indicator is a progress ring of the toolbar, as a package declares one
// (plugin ui Indicator; plugins/contributions/controls/indicator.rs): the
// statistics package's context usage, directly left of the model chip.
type Indicator struct {
	ID string
	// Percent is the part of the ring filled, 0 to 100. An unmeasured value
	// is 0: the ring shows its track alone.
	Percent float64
	// Loading sweeps the ring instead of filling it: a compaction runs.
	Loading bool
	// Tone colors the ring: Caution and Negative are the warning and danger
	// colors, any other tone the muted text color.
	Tone kit.Tone
	// Hint is the tooltip and the accessible name, in the package's words;
	// "" while the value is unknown, which shows no tooltip.
	Hint string
	// Start puts it among the toolbar's leading controls (align start), not
	// before the model chip.
	Start bool
	// Panel builds the popover of an indicator with a handler, which makes
	// the ring a button: Open says whether it shows, Toggle asks to show or
	// hide it, Disabled keeps it from being asked. Without a Panel the ring
	// takes no clicks.
	Panel    func(c *ui.Context)
	Open     bool
	Toggle   func(open bool)
	Disabled bool
}

// ringInset is the room on each side of a ring (kit.Ring, 15 across).
const ringInset = 4

// indicators builds the toolbar's rings on one side, in the order given.
func (s *State) indicators(c *ui.Context, ctx *Context, start bool) {
	// Host closures are rebound with each context. Compare the ring itself
	// and let an open panel consume the latest callback independently.
	type key struct {
		id       string
		fallback int
	}
	type ring struct {
		key
		hint                 string
		percent              float64
		tone                 kit.Tone
		loading, panel, open bool
		disabled             bool
	}
	visible := ui.NewMemoFunc(func() []ring {
		s.observe(ToolbarPart)
		s.observe(RunPart)
		s.observe(NoticePart)
		s.observe(ActivityPart)
		var rings []ring
		if !ctx.HideDevelopment {
			for i, in := range ctx.Indicators {
				if in.Start == start {
					k := key{id: in.ID}
					if k.id == "" {
						k.fallback = i
					}
					rings = append(rings, ring{k, in.Hint, in.Percent, in.Tone, in.Loading && !ctx.Activity.Unsynced, in.Panel != nil, in.Open, in.Disabled})
				}
			}
		}
		return rings
	}, slices.Equal[[]ring])
	ui.For(visible.Get, func(r ring) key { return r.key }, func(r ring) {
		current := func() *Indicator {
			for i := range ctx.Indicators {
				in := &ctx.Indicators[i]
				if in.Start == start && in.ID == r.id && (r.id != "" || r.fallback == i) {
					return in
				}
			}
			return nil
		}
		ui.Dynamic(func() {
			if in := current(); in != nil {
				shown := *in
				shown.Loading = r.loading
				s.indicator(c, &shown, current)
			}
		})
	})
}

// indicator is one ring: 4 on each side of it and its hint as the tooltip.
// One with a panel is a small round ghost button whose popover opens over
// its end; the others are not pressable.
func (s *State) indicator(c *ui.Context, in *Indicator, current func() *Indicator) {
	if in.Panel == nil {
		box := ui.Row().Style(style.NoShrink(true), style.Padding(0, ringInset, 0, ringInset), style.Align(style.Center))
		kit.Tooltip(c, box, in.Hint)
		box.Children(func() { kit.Ring(c, in.Percent, in.Loading, in.Tone, in.Hint) })
		return
	}
	open := ui.NewSignal(in.Open)
	b := kit.GhostLook(c, ui.ButtonBase(), in.Open).Label(in.Hint).Style(style.Height(24), style.Padding(0, ringInset), style.Radius(12), style.NoShrink(true)).Disabled(in.Disabled)
	if !in.Open {
		kit.Tooltip(c, b, in.Hint)
	}
	b.HasPopup(ui.PopupDialog).Expanded(open).Children(func() { kit.Ring(c, in.Percent, in.Loading, in.Tone, "") }).OnClick(func() {
		if latest := current(); latest != nil && latest.Toggle != nil {
			open.Set(!open.Peek())
		}
	})
	ui.Watch(open.Get, func(show, _ bool) {
		if latest := current(); show != in.Open && latest != nil && latest.Toggle != nil {
			in.Open = show
			latest.Toggle(show)
		}
	})
	kit.Popover(c, b, open, func(panel ui.Element) {
		panel.Children(func() {
			ui.Dynamic(func() {
				s.observe(ToolbarPart)
				s.observe(RunPart)
				s.observe(NoticePart)
				if latest := current(); latest != nil && latest.Panel != nil {
					latest.Panel(c)
				}
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 8})
}
