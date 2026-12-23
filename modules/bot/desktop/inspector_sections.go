package botdesktop

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type disclosure struct {
	open        *ui.Signal[bool]
	initialized bool
}

// A contributor owns the contents of its two slots. Without a stable key the
// closure may have captured new data even when the group count is unchanged.
type inspectorSlot struct {
	key, hint string
	draw      func(*ui.Context, func())
}

func sameInspectorSlot(a, b inspectorSlot) bool {
	if a.draw == nil || b.draw == nil {
		return a.draw == nil && b.draw == nil && a.hint == b.hint
	}
	return a.key != "" && a.key == b.key
}

type inspectorContent struct {
	sections   []InspectorSection
	emptyLabel string
	memory     bool
}

func (p *controller) inspectorGroups(c *ui.Context, ctx *ui.Memo[SlotContext], edit, closePopover func(), buildGroups func(func())) {
	data := ui.NewMemoFunc(func() inspectorContent {
		current := ctx.Get()
		ct := current.Contact
		sections, info := p.overviewContributions(c, current)
		group := ct.Kind == "group"
		if group {
			people := InspectorSection{ID: "members", Title: i18n.T(c, "bot_card_tab_members"), Order: 20, Count: len(ct.Members), BodyKey: "members", ActionsKey: "edit",
				Render: func(c *ui.Context, close func()) { p.inspectorMembers(c, ctx, close) }}
			if p.services.OpenRosterEditor != nil && ct.ID != "" && !ct.Builtin {
				people.Actions = func(c *ui.Context, _ func()) {
					kit.IconButton(c, icons.Plus, i18n.T(c, "bot_card_manage_members"), 30, false).Key("edit").Style(style.TextColor(theme.Of(c).MutedForeground)).OnClick(edit)
				}
			}
			sections = append(sections, people)
		}
		if p.cfg.inspectorChannels {
			count := 0
			for _, ch := range p.channels {
				if ch.TargetRecipient == ct.Key {
					count++
				}
			}
			recipient, writable := ct.Key, current.CanWrite
			connect := func() {
				if closePopover != nil {
					closePopover()
				}
				p.channel.openNew(recipient)
			}
			sections = append(sections, InspectorSection{ID: "channels", Title: i18n.T(c, "bot_channel_add"), Order: inspectorChannelOrder, Count: count, Empty: count == 0,
				BodyKey: "channels", ActionsKey: strconv.FormatBool(writable),
				Actions: func(c *ui.Context, _ func()) {
					kit.IconButton(c, icons.Plus, i18n.T(c, "bot_channel_add"), 30, false).Key("add").Style(style.TextColor(theme.Of(c).MutedForeground)).Disabled(!writable).OnClick(connect)
				},
				Render: func(c *ui.Context, close func()) { p.inspectorChannels(c, ctx, connect, close) },
			})
		}
		sections = slices.DeleteFunc(sections, func(sec InspectorSection) bool { return sec.Render == nil || sec.GroupOnly && !group })
		slices.SortStableFunc(sections, func(a, b InspectorSection) int { return cmp.Compare(a.Order, b.Order) })
		mem := p.contactMemories
		hasMemory := !group && mem != nil && mem.target == ct.Key && mem.node == ct.Node && mem.done && !mem.failed && len(mem.entries) > 0
		return inspectorContent{sections, info.EmptyLabel, hasMemory}
	}, nil)
	type groupKey struct {
		id    string
		extra bool
	}
	layout := ui.NewMemoFunc(func() []groupKey {
		s := data.Get().sections
		keys := make([]groupKey, len(s))
		for i, sec := range s {
			keys[i] = groupKey{sec.ID, sec.Order >= inspectorChannelOrder}
		}
		return keys
	}, slices.Equal[[]groupKey])
	memory := ui.NewMemo(func() bool { return data.Get().memory })
	groups := map[string]*disclosure{}
	disclosureFor := func(id string) *disclosure {
		state := groups[id]
		if state == nil {
			state = &disclosure{open: ui.NewSignal(false)}
			groups[id] = state
		}
		return state
	}
	memoryOpen := ui.NewSignal(true)
	// Late memories and plugin sections change the fold registry, but
	// must not replace a pressed action in another group.
	ui.Dynamic(func() {
		keys, hasMemory := layout.Get(), memory.Get()
		buildGroups(func() {
			for _, key := range keys {
				composer.RegisterOverviewGroup(c, disclosureFor(key.id).open)
			}
			if hasMemory {
				composer.RegisterOverviewGroup(c, memoryOpen)
			}
		})
	})
	sections := func(extra bool) func() []string {
		return ui.NewMemoFunc(func() []string {
			var ids []string
			for _, key := range layout.Get() {
				if key.extra == extra {
					ids = append(ids, key.id)
				}
			}
			return ids
		}, slices.Equal).Get
	}
	primary, extras := sections(false), sections(true)
	draw := func(ids func() []string, extra bool) {
		ui.For(ids, func(id string) string { return id }, func(id string) {
			ui.Dynamic(func() { renderInspectorSection(c, data, id, extra, disclosureFor(id), closePopover) })
		})
	}
	draw(primary, false)
	ui.Show(func() bool { return len(extras()) > 0 || memory.Get() }, func() {
		ui.Column().Key("extras").Style(style.Width(style.Fill), style.MinWidth(0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(func() style.Color { return theme.Of(c).Separator() }), style.PaddingY(11)).Children(func() {
			draw(extras, true)
			ui.Dynamic(func() {
				if memory.Get() {
					p.renderContactMemorySection(c, ctx, closePopover, memoryOpen)
				}
			})
		})
	})
}

func renderInspectorSection(c *ui.Context, data *ui.Memo[inspectorContent], id string, extra bool, state *disclosure, closePopover func()) {
	current := func() InspectorSection {
		for _, sec := range data.Get().sections {
			if sec.ID == id {
				return sec
			}
		}
		return InspectorSection{}
	}
	// The first nonempty primary group opens once. Keep the same signal for
	// the disclosure, subsequent data deliveries and the host fold button.
	ui.Watch(func() bool {
		sec := current()
		return sec.Render != nil && (!sec.Empty || state.open.Get())
	}, func(ready, _ bool) {
		if ready && !state.initialized {
			state.initialized = true
			if !extra {
				state.open.Set(true)
			}
		}
	})
	title := ui.NewMemo(func() string { return current().Title })
	count := ui.NewMemo(func() int { return current().Count })
	actions := ui.NewMemoFunc(func() inspectorSlot {
		sec := current()
		if sec.Actions == nil && sec.Empty {
			return inspectorSlot{hint: data.Get().emptyLabel}
		}
		return inspectorSlot{key: sec.ActionsKey, draw: sec.Actions}
	}, sameInspectorSlot)
	body := ui.NewMemoFunc(func() inspectorSlot {
		sec := current()
		return inspectorSlot{key: sec.BodyKey, draw: sec.Render}
	}, sameInspectorSlot)
	g := kit.SidebarGroup{Key: id, Open: state.open, Actions: func(style.Color) {
		slot := actions.Get()
		if slot.draw != nil {
			slot.draw(c, closePopover)
		} else if slot.hint != "" {
			ui.Text(slot.hint).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(theme.Of(c).SecondaryInk()), style.MinWidth(0), style.Shrink(1))
		}
	}}
	composer.OverviewSectionBinding(c, g, extra, title.Get, count.Get, func() {
		ui.Dynamic(func() {
			if draw := body.Get().draw; draw != nil {
				draw(c, closePopover)
			}
		})
	})
}

// Keep "Show more" mounted while a member or channel changes in place.
// The shared list owns expansion and only its length changes the layout.
func inspectorList[T comparable](c *ui.Context, items ui.Reader[[]T], limit int, empty func(), draw func(T)) {
	count := ui.NewMemo(func() int { return len(items.Get()) })
	ui.Dynamic(func() {
		n := count.Get()
		if n == 0 {
			empty()
			return
		}
		kit.InspectorList(c, n, limit, func(_ *ui.Context, i int) {
			row := ui.NewMemo(func() T {
				list := items.Get()
				if i >= len(list) {
					var zero T
					return zero
				}
				return list[i]
			})
			ui.Dynamic(func() { draw(row.Get()) })
		})
	})
}
