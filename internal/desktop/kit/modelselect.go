package kit

import (
	"reflect"
	"slices"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ModelSelect renders a snapshot. The caller owns the current choice.
func ModelSelect(c *ui.Context, o ModelSelectProps) ui.Element {
	return ModelSelectBound(c, func() ModelSelectProps { return o })
}

// ModelSelectBound follows form values and a changing catalog without
// replacing the trigger, popover or its selection ticket.
func ModelSelectBound(c *ui.Context, read func() ModelSelectProps) ui.Element {
	open := ui.NewSignal(false)
	b := selectFrame(c, ui.ButtonBase().HasPopup(ui.PopupListBox).Expanded(open))
	b.Label(func() string { return read().Label }).Disabled(func() bool { return read().Disabled })
	b.Style(s.When(func() bool { return read().ReadOnly }, s.Cursor(s.CursorDefault)))
	// The click handler checks availability before opening, and the mounted
	// popover follows it while open. Snapshot props have nothing to watch.
	var picker ModelPickerState
	b.Children(func() {
		// Keep the selected label and avatar independent of form notifications
		// and changes to the other choices. Events still read the live props.
		type display struct {
			name, effort, provider, role, avatar, team, placeholder, warning string
			mark, speed                                                      *ui.SVG
			empty, warned, readOnly                                          bool
		}
		type trigger struct {
			display
			members []string
		}
		current := ui.NewMemoFunc(func() trigger {
			o := read()
			v := trigger{display: display{empty: o.Model == "", readOnly: o.ReadOnly, placeholder: o.Placeholder}}
			if o.SelectedRole != "" {
				for _, role := range o.Roles {
					if role.ID == o.SelectedRole {
						v.role, v.name, v.avatar = role.ID, role.Name, role.Avatar
						return v
					}
				}
			}
			if o.SelectedTeam != "" {
				for _, team := range o.Teams {
					if team.ID == o.SelectedTeam {
						v.team, v.name, v.members = team.ID, team.Name, slices.Clone(team.Members)
						return v
					}
				}
			}
			chosen, listed := o.find(o.Model)
			v.name = optionDisplayName(chosen)
			switch {
			case v.empty:
				v.name = o.None
			case !listed:
				if v.name = o.Stored; v.name == "" {
					v.name = o.Model[strings.LastIndex(o.Model, "/")+1:]
				}
			case slices.Contains(chosen.Efforts, o.Effort):
				v.effort = o.Effort
			}
			v.warned = !v.empty && (!listed || o.Unavailable != "")
			if v.warned {
				v.warning = o.Unavailable
			} else if !v.empty {
				v.mark, v.provider = modelBrandSVG(chosen), chosen.Provider
				if o.OnSpeedChange != nil && o.Speed != "" && o.Speed != "off" && len(chosen.SpeedOptions) > 0 {
					v.speed = icons.Zap
					if o.Speed == "ultrafast" {
						v.speed = icons.ZapDouble
					}
				}
			}
			return v
		}, func(a, b trigger) bool { return a.display == b.display && slices.Equal(a.members, b.members) })
		ui.Dynamic(func() {
			v := current.Get()
			p := theme.Of(c)
			name, effort := v.name, v.effort
			value := name
			if effort != "" {
				value += " · " + effort
			}
			b.Value(value)
			if v.warned && v.warning != "" {
				Tooltip(c, b, v.warning)
			} else {
				b.Tooltip("")
			}
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
				text := func(label string) ui.Element {
					return ui.Text(label).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				}
				switch {
				case v.role != "":
					RoleAvatar(c, v.role, v.avatar, 16)
					text(name)
				case v.team != "":
					SquadAvatar(c, v.team, v.members, 16)
					text(name)
				case name == "":
					text(v.placeholder).Style(s.TextColor(p.MutedForeground))
				case v.empty:
					text(name)
				case v.warned:
					ui.Icon(icons.TriangleAlert).Style(s.FontSize(14), s.Shrink(0), s.TextColor(p.Warning))
					text(name).Style(s.TextColor(p.MutedForeground))
				default:
					modelMark(p, ModelOption{Name: v.name, Provider: v.provider, Mark: v.mark}, 16, p.Foreground)
					text(name)
					if effort != "" {
						ui.Text(effort).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(0), s.TextColor(p.MutedForeground))
					}
					if v.speed != nil {
						ui.Icon(v.speed).Style(s.FontSize(13), s.Shrink(0), s.TextColor(p.Primary))
					}
				}
			})
			if !v.readOnly {
				selectChevron(c, open.Get)
			}
		})
	}).OnClick(func() {
		o := read()
		if o.ReadOnly || o.Disabled {
			return
		}
		if open.Peek() {
			open.Set(false)
			return
		}
		chosen, listed := o.find(o.Model)
		expanded := map[string]bool{}
		if o.Model != "" && listed {
			expanded[CanonicalModelKey(chosen)] = true
		}
		brand := ""
		if o.SelectedRole != "" && slices.ContainsFunc(o.Roles, func(x RoleOption) bool { return x.ID == o.SelectedRole }) {
			brand = ModelRailRoles
		} else if o.SelectedTeam != "" && slices.ContainsFunc(o.Teams, func(x TeamOption) bool { return x.ID == o.SelectedTeam }) {
			brand = ModelRailTeams
		}
		picker = ModelPickerState{Brand: brand, Expanded: expanded, Cursor: o.Model, Enter: true}
		open.Set(true)
	})
	size, window := b.Size(), c.Size()
	Popover(c, b, open, func(panel ui.Element) {
		Snapped(panel.Style(s.Padding(8), s.Width(func() float32 { return min(max(320, size.Get().Width), max(200, window.Get().Width-16)) })))
		o := ui.Untrack(read)
		active := true
		selection := TrackModelSelection(c, &active, ModelSelectionRequest{Context: o.SelectionContext, Owner: o.SelectionOwner, Placement: o.Placement, Model: o.Model, Effort: o.Effort, Kinds: o.Kinds, Anchor: b.Bounds(), Hooks: o.Hooks})
		if selection != nil {
			selection.onFinish = func() { open.Set(false) }
			ui.Effect(func() { size.Get(); selection.request.Anchor = b.Bounds() })
		}
		available := ui.NewMemo(func() bool {
			if !open.Get() || !active {
				return false
			}
			o := read()
			return !o.Disabled && !o.ReadOnly && (selection == nil || selection.request.Owner == o.SelectionOwner && selection.Active())
		})
		ui.Watch(available.Get, func(ok, _ bool) {
			if !ok {
				open.Set(false)
			}
		})
		catalog := modelSelectCatalog(read)
		ui.Dynamic(func() {
			if !available.Get() {
				return
			}
			list := catalog.Get()
			panel := ModelPickerPanelProps{
				Selection: selection, Label: list.label, None: list.none,
				Models: list.models, Kinds: list.kinds, Roles: list.roles, Teams: list.teams,
				AutoEffort: list.autoEffort, AutoSpeed: list.autoSpeed, Hooks: list.hooks, Placement: list.placement,
				Current: func() ModelPickerValue {
					o := read()
					return ModelPickerValue{o.Model, o.SelectedRole, o.SelectedTeam, o.Effort, o.Speed}
				},
				Close: func() { open.Set(false) },
				OnSelectModel: func(model, effort string, close bool) {
					o := read()
					if o.OnChange != nil && (model != o.Model || effort != o.Effort) {
						o.OnChange(model, effort)
					}
					if close {
						if selection != nil {
							selection.Complete(ModelSelectionResult{Model: model, Effort: effort})
						}
						open.Set(false)
					}
				},
				OnSelectRole: func(id string) {
					if selectRole := read().OnSelectRole; selectRole != nil {
						selectRole(id)
					}
					open.Set(false)
				},
				OnSelectTeam: func(id string) {
					if selectTeam := read().OnSelectTeam; selectTeam != nil {
						selectTeam(id)
					}
					open.Set(false)
				},
			}
			if list.speed {
				panel.OnSpeedChange = func(speed string) {
					if change := read().OnSpeedChange; change != nil {
						change(speed)
					}
				}
			}
			if list.settings {
				panel.OpenSettings = func() {
					if open := read().OpenSettings; open != nil {
						open()
					}
				}
			}
			ModelPickerPanel(c, &picker, panel)
		})
	})
	return b
}

// Form notifications may replace every callback and repeat the same models.
// Keep one snapshot of the visible catalog. Events read the current handlers.
type modelCatalog struct {
	label, none, placement, autoEffort, autoSpeed string
	models                                        []ModelOption
	kinds                                         []ModelKind
	roles                                         []RoleOption
	teams                                         []TeamOption
	hooks                                         *ModelPickerHooks
	speed, settings                               bool
}

func modelSelectCatalog(read func() ModelSelectProps) *ui.Memo[*modelCatalog] {
	var last *modelCatalog
	return ui.NewMemo(func() *modelCatalog {
		o := read()
		next := modelCatalog{label: o.Label, none: o.None, placement: o.Placement, autoEffort: o.AutoEffort, autoSpeed: o.AutoSpeed,
			models: o.Models, kinds: o.Kinds, roles: o.Roles, teams: o.Teams, hooks: o.Hooks, speed: o.OnSpeedChange != nil, settings: o.OpenSettings != nil}
		if last != nil && last.hooks == next.hooks && reflect.DeepEqual(*last, next) {
			return last
		}
		next.models = copyModels(o.Models)
		next.kinds = slices.Clone(o.Kinds)
		next.roles = slices.Clone(o.Roles)
		next.teams = slices.Clone(o.Teams)
		for i := range next.teams {
			next.teams[i].Members = slices.Clone(next.teams[i].Members)
		}
		last = &next
		return last
	})
}

// modelMark draws a model's family brand mark (or provider mark/initial fallback).
func modelMark(p *theme.Palette, m ModelOption, size float32, color s.Color) {
	if mark := modelBrandSVG(m); mark != nil {
		ui.Icon(mark).Style(s.FontSize(size), s.Shrink(0), s.TextColor(color))
		return
	}
	initial := []rune(strings.TrimSpace(m.Provider))
	if len(initial) == 0 {
		initial = []rune(strings.TrimSpace(optionDisplayName(m)))
	}
	if len(initial) == 0 {
		return
	}
	ui.Row().Style(s.Size(size), s.Shrink(0), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Secondary)).Children(func() {
		ui.Text(string(unicode.ToUpper(initial[0]))).Style(s.FontSize(size*0.62), s.SingleLine(true), s.TextColor(color))
	})
}

// Keep hover quieter than the neutral selected surface in built-in dark themes.
func modelHoverBg(p *theme.Palette) s.Color {
	if p.Dark && p.Variant == nil {
		return p.Tokens.FillQuaternary.Mix(p.Tokens.FillTertiary, 0.5)
	}
	return p.Hover
}

func modelSelectedBg(p *theme.Palette) s.Color {
	return p.SelectionAccent()
}

func modelBadge(c *ui.Context, m ModelOption) {
	var label ui.Element
	if m.ManagedSource != "" {
		label = Badge(c, m.Badge, Neutral)
	} else {
		label = ui.Text(m.Badge).Style(s.FontSize(BadgeFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.SingleLine(true))
	}
	label.Style(s.Ellipsis("…"), s.MaxWidth(112), s.Shrink(0))
	tip := m.BadgeTooltip
	if len(m.BadgeTooltipLocales) > 0 {
		if localized := m.BadgeTooltipLocales[i18n.Match(c.Locale())]; localized != "" {
			tip = localized
		}
	}
	Tooltip(c, label, tip)
}

func modelRow(p *theme.Palette, key any, label string, selected func() bool, content func()) ui.Element {
	b := ui.ButtonBase().Key(key).Label(label).Role(ui.RoleOption).AccessSelected(selected).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(modelRowHeight), s.Shrink(0), s.PaddingX(8), s.Gap(8), s.Radius(p.RadiusLg), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer), s.TextColor(p.PopoverForeground))
	modelOptionLook(b, p, selected)
	return b.Children(func() {
		ui.Text(label).Style(s.FontSize(RowFont), s.LineHeight(20.0/14), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if content != nil {
			content()
		}
	})
}

func modelOptionLook(b ui.Element, p *theme.Palette, selected func() bool) {
	b.Style(s.Hover(s.Background(modelHoverBg(p))), s.Pressed(s.Background(modelSelectedBg(p))), s.When(selected, s.Background(modelSelectedBg(p)), s.Hover(s.Background(modelSelectedBg(p)))))
}

func (o ModelPickerPanelProps) withValue(v ModelPickerValue) ModelPickerPanelProps {
	o.SelectedModel, o.SelectedRole, o.SelectedTeam, o.Effort, o.Speed = v.Model, v.Role, v.Team, v.Effort, v.Speed
	return o
}

func (o ModelPickerPanelProps) speedToggle(c *ui.Context, m ModelOption, change func(model, effort string, close bool)) {
	if o.OnSpeedChange == nil || m.Locked || len(m.SpeedOptions) == 0 {
		return
	}
	p := theme.Of(c)
	off := ""
	if o.AutoSpeed != "" {
		off = "off"
	}
	current, at := "", -1
	if m.ID == o.SelectedModel {
		current = o.Speed
	}
	for i, opt := range m.SpeedOptions {
		if opt.ID == current {
			at = i
		}
	}
	icon, state := icons.Zap, i18n.T(c, "composer_feature_off")
	if at >= 0 {
		switch opt := m.SpeedOptions[at]; {
		case opt.ID == "fast":
			state = i18n.T(c, "composer_feature_fast")
		case opt.Name != "":
			state = opt.Name
		default:
			state = opt.ID
		}
		if m.SpeedOptions[at].ID == "ultrafast" {
			icon = icons.ZapDouble
		}
	}
	label := i18n.T(c, "composer_feature_fast") + " · " + state
	b := ui.ButtonBase().Key("speed").Label(label).Style(s.Size(24, 24), s.Shrink(0), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).AccessSelected(at >= 0).Style(s.TextColor(p.MutedForeground))
	if at >= 0 {
		b.Style(s.Background(p.Primary.Alpha(.14)), s.TextColor(p.Primary))
	} else {
		b.Style(s.Hover(s.Background(p.Hover), s.TextColor(p.PopoverForeground)))
	}
	Tooltip(c, b, label)
	b.Children(func() { ui.Icon(icon).Style(s.FontSize(14)) }).OnClick(func() {
		next := off
		if at+1 < len(m.SpeedOptions) {
			next = m.SpeedOptions[at+1].ID
		}
		current := o
		if o.Current != nil {
			current = o.withValue(o.Current())
		}
		if m.ID != current.SelectedModel {
			change(m.ID, current.carried(m), false)
		}
		if o.Selection == nil || o.Selection.Active() {
			o.OnSpeedChange(next)
		}
	})
}

// ModelColumnHeading heads a column of model choices.
func ModelColumnHeading(c *ui.Context, text string) ui.Element {
	return ui.Row().Key("heading").Style(s.Width(s.Fill), s.Height(modelRowHeight), s.Shrink(0), s.PaddingX(8), s.Align(s.Center)).Children(func() {
		ui.Text(text).Style(s.FontSize(RowFont), s.LineHeight(20.0/14), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
	})
}

// ModelPickerPanel hosts a replacement or the shared built-in picker.
func ModelPickerPanel(c *ui.Context, st *ModelPickerState, o ModelPickerPanelProps) {
	eligible := o.eligibleModels()
	value := ui.NewMemo(func() ModelPickerValue {
		if o.Current != nil {
			return o.Current()
		}
		return ModelPickerValue{o.SelectedModel, o.SelectedRole, o.SelectedTeam, o.Effort, o.Speed}
	})
	initial := value.Peek()
	if renderReplacement(c, o.withValue(initial), eligible) {
		// Contributed renderers receive a snapshot of the accepted selection.
		if o.Current != nil {
			value.Get()
		}
		return
	}
	model := ui.NewMemo(func() string { return value.Get().Model })
	selectedModel := ui.NewSelector(model)
	p := theme.Of(c)
	slotCtx := ModelPickerSlotContext{
		Placement:     o.Placement,
		HasModels:     len(eligible) > 0,
		SelectedModel: initial.Model,
		Close:         o.Close,
		OpenSettings:  o.OpenSettings,
	}
	search := ui.NewSignal(st.Query)
	cursor := ui.NewSignal(st.Cursor)
	move := func(id string) { st.Cursor = id; cursor.Set(id) }
	chosen, listed := findModelOption(eligible, initial.Model)
	change := func(model, effort string, close bool) {
		if o.OnSelectModel != nil && (o.Selection == nil || o.Selection.Active()) {
			o.OnSelectModel(model, effort, close)
		}
	}
	speedToggle := func(m ModelOption) {
		if o.OnSpeedChange == nil || m.Locked || len(m.SpeedOptions) == 0 {
			return
		}
		ui.Dynamic(func() {
			current := ModelPickerValue{}
			if selectedModel.Is(m.ID) {
				current = value.Get()
			}
			o.withValue(current).speedToggle(c, m, change)
		})
	}
	choose := func(m ModelOption) {
		if m.Locked {
			if o.Hooks != nil && o.Hooks.OnLockedClick != nil {
				o.Hooks.OnLockedClick(c, m)
			}
			return
		}
		current := o.withValue(value.Peek())
		same := m.ID == current.SelectedModel
		move(m.ID)
		closeNow := len(m.Efforts) == 0 || same
		change(m.ID, current.carried(m), closeNow)
	}

	brands := collectBrandTabs(c, eligible)
	showBrandBar := len(brands) > 1 || len(o.Roles) > 0 || len(o.Teams) > 0
	if !showBrandBar {
		st.Brand = ""
	}
	if st.Expanded == nil {
		st.Expanded = map[string]bool{}
		if initial.Model != "" && listed {
			st.Expanded[CanonicalModelKey(chosen)] = true
		}
	}

	brand := ui.NewSignal(st.Brand)

	maxList := o.MaxListHeight
	if maxList <= 0 {
		maxList = modelListHeight
	}
	searched := o.AlwaysSearch || len(eligible) > modelSearchAt || len(o.Roles) > modelSearchAt || len(o.Teams) > modelSearchAt || o.OnBack != nil

	ui.Column().Key("model-select").Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Shrink(1), s.Gap(6)).Children(func() {
		if o.Hooks != nil && o.Hooks.HeaderSlot != nil {
			ui.Dynamic(func() {
				slot := slotCtx
				slot.SelectedModel = model.Get()
				o.Hooks.HeaderSlot(c, slot)
			})
		}
		if len(eligible) == 0 && len(o.Roles) == 0 && len(o.Teams) == 0 && o.Hooks != nil && o.Hooks.EmptySlot != nil {
			if o.Hooks.EmptySlot(c, slotCtx) {
				if o.Hooks.FooterSlot != nil {
					slot := slotCtx
					slot.SelectedModel = model.Get()
					o.Hooks.FooterSlot(c, slot)
				}
				return
			}
		}
		var submit func()
		var first func() ui.Element
		if searched {
			ui.Row().Key("search-row").Style(s.Width(s.Fill), s.MinWidth(0), s.Shrink(0), s.Gap(6), s.Align(s.Center)).Children(func() {
				if o.OnBack != nil {
					IconButton(c, icons.ArrowLeft, i18n.T(c, "composer_model_settings"), 28, false).Key("back").Style(s.Radius(p.RadiusLg)).OnClick(o.OnBack)
				}
				label := i18n.T(c, "search")
				input := ui.SearchField(search).Placeholder(label).OnSubmit(func() {
					if submit != nil {
						submit()
					}
				})
				input.Key("query").Label(label).Style(s.Radius(999), s.Grow(1), s.MinWidth(0)).AutoFocus()
				input.OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyDown && k.Mods == 0 && first != nil && first().Valid() {
						// This is keyboard navigation even if the search field was clicked.
						first().Focus(ui.FocusOptions{FocusVisible: true})
						return true
					}
					return false
				})
			})
		}
		// Top icon-only brand strip (no text labels, tooltip on hover, horizontal scroll on overflow).
		if showBrandBar {
			ui.Row().Key("brands").Style(s.Overflow(s.ScrollX), s.Width(s.Fill), s.MinWidth(0), s.Shrink(0), s.Gap(4), s.Padding(2, 0), s.Align(s.Center)).Scrollbars(false).Role(ui.RoleListBox).Label(i18n.T(c, "provider_type")).Children(func() {
				tile := func(id, label string, mark *ui.SVG) {
					selected := func() bool { return brand.Get() == id }
					b := ui.ButtonBase().Key("brand-" + id).Label(label).Role(ui.RoleOption).AccessSelected(selected)
					active := s.Of(s.Background(p.Selected()), s.TextColor(p.Foreground))
					b.Style(s.Size(modelBrandTile), s.Shrink(0), s.Radius(p.RadiusLg), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.TextColor(p.MutedForeground), s.Hover(s.Background(p.Hover), s.TextColor(p.Foreground)), s.When(selected, active), s.Pressed(active))
					Tooltip(c, b, label)
					b.Children(func() { ui.Icon(mark).Style(s.FontSize(16)) }).OnClick(func() {
						st.Brand = id
						move("")
						brand.Set(id)
					})
				}
				tile("", i18n.T(c, "provider_all"), icons.Grid)
				for _, bt := range brands {
					tile(bt.ID, bt.Label, bt.Mark)
				}
				if len(o.Roles) > 0 || len(o.Teams) > 0 {
					ui.Box().Key("brand-sep").Style(s.Width(1), s.Height(16), s.Margin(0, 2), s.Background(p.Border), s.Shrink(0))
					if len(o.Roles) > 0 {
						tile(ModelRailRoles, i18n.T(c, "composer_rail_bots"), icons.Bot)
					}
					if len(o.Teams) > 0 {
						tile(ModelRailTeams, i18n.T(c, "composer_rail_groups"), icons.Users)
					}
				}
			})
			ui.Divider().Key("header-sep").Style(s.Shrink(0), s.Background(p.Border))
		} else if searched {
			ui.Divider().Key("header-sep").Style(s.Shrink(0), s.Background(p.Border))
		}

		// The list, input and footer have separate lifetimes. Reconcile by
		// canonical group so a filter or disclosure preserves the other rows.
		results := ui.NewMemoFunc(func() modelResults {
			st.Query = search.Get()
			return pickerResults(o, eligible, brands, brand.Get(), strings.ToLower(strings.TrimSpace(st.Query)))
		}, func(a, b modelResults) bool { return reflect.DeepEqual(a, b) })
		rows := map[string]ui.Element{}
		first = func() ui.Element {
			if items := results.Peek().items; len(items) > 0 {
				return rows[items[0].key]
			}
			return ui.Element{}
		}
		submit = func() {
			if o.Selection != nil && !o.Selection.Active() {
				return
			}
			for _, item := range results.Peek().items {
				switch {
				case item.role != nil && o.OnSelectRole != nil:
					o.OnSelectRole(item.role.ID)
				case item.team != nil && o.OnSelectTeam != nil:
					o.OnSelectTeam(item.team.ID)
				case len(item.group.Entries) > 0:
					choose(item.group.Entries[0])
				default:
					continue
				}
				return
			}
		}
		bind := func(key string, row ui.Element) {
			rows[key] = row
			ui.OnCleanup(func() {
				if rows[key] == row {
					delete(rows, key)
				}
			})
		}
		bindModel := func(id string, row ui.Element) {
			if id == "" {
				bind("none", row)
			} else {
				bind("model-"+id, row)
			}
			row.OnFocus(func(focused bool) {
				if focused && row.FocusVisible() {
					move(id)
				}
			})
		}
		// Only show the trailing provider pill on single-channel rows when
		// models come from more than one distinct provider (avoids repeating
		// the exact same provider name on every row in single-provider setups).
		seenProviders := map[string]struct{}{}
		for _, m := range o.Models {
			if prov := strings.TrimSpace(m.Provider); prov != "" {
				seenProviders[prov] = struct{}{}
				if len(seenProviders) > 1 {
					break
				}
			}
		}
		showProviderPill := len(seenProviders) > 1

		list := ui.ScrollView().Key("models").Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Shrink(1), s.MaxHeight(maxList), s.Gap(2)).Role(ui.RoleListBox).Label(o.Label).FocusGroup(ui.Vertical)
		list.Children(func() {
			ui.Show(func() bool { return len(results.Get().items) == 0 }, func() {
				ui.Text(func() string { return i18n.T(c, "composer_model_empty") }).Style(s.FontSize(RowFont), s.LineHeight(20.0/14), s.Padding(6, 8), s.TextColor(p.MutedForeground))
			})
			ui.For(func() []pickerItem { return results.Get().items }, func(item pickerItem) string { return item.key }, func(item pickerItem) {
				if r := item.role; r != nil {
					selected := func() bool { return r.ID == value.Get().Role }
					row := ui.ButtonBase().Key("role-"+r.ID).Label(r.Name).Role(ui.RoleOption).AccessSelected(selected).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(modelRowHeight), s.Shrink(0), s.PaddingX(8), s.Gap(8), s.Radius(p.RadiusLg), s.Align(s.Center), s.Cursor(s.CursorPointer), s.TextColor(p.Foreground))
					modelRecipientLook(row, p, selected)
					row.Children(func() {
						ui.Dynamic(func() { RoleAvatar(c, r.ID, r.Avatar, 18) })
						ui.Text(r.Name).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						if r.Summary != "" {
							mName, mEffort := splitSummaryInline(r.Summary)
							ui.Row().Key("sum").Style(s.Align(s.Center), s.Gap(4), s.MaxWidth(140), s.Shrink(0)).Children(func() {
								ui.Text(mName).Key("n").Style(s.FontSize(CaptionFont), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0), s.TextColor(p.PopoverForeground.Alpha(0.85)))
								if mEffort != "" {
									ui.Text(mEffort).Key("e").Style(s.FontSize(CaptionFont), s.SingleLine(true), s.Shrink(0), s.TextColor(p.MutedForeground))
								}
							})
						}
					}).OnClick(func() {
						if o.OnSelectRole != nil && (o.Selection == nil || o.Selection.Active()) {
							o.OnSelectRole(r.ID)
						}
					})

					bind(item.key, row)
					return
				}
				if tm := item.team; tm != nil {
					selected := func() bool { return tm.ID == value.Get().Team }
					row := ui.ButtonBase().Key("team-"+tm.ID).Label(tm.Name).Role(ui.RoleOption).AccessSelected(selected).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(modelRowHeight), s.Shrink(0), s.PaddingX(8), s.Gap(8), s.Radius(p.RadiusLg), s.Align(s.Center), s.Cursor(s.CursorPointer), s.TextColor(p.Foreground))
					modelRecipientLook(row, p, selected)
					row.Children(func() {
						ui.Dynamic(func() { SquadAvatar(c, tm.ID, tm.Members, 18) })
						ui.Text(tm.Name).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						if tm.Summary != "" {
							ui.Text(tm.Summary).Style(s.FontSize(CaptionFont), s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(110), s.Shrink(0), s.TextColor(p.MutedForeground))
						}
					}).OnClick(func() {
						if o.OnSelectTeam != nil && (o.Selection == nil || o.Selection.Active()) {
							o.OnSelectTeam(tm.ID)
						}
					})

					bind(item.key, row)
					return
				}
				if item.key == "none" {
					row := modelRow(p, "none", o.None, func() bool { v := value.Get(); return v.Model == "" && v.Role == "" && v.Team == "" }, nil).OnClick(func() {
						move("")
						change("", "", true)
					})

					bindModel("", row)
					return
				}
				group := item.group
				if item.inset > 0 {
					ui.Row().Key("sec-"+group.Brand).Style(s.Width(s.Fill), s.Padding(item.inset, 8, 2, 8), s.Align(s.Center)).Children(func() {
						ui.Text(func() string {
							if item.heading == "" {
								return i18n.T(c, "provider_other")
							}
							return item.heading
						}).Style(s.FontSize(RowFont), s.SingleLine(true), s.TextColor(p.MutedForeground))
					})
				}
				if len(group.Entries) == 1 {
					m := group.Entries[0]
					selected := func() bool { return selectedModel.Is(m.ID) }
					row := ui.ButtonBase().Key("model-"+m.ID).Label(group.Name).Role(ui.RoleOption).AccessSelected(selected).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(modelRowHeight), s.Shrink(0), s.PaddingX(8), s.Gap(8), s.Radius(p.RadiusLg), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer), s.TextColor(p.PopoverForeground))
					modelOptionLook(row, p, selected)
					row.Children(func() {
						modelMark(p, m, 15, p.MutedForeground)
						ui.Text(group.Name).Style(s.FontSize(RowFont), s.LineHeight(20.0/14), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						if m.Locked {
							ui.Icon(icons.Shield).Style(s.FontSize(12), s.Shrink(0), s.TextColor(p.MutedForeground))
						}
						if showProviderPill && m.Provider != "" {
							Badge(c, m.Provider, Neutral).Style(s.Ellipsis("…"), s.MaxWidth(128), s.Shrink(0))
						}
						speedToggle(m)
						if m.Badge != "" {
							ui.Dynamic(func() { modelBadge(c, m) })
						}
					}).OnClick(func() { choose(m) })

					bindModel(m.ID, row)
					return
				}
				// Each disclosure owns just its channel rows.
				expanded := ui.NewSignal(item.filtered || st.Expanded[group.Key])
				ui.Dynamic(func() {
					open := expanded.Get()
					activeEntry := ui.NewMemo(func() int {
						for i, m := range group.Entries {
							if selectedModel.Is(m.ID) {
								return i
							}
						}
						return -1
					})
					hdr := ui.ButtonBase().Key("group-"+group.Key).Role(ui.RoleDisclosure).Label(group.Name).Expanded(open).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(modelRowHeight), s.Shrink(0), s.PaddingX(8), s.Gap(8), s.Radius(p.RadiusLg), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer), s.TextColor(p.PopoverForeground))
					hdr.Style(s.Hover(s.Background(p.Hover)), s.When(func() bool { return !open && activeEntry.Get() >= 0 }, s.Background(modelSelectedBg(p)), s.Hover(s.Background(modelSelectedBg(p)))))
					hdr.Children(func() {
						modelMark(p, group.Entries[0], 15, p.MutedForeground)
						ui.Text(group.Name).Style(s.FontSize(RowFont), s.LineHeight(20.0/14), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						if !open {
							ui.Dynamic(func() {
								if i := activeEntry.Get(); i >= 0 && group.Entries[i].Provider != "" {
									Tag(c, group.Entries[i].Provider).Style(s.Ellipsis("…"), s.MaxWidth(104), s.Shrink(0))
								}
							})
						}
						chevron := icons.ChevronRight
						if open {
							chevron = icons.ChevronDown
						}
						ui.Icon(chevron).Style(s.FontSize(12), s.Shrink(0), s.TextColor(p.MutedForeground))
					})
					if !item.filtered {
						hdr.OnClick(func() {
							st.Expanded[group.Key] = !open
							expanded.Set(!open)
							if !open {
								move(group.Entries[max(activeEntry.Peek(), 0)].ID)
							}
						})
					}

					bind(item.key, hdr)
					if !open {
						return
					}
					for _, entry := range group.Entries {
						m := entry
						selected := func() bool { return selectedModel.Is(m.ID) }
						chLabel := m.Provider
						if chLabel == "" {
							chLabel = m.Name
						}
						sub := ui.ButtonBase().Key("model-"+m.ID).Label(chLabel).Role(ui.RoleOption).AccessSelected(selected).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(modelSubHeight), s.Shrink(0), s.PaddingX(8), s.Gap(8), s.Radius(p.RadiusLg), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer))
						selectedStyle := s.Of(s.Background(modelSelectedBg(p)), s.TextColor(p.Foreground))
						sub.Style(s.TextColor(p.MutedForeground), s.Hover(s.Background(modelHoverBg(p)), s.TextColor(p.PopoverForeground)), s.Pressed(selectedStyle), s.When(selected, selectedStyle, s.Hover(selectedStyle)))
						sub.Children(func() {
							ui.Row().Key("dot-slot").Style(s.Size(15, 15), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Box().Key("dot").Style(s.Size(6, 6), s.Radius(3), s.Background(p.Border), s.When(selected, s.Background(p.Primary)))
							})
							ui.Text(chLabel).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
							if m.Locked {
								ui.Icon(icons.Shield).Style(s.FontSize(12), s.Shrink(0), s.TextColor(p.MutedForeground))
							}
							if m.ProviderTag != "" {
								ui.Text(m.ProviderTag).Style(s.FontSize(BadgeFont), s.SingleLine(true), s.Shrink(0), s.Padding(0, 6), s.Radius(999), s.Background(p.Foreground.Alpha(0.06)), s.TextColor(p.MutedForeground))
							}
							speedToggle(m)
							if m.Badge != "" {
								ui.Dynamic(func() { modelBadge(c, m) })
							}
						}).OnClick(func() { choose(m) })

						bindModel(m.ID, sub)
					}
				})
			})
		})
		if st.Enter {
			key := "model-" + initial.Model
			if initial.Model == "" {
				key = "none"
			}
			if row, ok := rows[key]; ok {
				row.ScrollIntoView(ui.ScrollIntoViewOptions{})
				if !searched {
					row.AutoFocus()
				}
			} else if !searched && first().Valid() {
				first().AutoFocus()
			}
			st.Enter = false
		}
		ui.Dynamic(func() {
			cursor.Get()
			currentValue := value.Get()
			// Bottom fixed reasoning effort segmented bar (hidden on Bots/Teams or non-reasoning models).
			renderFooter := func() {
				if o.Hooks != nil && o.Hooks.FooterSlot != nil {
					ui.Divider().Key("hooks-footer-sep").Style(s.Shrink(0), s.Background(p.Border))
					slot := slotCtx
					slot.SelectedModel = model.Get()
					o.Hooks.FooterSlot(c, slot)
				}
			}
			shown := results.Get().shown
			if brand.Get() == ModelRailRoles || brand.Get() == ModelRailTeams {
				renderFooter()
				return
			}
			var effModel ModelOption
			var hasEffModel bool
			if st.Cursor != "" {
				if m, ok := findModelOption(shown, st.Cursor); ok {
					effModel, hasEffModel = m, true
				}
			}
			if !hasEffModel && currentValue.Model != "" {
				if m, ok := findModelOption(shown, currentValue.Model); ok {
					effModel, hasEffModel = m, true
				}
			}
			if st.Cursor == "" && rows["none"] != (ui.Element{}) && rows["none"].Focused() {
				hasEffModel = false
			}
			if !hasEffModel || effModel.Locked || len(effModel.Efforts) == 0 {
				renderFooter()
				return
			}
			current := o.withValue(currentValue).carried(effModel)
			levels := effModel.Efforts
			if o.AutoEffort != "" {
				levels = append([]string{""}, levels...)
			}
			labels := make([]string, len(levels))
			selectedIdx := 0
			for i, lv := range levels {
				if lv == "" {
					labels[i] = o.AutoEffort
				} else {
					labels[i] = lv
				}
				if lv == current {
					selectedIdx = i
				}
			}
			ui.Divider().Key("effort-sep").Style(s.Shrink(0), s.Background(p.Border))
			ui.Row().Key("effort-bar").Style(s.Width(s.Fill), s.MinWidth(0), s.Shrink(0), s.Padding(4, 2, 0, 2), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(i18n.T(c, "model_effort")).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(0), s.TextColor(p.MutedForeground))
				selected := ui.NewSignal(selectedIdx)
				ui.Row().Key("efforts-scroll").Style(s.Overflow(s.ScrollX), s.MinWidth(0), s.Shrink(1)).Scrollbars(false).Children(func() {
					Segmented(c, "efforts", selected, labels, SegmentedProps{}).Label(i18n.T(c, "composer_effort")).Style(s.Shrink(0)).OnChange(func() {
						if idx := selected.Peek(); idx != selectedIdx && idx >= 0 && idx < len(levels) {
							change(effModel.ID, levels[idx], true)
						}
					})
				})
			})
			renderFooter()
		})
	})
}

func modelRecipientLook(row ui.Element, p *theme.Palette, selected func() bool) {
	row.Style(s.Hover(s.Background(modelHoverBg(p))), s.Pressed(s.Background(p.Active)), s.When(selected, s.Background(modelSelectedBg(p)), s.Hover(s.Background(modelSelectedBg(p)))))
}
