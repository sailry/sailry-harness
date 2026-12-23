package composer

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The model chip and its controls: the chip names the provider, the model,
// its effort and its features, or the team; its popover holds the team row,
// the features, the effort and its track, and pages for the model picker and
// the team list.

// Chip widths.
const (
	chipWidth   = 260
	narrowChip  = 140
	panelWidth  = 296
	panelHeight = 320
	member      = 24
)

// The unified compact Scheme 1 picker width matches kit.ModelSelect.
const (
	pickerWidth   = 368
	pickerHeight  = 420
	pickerReserve = 200
	// windowInset is how far a popover stays from the window's sides.
	windowInset = 8
)

// layer is the page the model popover shows.
type layer int

const (
	layerMain layer = iota
	layerModels
)

const (
	railBots  = kit.ModelRailRoles
	railTeams = kit.ModelRailTeams
)

func (s *State) activeRole(ctx *Context) *Role {
	if ctx.DiscussionOnly {
		return nil
	}
	id := s.Role
	if ctx.FixedRecipient.Role != "" {
		id = ctx.FixedRecipient.Role
	}
	if id == "" {
		return nil
	}
	for i := range ctx.Roles {
		if ctx.Roles[i].ID == id {
			return &ctx.Roles[i]
		}
	}
	return nil
}

// team returns the team the draft runs as, nil for the model or a Role alone.
func (s *State) team(ctx *Context) *Team {
	if ctx.DiscussionOnly || ctx.FixedRecipient.Role != "" {
		return nil
	}
	if s.Role != "" && ctx.FixedRecipient.Team == "" {
		return nil
	}
	if fixed := ctx.FixedRecipient.Team; fixed != "" && fixed != s.Team {
		return nil
	}
	for i := range ctx.Teams {
		if ctx.Teams[i].ID == s.Team {
			return &ctx.Teams[i]
		}
	}
	return nil
}

// Badge is a provider's initials: the first letter of each word, of camel-
// case humps too, up to three; a single word gives its first two letters; CJK
// names keep two characters.
func Badge(name string) string {
	var words [][]rune
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, cur)
			cur = nil
		}
	}
	rs := []rune(name)
	for i, r := range rs {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && i > 0 && unicode.IsLower(rs[i-1]):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	switch len(words) {
	case 0:
		return ""
	case 1:
		w := words[0]
		return strings.ToUpper(string(w[:min(2, len(w))]))
	}
	var b []rune
	for _, w := range words[:min(3, len(words))] {
		b = append(b, unicode.ToUpper(w[0]))
	}
	return string(b)
}

func (s *State) initProfileModelPicker(selected Model) {
	expanded := map[string]bool{}
	if selected.ID != "" {
		expanded[kit.CanonicalModelKey(kit.ModelOption{
			ID:          selected.ID,
			Name:        selected.Name,
			CanonicalID: selected.CanonicalID,
		})] = true
	}
	s.modelPickerState = kit.ModelPickerState{
		Expanded: expanded,
		Cursor:   selected.ID,
		Enter:    true,
	}
}

func profileModelOptions(models []Model) []kit.ModelOption {
	options := make([]kit.ModelOption, 0, len(models))
	for _, m := range models {
		options = append(options, kit.ModelOption{
			ID:            m.ID,
			Name:          m.Name,
			CanonicalID:   m.CanonicalID,
			CanonicalName: m.Name,
			Provider:      m.Provider,
			ProviderTag:   m.ProviderTag,
			Brand:         m.Family,
			ReleaseDate:   m.ReleaseDate,
			Badge:         m.Badge,
			BadgeTooltip:  m.BadgeTooltip, BadgeTooltipLocales: m.BadgeTooltipLocales,
			Locked:        m.Locked,
			Priority:      m.Priority,
			ManagedSource: m.ManagedSource,
		})
	}
	return options
}

func (s *State) pickerOptions(ctx *Context, models []Model) []kit.ModelOption {
	options := profileModelOptions(models)
	for i, m := range models {
		if !s.nativeLongTask(ctx, m) {
			options[i].Efforts = efforts(m)
			options[i].DefaultEffort = m.DefaultEffort
		}
	}
	return options
}

// Keep a press on the model hint through ordinary feed updates. The action
// belongs to the current context, even if only its callback has changed.
type modelHintState struct {
	active, empty, action, settings, emptyHook, team bool
	profile                                          ProfileModelStatus
	text, label                                      string
}

func (ctx *Context) modelHintState() modelHintState {
	h := modelHintState{empty: len(ctx.Models) == 0}
	if ctx.inlineModelHint() {
		h.active = true
		h.text, h.label, h.action = ctx.Notice.Text, ctx.Notice.ActionLabel, ctx.Notice.OnAction != nil
	}
	if h.empty {
		h.settings = ctx.SelectModel != nil
		h.emptyHook = ctx.ModelPickerHooks != nil && ctx.ModelPickerHooks.OnEmptyClick != nil
		h.profile = ctx.ProfileModels
	}
	return h
}

func (ctx *Context) currentModelHint() TrayNotice {
	h := *ctx.Notice
	if h.OnAction != nil {
		h.OnAction = func() {
			if ctx.inlineModelHint() && ctx.Notice.OnAction != nil {
				ctx.Notice.OnAction()
			}
		}
	}
	return h
}

func (ctx *Context) modelSettingsAction() func() {
	if ctx.SelectModel == nil {
		return nil
	}
	return func() {
		if ctx.SelectModel != nil {
			ctx.SelectModel()
		}
	}
}

func (s *State) mountHiddenModelHint(c *ui.Context, ctx *Context) {
	type trigger struct {
		hint             modelHintState
		narrow, readonly bool
	}
	key := ui.NewMemo(func() trigger {
		s.observe(ToolbarPart)
		s.observe(NoticePart)
		if !ctx.inlineModelHint() {
			return trigger{}
		}
		return trigger{ctx.modelHintState(), s.width > 0 && s.width < compactWidth, ctx.Readonly}
	})
	ui.Dynamic(func() {
		if v := key.Get(); v.hint.active {
			s.modelHintButton(c, ctx, ctx.currentModelHint(), v.narrow)
		}
	})
}

// Keep the search editor and selection ticket on ordinary feed updates.
func (s *State) mountProfileMenu(c *ui.Context, ctx *Context) {
	type trigger struct {
		id, name                            string
		inline, compact, readonly, settings bool
		hooks                               *kit.ModelPickerHooks
		hint                                modelHintState
	}
	key := ui.NewMemo(func() trigger {
		s.observe(ToolbarPart)
		s.observe(NoticePart)
		m := s.Chosen(ctx.Models)
		inline := ctx.ToolbarSlot != nil || ctx.ToolbarCompactSlot != nil
		k := trigger{id: m.ID, name: m.Name, inline: inline, compact: inline && s.inlineToolbarCompact(), readonly: ctx.Readonly, hooks: ctx.ModelPickerHooks, settings: ctx.SelectModel != nil}
		if m.ID == "" || ctx.inlineModelHint() {
			k.hint = ctx.modelHintState()
		}
		return k
	})
	ui.Dynamic(func() { key.Get(); s.profileModelMenu(c, ctx) })
}

// profileModelMenu selects a single model for a mounted composer.
func (s *State) profileModelMenu(c *ui.Context, ctx *Context) {
	selected := s.Chosen(ctx.Models)
	inline := ctx.ToolbarSlot != nil || ctx.ToolbarCompactSlot != nil
	if selected.ID == "" {
		s.picker = false
		if ctx.inlineModelHint() && ctx.Notice.OnAction != nil {
			s.modelHintButton(c, ctx, ctx.currentModelHint(), inline && s.inlineToolbarCompact())
			return
		}
		profileModelPlaceholder(c, ctx, inline)
		return
	}
	if ctx.Readonly {
		s.picker = false
	}
	compact := inline && s.inlineToolbarCompact()
	open := ui.NewSignal(s.picker)
	var b ui.Element
	if ctx.inlineModelHint() {
		hint := ctx.currentModelHint()
		if hint.OnAction == nil {
			hint.OnAction = s.OpenModelPicker
		}
		b = s.modelHintButton(c, ctx, hint, compact)
	} else {
		b = ui.ButtonBase().Key("profile-model").Disabled(ctx.Readonly)
		if compact {
			kit.IconLook(c, b, icons.Bot, selected.Name, "", 32, false).Style(style.Radius(16))
		} else {
			maxWidth := float32(chipWidth)
			if inline {
				maxWidth = 144
			}
			kit.Subtle(c, b, kit.SubtleProps{
				Text:     selected.Name,
				Icon:     icons.Bot,
				Color:    theme.Of(c).Foreground,
				MaxWidth: maxWidth,
			})
		}
		b.OnClick(func() {
			if !ctx.Readonly {
				open.Set(!open.Peek())
			}
		})
	}
	b.HasPopup(ui.PopupListBox).Style(style.When(open, style.Background(theme.Of(c).Active)))
	ui.Watch(func() uint64 { return s.observe(ToolbarPart) }, func(_, _ uint64) {
		if ctx.Readonly || ctx.HideModelPicker {
			s.picker = false
		}
		open.Set(s.picker)
	})
	ui.Watch(open.Get, func(show, _ bool) { s.picker = show })
	window := c.Size()
	kit.Popover(c, b, open, func(panel ui.Element) {
		s.initProfileModelPicker(selected)
		selection := s.trackModelSelection(c, ctx, b.Bounds())
		kit.Snapped(panel.Style(style.Padding(8), style.Width(func() float32 { return min(pickerWidth, max(0, window.Get().Width-2*windowInset)) })))
		wh := window.Peek().Height
		maxList := min(float32(300), max(120, wh-220))
		options := ui.NewMemoFunc(func() []kit.ModelOption {
			s.observe(ToolbarPart)
			models := profileModelOptions(ctx.Models)
			for i := range models {
				models[i].BadgeTooltipLocales = maps.Clone(models[i].BadgeTooltipLocales)
			}
			return models
		}, func(a, b []kit.ModelOption) bool { return reflect.DeepEqual(a, b) })
		ui.Dynamic(func() {
			kit.ModelPickerPanel(c, &s.modelPickerState, kit.ModelPickerPanelProps{
				Selection:     selection,
				Label:         i18n.T(c, "composer_model_settings"),
				Models:        options.Get(),
				SelectedModel: selected.ID,
				MaxListHeight: maxList,
				Hooks:         ctx.ModelPickerHooks,
				Placement:     "composer",
				Close:         func() { open.Set(false) },
				OpenSettings:  ctx.modelSettingsAction(),
				OnSelectModel: func(id, _ string, close bool) {
					if slices.ContainsFunc(ctx.Models, func(m Model) bool { return m.ID == id }) {
						if id != s.Model && ctx.PreconnectModel != nil {
							ctx.PreconnectModel(id)
						}
						s.Model, s.Effort, s.Features = id, 0, nil
					}
					if close {
						if selection != nil {
							selection.Complete(kit.ModelSelectionResult{Model: id})
						}
						s.picker = false
						open.Set(false)
					}
					s.Refresh(ToolbarPart)
				},
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 8})
}

func (ctx *Context) noModelText(c *ui.Context) string {
	if ctx.SelectModel == nil {
		return i18n.T(c, "composer_no_model")
	}
	return i18n.T(c, "composer_notice_no_model")
}

// EmptyModelHint offers provider setup only when the desktop registered it.
// An account hook can still handle an empty catalog on its own.
func (ctx *Context) EmptyModelHint(c *ui.Context) TrayNotice {
	hint := TrayNotice{Text: ctx.noModelText(c), Warning: true, ModelHint: true}
	if ctx.SelectModel != nil {
		hint.ActionLabel, hint.OnAction = i18n.T(c, "composer_manage_models"), ctx.modelSettingsAction()
	}
	if hooks := ctx.ModelPickerHooks; hooks != nil && hooks.OnEmptyClick != nil {
		if ctx.SelectModel == nil {
			hint.ActionLabel = i18n.T(c, "composer_no_model")
		}
		hint.OnAction = func() {
			if h := ctx.ModelPickerHooks; h != nil && h.OnEmptyClick != nil && h.OnEmptyClick(c) {
				return
			}
			if ctx.SelectModel != nil {
				ctx.SelectModel()
			}
		}
	}
	return hint
}

func profileModelPlaceholder(c *ui.Context, ctx *Context, inline bool) {
	key := "unavailable"
	switch ctx.ProfileModels {
	case ProfileModelsConnecting:
		key = "connection_connecting"
	case ProfileModelsLoading:
		key = "composer_models_loading"
	case ProfileModelsEmpty:
		key = "composer_no_model"
		if hint := ctx.EmptyModelHint(c); hint.OnAction != nil {
			label := i18n.T(c, key)
			button := kit.Ghost(c, label, false).Key("no-model").Style(style.Height(32), style.PaddingX(8), style.Radius(16))
			if inline {
				button.Style(style.MaxWidth(96), style.MinWidth(0), style.Shrink(1))
			}
			if ctx.SelectModel != nil {
				kit.Tooltip(c, button, hint.ActionLabel)
			}
			button.Style(style.Gap(6)).Children(func() { modelHintLabel(c, label) }).OnClick(hint.OnAction)
			return
		}
	}
	notice := ui.Text(i18n.T(c, key)).Key("no-model").Style(style.FontSize(kit.CaptionFont), style.TextColor(theme.Of(c).MutedForeground))
	if inline {
		notice.Style(style.SingleLine(true), style.MaxWidth(96))
	}
}

// A missing provider, model or recipient selection shares one toolbar
// affordance. The tooltip carries the specific reason for the blocked send.
func (s *State) modelHintButton(c *ui.Context, ctx *Context, hint TrayNotice, narrow bool) ui.Element {
	p := theme.Of(c)
	if len(ctx.Models) == 0 && hint.OnAction == nil && hint.ActionLabel == "" {
		return ui.Text(hint.Text).Key("no-model").Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
	}
	if hint.ActionLabel == "" {
		hint.ActionLabel = i18n.T(c, "composer_select_model")
	}
	chip := kit.GhostLook(c, ui.ButtonBase().Key("model").Disabled(ctx.Readonly || hint.OnAction == nil), s.picker).Label(hint.ActionLabel).Style(style.Height(32), style.Radius(16))
	if hint.OnAction != nil {
		chip.OnClick(hint.OnAction)
	}
	kit.Tooltip(c, chip, hint.Text)
	if narrow {
		return chip.Style(style.Width(32), style.Align(style.Center), style.Justify(style.Center), style.Shrink(0)).Children(func() {
			ui.Icon(icons.Cpu).Style(style.FontSize(16), style.Shrink(0), style.TextColor(p.MutedForeground))
			ui.Box().Key("model-warning").Style(style.Position(style.Absolute), style.Top(3), style.Right(3), style.Size(6, 6), style.Radius(3), style.Background(p.Warning)).PassThrough(true)
		})
	}
	return chip.Style(style.PaddingX(10), style.Gap(6), style.MaxWidth(chipWidth), style.MinWidth(0), style.Shrink(1)).Children(func() {
		modelHintLabel(c, hint.ActionLabel)
	})
}

func modelHintLabel(c *ui.Context, label string) {
	p := theme.Of(c)
	ui.Box().Style(style.Size(6, 6), style.Radius(3), style.Background(p.Warning), style.Shrink(0))
	ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground), style.Shrink(1), style.MinWidth(0))
}

func snapshotPickerModel(m Model) Model {
	m.Efforts = slices.Clone(m.Efforts)
	m.BadgeTooltipLocales = maps.Clone(m.BadgeTooltipLocales)
	m.Features = slices.Clone(m.Features)
	for i, f := range m.Features {
		m.Features[i].Options = slices.Clone(f.Options)
	}
	return m
}

func snapshotPickerTeam(t Team) Team {
	t.Members = slices.Clone(t.Members)
	if t.AvatarRole != nil {
		t.AvatarRole = new(*t.AvatarRole)
	}
	return t
}

// A mounted host owns the renderer. Keep its trigger while its inputs
// match, and subscribe to the full catalog only inside the controls.
func (s *State) mountModelControl(c *ui.Context, ctx *Context, actions Actions) {
	type trigger struct {
		name, draft, role, team            string
		fixed                              FixedRecipient
		discussion                         bool
		compact, open, models, emptyAction bool
		width                              float32
		hooks                              *kit.ModelPickerHooks
		hint, action, warning              bool
		text, label                        string
	}
	key := ui.NewMemo(func() trigger {
		s.observe(ToolbarPart)
		s.observe(RunPart)
		s.observe(NoticePart)
		s.observe(DraftPart)
		v := trigger{
			draft: s.Draft, compact: s.inlineToolbarCompact(), open: s.picker, width: s.popoverWidth(c, 12), hooks: ctx.ModelPickerHooks,
			role: s.Role, team: s.Team, fixed: ctx.FixedRecipient, discussion: ctx.DiscussionOnly,
		}
		if h := ctx.ModelControlHint; h != nil {
			v.hint, v.text, v.label, v.warning, v.action = true, h.Text, h.ActionLabel, h.Warning, h.OnAction != nil
		}
		if !ctx.HideModelPicker {
			v.models = len(ctx.Models) > 0
			if v.models {
				v.name = s.Chosen(ctx.Models).Name
				if t := s.team(ctx); t != nil {
					v.name = t.Name
				} else if r := s.activeRole(ctx); r != nil {
					v.name = r.Name
				}
			} else {
				v.emptyAction = ctx.SelectModel != nil || ctx.ModelPickerHooks != nil && ctx.ModelPickerHooks.OnEmptyClick != nil
			}
		}
		return v
	})
	ui.Dynamic(func() {
		v := key.Get()
		var render func(*ui.Context)
		switch {
		case v.models:
			render = func(c *ui.Context) { s.controls(c, ctx, actions) }
		case v.emptyAction:
			render = func(c *ui.Context) {
				kit.Secondary(c, i18n.T(c, "composer_select_model")).Style(style.Width(style.Fill)).OnClick(func() {
					s.picker = false
					if ctx.ModelPickerHooks != nil && ctx.ModelPickerHooks.OnEmptyClick != nil && ctx.ModelPickerHooks.OnEmptyClick(c) {
						return
					}
					if ctx.SelectModel != nil {
						ctx.SelectModel()
					}
				})
			}
		}
		var hint *TrayNotice
		if v.hint {
			hint = &TrayNotice{Text: v.text, ActionLabel: v.label, ModelHint: true, Warning: v.warning}
			if v.action {
				hint.OnAction = func() {
					if h := ctx.ModelControlHint; h != nil && h.OnAction != nil {
						h.OnAction()
					}
				}
			}
		}
		s.trackModelSelection(c, ctx, ui.Rect{})
		ctx.ModelControl(c, v.name, v.draft, v.compact, &s.picker, v.width, hint, render)
		if !s.picker {
			s.layer = layerMain
		}
	})
}

// A toolbar notification during a press must not dispose the anchor or the
// popover. The open panel owns its draft choice until it closes.
func (s *State) mountModelChip(c *ui.Context, ctx *Context, actions Actions) {
	type trigger struct {
		open, narrow, readonly, discussion, persistent bool
		fixed                                          FixedRecipient
		model                                          Model
		effort                                         float64
		features                                       map[string]string
		team                                           *Team
		role                                           *Role
		hooks                                          *kit.ModelPickerHooks
		hint                                           modelHintState
	}
	key := ui.NewMemoFunc(func() trigger {
		s.observe(ToolbarPart)
		s.observe(NoticePart)
		s.observe(RunPart)
		k := trigger{open: s.picker, narrow: s.width > 0 && s.width < compactWidth, readonly: ctx.Readonly, discussion: ctx.DiscussionOnly, fixed: ctx.FixedRecipient, hooks: ctx.ModelPickerHooks}
		if len(ctx.Models) == 0 || ctx.inlineModelHint() {
			k.hint = ctx.modelHintState()
			k.hint.team = !k.hint.empty && ctx.FixedRecipient == (FixedRecipient{}) && s.team(ctx) != nil
			return k
		}
		if !s.picker {
			if team := s.team(ctx); team != nil {
				k.team = new(snapshotPickerTeam(*team))
			}
			if role := s.activeRole(ctx); role != nil {
				k.role = new(*role)
			}
			var choice *MemberModel
			if ctx.FixedRecipient.Role != "" && !ctx.DiscussionOnly {
				choice = s.controlMember(ctx)
			}
			k.model = snapshotPickerModel(s.controlModel(controlModels(ctx, choice), choice))
			k.persistent = s.nativeLongTask(ctx, k.model)
			k.effort = *s.controlEffort(choice)
			k.features = maps.Clone(s.controlFeatures(choice))
		}
		return k
	}, func(a, b trigger) bool { return reflect.DeepEqual(a, b) })
	ui.Dynamic(func() { key.Get(); s.modelChip(c, ctx, actions) })
}

// Keep the native picker through unrelated publications, but never keep
// offering a model, member or permission that has been withdrawn.
func (s *State) observeModelCatalog(ctx *Context) func() {
	// Custom renderers receive a value snapshot and callbacks bound to that
	// choice. The native list observes selection inside the mounted panel.
	type customChoice struct {
		model, speed, role, team string
		effort                   float64
		single, child, hidden    bool
	}
	type inventory struct {
		models, members               []Model
		roles                         []Role
		teams                         []Team
		persistent, persistentNoTools bool
		settings, editRole, editTeam  bool
		saveRole, saveTeam            bool
		custom                        *customChoice
		owner                         *MemberModel
	}
	var last inventory
	var generation uint64
	revision := ui.NewMemo(func() uint64 {
		s.observe(ToolbarPart)
		s.observe(RunPart)
		s.observe(PickerCatalogPart)
		next := inventory{models: ctx.Models, members: ctx.MemberModels, roles: ctx.Roles, teams: ctx.Teams,
			settings: ctx.SelectModel != nil, editRole: ctx.EditRole != nil, editTeam: ctx.EditTeam != nil,
			saveRole: ctx.SaveRoleModel != nil, saveTeam: ctx.SaveTeamMemberModel != nil,
		}
		// Run changes affect this menu only when a model's effort
		// controls switch to or from persistent mode.
		if ctx.ActiveLongTask || ctx.longTaskEnabled() {
			for _, models := range [][]Model{next.models, next.members} {
				for _, m := range models {
					if s.nativeLongTask(ctx, m) {
						if m.NoTools {
							next.persistentNoTools = true
						} else {
							next.persistent = true
						}
					}
				}
			}
		}
		if ctx.ModelPicker != nil {
			next.custom = &customChoice{
				model: s.Model, effort: s.Effort, speed: s.Features["speed"], role: s.Role, team: s.Team,
				single: ctx.SingleModel, child: ctx.Child, hidden: ctx.HideModelPicker,
			}
		}
		if ctx.FixedRecipient.Role != "" {
			next.owner = s.MemberModels[ctx.FixedRecipient.Role]
		}
		if generation != 0 && last.owner == next.owner && reflect.DeepEqual(last, next) {
			return generation
		}
		// Hosts can edit catalogs in place. Copy only on an actual change.
		last = next
		last.models, last.members = slices.Clone(next.models), slices.Clone(next.members)
		for _, models := range [][]Model{last.models, last.members} {
			for i, m := range models {
				models[i] = snapshotPickerModel(m)
			}
		}
		last.roles = slices.Clone(next.roles)
		last.teams = slices.Clone(next.teams)
		for i, t := range last.teams {
			last.teams[i] = snapshotPickerTeam(t)
		}
		generation++
		return generation
	})
	return func() { revision.Get() }
}

// modelChip opens the full model controls above it, right-aligned.
func (s *State) modelChip(c *ui.Context, ctx *Context, actions Actions) {
	p := theme.Of(c)
	narrow := s.width > 0 && s.width < compactWidth
	width := float32(chipWidth)
	if len(ctx.Models) == 0 || ctx.inlineModelHint() {
		var hint TrayNotice
		if ctx.inlineModelHint() {
			hint = ctx.currentModelHint()
		} else {
			hint = ctx.EmptyModelHint(c)
			if hint.OnAction == nil {
				return
			}
			hint.ActionLabel = i18n.T(c, "composer_select_model")
		}
		if len(ctx.Models) > 0 {
			switch {
			case ctx.FixedRecipient == (FixedRecipient{}) && s.team(ctx) != nil:
				// Keep both the group editor and execution switch reachable when
				// the lead's missing model replaces the normal group chip.
				hint.OnAction = func() { s.picker, s.layer = true, layerMain; s.Refresh(ToolbarPart) }
			case hint.OnAction == nil:
				hint.OnAction = s.OpenModelList
			}
		}
		chip := s.modelHintButton(c, ctx, hint, narrow)
		if len(ctx.Models) > 0 {
			s.modelPopover(c, chip, ctx, actions)
		}
		return
	}
	team := s.team(ctx)
	var unscopedRole *Role
	if ctx.FixedRecipient.Role == "" {
		unscopedRole = s.activeRole(ctx)
	}
	var (
		m          Model
		effort     string
		fast       []featureBadge
		other      []featureBadge
		label      string
		narrowHint string
	)
	switch {
	case unscopedRole != nil && team == nil:
		label = i18n.T(c, "composer_model_settings") + ": " + unscopedRole.Name
		narrowHint = unscopedRole.Name
	case team != nil:
		label = i18n.T(c, "composer_model_settings") + ": " + team.Name
		narrowHint = team.Name
	default:
		selected := s.Features
		m = s.Chosen(ctx.Models)
		var choice *MemberModel
		if role := ctx.FixedRecipient.Role; role != "" && !ctx.DiscussionOnly {
			choice = s.controlMember(ctx)
			if choice == nil {
				m = Model{Name: i18n.T(c, "composer_model_empty")}
			} else {
				m, selected = s.controlModel(controlModels(ctx, choice), choice), choice.Features
				if m.ID == "" {
					m.Name = i18n.T(c, "composer_model_empty")
				}
			}
		}
		if s.nativeLongTask(ctx, m) {
			effort = persistentLabel
		} else if len(efforts(m)) > 0 {
			effort = s.controlEffortName(c, m, choice)
		}
		label = i18n.T(c, "composer_model_settings") + ": " + m.Name
		narrowHint = m.Name
		if effort != "" {
			narrowHint += " " + effort
		}
		fast, other = chosenFeatures(c, m, selected)
		for _, f := range fast {
			label += " · " + f.label
		}
		for _, f := range other {
			label += " · " + f.label
		}
	}
	var chip ui.Element
	if narrow {
		chip = kit.GhostLook(c, ui.ButtonBase().Key("model"), s.picker).Label(label).Style(style.Size(32, 32), style.PaddingX(0), style.Align(style.Center), style.Justify(style.Center), style.Radius(16), style.Shrink(0)).Disabled(ctx.Readonly)
		if narrowHint != "" {
			kit.Tooltip(c, chip, narrowHint)
		}
	} else {
		chip = kit.GhostLook(c, ui.ButtonBase().Key("model"), s.picker).Label(label).Style(style.Height(32), style.PaddingX(10), style.Gap(8), style.Radius(16), style.MaxWidth(width), style.MinWidth(0), style.Shrink(1)).Disabled(ctx.Readonly)
	}
	badge := func(f featureBadge) {
		if f.icon != nil {
			kit.Tooltip(c, ui.Icon(f.icon).Style(style.FontSize(16), style.Shrink(0), style.TextColor(p.Foreground)), f.label)
		} else {
			kit.Tooltip(c, ui.Text(f.label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(0), style.TextColor(p.Primary)), f.label)
		}
	}
	chip.HasPopup(ui.PopupDialog).Children(func() {
		if narrow {
			switch {
			case unscopedRole != nil && team == nil:
				kit.RoleAvatar(c, unscopedRole.ID, unscopedRole.Avatar, 20)
			case team != nil:
				teamAvatar(c, *team, 20)
			default:
				if b := Badge(m.Provider); b != "" {
					kit.Tag(c, b).Style(style.Shrink(0))
				} else {
					ui.Icon(icons.Cpu).Style(style.FontSize(16), style.Shrink(0), style.TextColor(p.Foreground))
				}
			}
			return
		}
		switch {
		case unscopedRole != nil && team == nil:
			kit.RoleAvatar(c, unscopedRole.ID, unscopedRole.Avatar, 20)
			ui.Text(unscopedRole.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		case team != nil:
			teamAvatar(c, *team, 20)
			ui.Text(team.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		default:
			if m.ID == "" {
				modelHintLabel(c, i18n.T(c, "composer_select_model"))
				break
			}
			kit.Tooltip(c, kit.Tag(c, Badge(m.Provider)).Style(style.Shrink(0)), m.Provider)
			for _, f := range fast {
				badge(f)
			}
			ui.Text(m.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			if effort != "" {
				ui.Text(effort).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(0), style.TextColor(p.MutedForeground))
			}
			for _, f := range other {
				badge(f)
			}
		}
	}).OnClick(func() {
		defer s.Refresh(ToolbarPart)
		if !s.picker && ctx.FixedRecipient.Role != "" && m.ID == "" {
			s.picker = true
			s.openUnifiedPicker(Model{}, "")
			return
		}
		s.picker, s.layer = !s.picker, layerMain
	})
	s.modelPopover(c, chip, ctx, actions)
}

func (s *State) modelPopover(c *ui.Context, chip ui.Element, ctx *Context, actions Actions) {
	open := ui.NewSignal(s.picker)
	ui.Watch(func() bool { s.observe(ToolbarPart); return s.picker }, func(show, _ bool) { open.Set(show) })
	ui.Watch(open.Get, func(show, was bool) {
		s.picker = show
		if was && !show {
			s.Refresh(ToolbarPart)
		}
	})
	kit.Popover(c, chip, open, func(panel ui.Element) {
		s.trackModelSelection(c, ctx, chip.Bounds())
		catalog := s.observeModelCatalog(ctx)
		s.mountModelPanel(open, func(page *modelPanel) {
			catalog()
			page.controls(c, ctx, actions)
			panel.Style(style.Padding(12), style.Width(s.popoverWidth(c, 12)))
			s.sizePopover(panel)
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 8})
}

// OpenModelPicker opens the composer's model/team selector popover.
// When no model is chosen yet, it opens directly into the unified model list.
func (s *State) OpenModelPicker() {
	defer s.Refresh(ToolbarPart)
	s.picker = true
	if s.Model == "" {
		s.openUnifiedPicker(Model{}, "")
		return
	}
	s.layer = layerMain
}

// OpenModelList opens the unified model picker directly (used by missing/stale model notices).
func (s *State) OpenModelList() {
	s.picker = true
	s.openUnifiedPicker(Model{}, "")
	s.Refresh(ToolbarPart)
}

// sizePopover gives a popover of the controls the model picker's size in
// the frame the picker shows: a popover easing to it, as it eases between
// its other pages and back from this one, would have the picker's columns
// and rows past its edge on the way, where a press closes the popover.
func (s *State) sizePopover(panel ui.Element) {
	if s.layer == layerModels {
		kit.Snapped(panel)
	}
}

// popoverWidth is how wide a popover of the controls is, pad inside its
// edge. Both pages fit the window; in the picker the list gives up width
// before the rail and the efforts.
func (s *State) popoverWidth(c *ui.Context, pad float32) float32 {
	width := panelWidth + 2*pad
	if s.layer == layerModels {
		width = pickerWidth + 2*pad
	}
	w := c.Size().Get().Width
	return min(width, max(0, w-2*windowInset))
}

// featureBadge is a chosen feature on the chip: Fast's bolt, an option's
// icon, or its name in the emphasis color.
type featureBadge struct {
	label string
	icon  *ui.SVG
}

// chosenFeatures are the features set for the model, Fast first.
func chosenFeatures(c *ui.Context, m Model, selected map[string]string) (fast, other []featureBadge) {
	for _, f := range m.Features {
		id, ok := selected[f.ID]
		if !ok {
			continue
		}
		for _, o := range f.Options {
			if o.ID != id {
				continue
			}
			if f.ID == "speed" && o.ID == "fast" {
				fast = append(fast, featureBadge{i18n.T(c, "composer_feature_fast"), icons.Zap})
				continue
			}
			if f.ID == "speed" && o.ID == "ultrafast" {
				fast = append(fast, featureBadge{cmp.Or(o.Name, o.ID), icons.ZapDouble})
				continue
			}
			other = append(other, featureBadge{o.Name, o.Icon})
		}
	}
	return fast, other
}

// Navigation updates only the active panel. The anchor and selection ticket
// live through member, feature and picker page changes.
type modelPanel struct {
	*State
	open    *ui.Signal[bool]
	changed *ui.Signal[struct{}]
}

func (s *State) mountModelPanel(open *ui.Signal[bool], draw func(*modelPanel)) {
	page := &modelPanel{State: s, open: open, changed: ui.NewSignal(struct{}{})}
	ui.Dynamic(func() { page.changed.Get(); draw(page) })
}

func (s *modelPanel) close() {
	s.picker, s.settings = false, false
	if s.open != nil {
		s.open.Set(false)
	} else {
		s.Refresh(ToolbarPart)
	}
}

// controls is the popover's body: its height animates between the main
// page's and the team list's own (up to the picker's); the picker's page
// has its own at once.
func (s *State) controls(c *ui.Context, ctx *Context, actions Actions) {
	catalog := s.observeModelCatalog(ctx)
	s.mountModelPanel(nil, func(page *modelPanel) { catalog(); page.controls(c, ctx, actions) })
}

func (s *modelPanel) controls(c *ui.Context, ctx *Context, actions Actions) {
	if ctx.ModelPicker != nil && s.drawModelPicker(c, ctx) {
		return
	}
	team := s.team(ctx)
	activeRole := s.activeRole(ctx)
	fixed := ctx.FixedRecipient
	scoped := fixed != (FixedRecipient{})
	if ctx.DiscussionOnly {
		fixed, scoped, s.member = FixedRecipient{}, false, ""
		team, activeRole = nil, nil
	}
	if fixed.Role != "" && activeRole == nil {
		for _, t := range ctx.Teams {
			for _, m := range t.Members {
				if m.ID == fixed.Role {
					fallback := Role{ID: m.ID, Name: m.Name, ModelSummary: m.ModelSummary, Avatar: m.Avatar}
					activeRole = &fallback
					break
				}
			}
			if activeRole != nil {
				break
			}
		}
	}
	if team != nil {
		s.ensureGroupMember(*team)
	}
	available := fixed.Team == "" || team != nil
	var choice *MemberModel
	var onSave func(*MemberModel)
	if available {
		switch {
		case fixed.Role != "":
			choice = s.controlMember(ctx)
			available = choice != nil
			if ctx.SaveRoleModel != nil {
				roleID := fixed.Role
				onSave = func(ch *MemberModel) { ctx.SaveRoleModel(roleID, ch) }
			}
		case activeRole != nil && team == nil:
			choice = s.controlMember(ctx)
			if ctx.SaveRoleModel != nil {
				roleID := activeRole.ID
				onSave = func(ch *MemberModel) { ctx.SaveRoleModel(roleID, ch) }
			}
		case team != nil && s.member != "":
			choice = s.controlMember(ctx)
			memberID := s.member
			if team.ID == "default" {
				if ctx.SaveRoleModel != nil {
					onSave = func(ch *MemberModel) { ctx.SaveRoleModel(memberID, ch) }
				}
			} else if ctx.SaveTeamMemberModel != nil {
				teamID := team.ID
				onSave = func(ch *MemberModel) { ctx.SaveTeamMemberModel(teamID, memberID, ch) }
			}
		}
	}
	models := controlModels(ctx, choice)
	if !available || scoped && len(models) == 0 {
		s.layer = layerMain
	}
	var h float32
	if s.layer == layerModels {
		wh := c.Size().Get().Height
		h = max(240, min(pickerHeight, wh-pickerReserve))
	}
	body := ui.Column().Key("model-controls").Style(style.Width(style.Fill), style.MinWidth(0), style.Overflow(style.Clip), style.Align(style.Center), style.Gap(8)).Disabled(ctx.Readonly)
	if h > 0 {
		body.Style(style.MaxHeight(h))
	}
	if s.layer != layerModels {
		body.Style(style.MaxWidth(panelWidth), ui.Animate(&ui.Transition{Height: true, Animation: ui.Animation{Duration: 200e6}}))
	}
	body.Children(func() {
		if !available {
			noModels(c)
			return
		}
		switch s.layer {
		case layerModels:
			pickerModels, pickerChoice, pickerSave := models, choice, onSave
			// A fixed Bot always saves the pick to its role, including the
			// first selection opened from the missing-model hint.
			if s.switchingExecution && !scoped {
				pickerModels, pickerChoice, pickerSave = ctx.Models, nil, nil
			}
			s.modelPicker(c, ctx, pickerModels, pickerChoice, pickerSave)
		default:
			switch {
			case fixed.Role != "":
				m := s.controlModel(models, choice)
				if m.ID == "" && len(models) > 0 {
					s.openUnifiedPicker(Model{}, "")
					s.modelPicker(c, ctx, models, choice, onSave)
				} else if m.ID == "" {
					noModels(c)
				} else {
					s.mainPanel(c, ctx, m, choice, true, onSave)
				}
			case activeRole != nil && team == nil:
				s.botCard(c, ctx, *activeRole, s.controlModel(models, choice), choice, s.roleModelSummary(c, ctx, *activeRole, choice), scoped, onSave)
			case team != nil:
				s.teamCard(c, ctx, *team, scoped)
			case len(models) == 0:
				noModels(c)
			default:
				s.mainPanel(c, ctx, s.controlModel(models, choice), choice, scoped, onSave)
			}
		}
	})
}

func (s *State) ensureGroupMember(team Team) {
	if len(team.Members) == 0 {
		s.member = ""
		return
	}
	if s.member != "" && slices.ContainsFunc(team.Members, func(m Member) bool { return m.ID == s.member }) {
		return
	}
	if team.LeadID != "" && slices.ContainsFunc(team.Members, func(m Member) bool { return m.ID == team.LeadID }) {
		s.member = team.LeadID
		return
	}
	s.member = team.Members[0].ID
}

func orderedGroupMembers(team Team) []Member {
	if team.LeadID == "" || len(team.Members) <= 1 {
		return team.Members
	}
	leadIdx := slices.IndexFunc(team.Members, func(m Member) bool { return m.ID == team.LeadID })
	if leadIdx <= 0 {
		return team.Members
	}
	out := make([]Member, 0, len(team.Members))
	out = append(out, team.Members[leadIdx])
	out = append(out, team.Members[:leadIdx]...)
	out = append(out, team.Members[leadIdx+1:]...)
	return out
}

func (s *State) openUnifiedPicker(m Model, initialFamily string) {
	s.layer = layerModels
	s.switchingExecution = true
	expanded := map[string]bool{}
	if initialFamily != railBots && initialFamily != railTeams && m.ID != "" {
		expanded[kit.CanonicalModelKey(kit.ModelOption{ID: m.ID, Name: m.Name, CanonicalID: m.CanonicalID})] = true
	}
	s.modelPickerState = kit.ModelPickerState{
		Brand:    initialFamily,
		Expanded: expanded,
		Cursor:   m.ID,
		Enter:    true,
	}
}

func (s *State) roleModelSummary(c *ui.Context, ctx *Context, role Role, choice *MemberModel) string {
	if summary := strings.TrimSpace(role.ModelSummary); summary != "" {
		return summary
	}
	models := controlModels(ctx, choice)
	if len(models) == 0 {
		return ""
	}
	m := s.controlModel(models, choice)
	if m.Name == "" {
		return ""
	}
	if len(efforts(m)) > 0 {
		if effort := s.controlEffortName(c, m, choice); effort != "" {
			return m.Name + " · " + effort
		}
	}
	return m.Name
}

func (s *State) memberModelSummary(c *ui.Context, ctx *Context, m Member) string {
	if summary := strings.TrimSpace(m.ModelSummary); summary != "" {
		return summary
	}
	choice := s.MemberModels[m.ID]
	models := controlModels(ctx, choice)
	if len(models) == 0 {
		return ""
	}
	cm := s.controlModel(models, choice)
	if cm.Name == "" {
		return ""
	}
	if len(efforts(cm)) > 0 {
		if effort := s.controlEffortName(c, cm, choice); effort != "" {
			return cm.Name + " · " + effort
		}
	}
	return cm.Name
}

func splitModelSummary(summary string) (name, effort string) {
	summary = strings.TrimSpace(summary)
	if i := strings.Index(summary, " · "); i >= 0 {
		return strings.TrimSpace(summary[:i]), strings.TrimSpace(summary[i+len(" · "):])
	}
	return summary, ""
}

func formatModelSummaryInline(summary string) string {
	name, effort := splitModelSummary(summary)
	if effort != "" {
		return name + " " + effort
	}
	return name
}

func modelSummaryPillContent(c *ui.Context, summary string) {
	p := theme.Of(c)
	name, effort := splitModelSummary(summary)
	ui.Icon(icons.Cpu).Style(style.FontSize(13), style.Shrink(0), style.TextColor(p.MutedForeground))
	ui.Text(name).Key("model-name").Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(p.Foreground))
	if effort != "" {
		ui.Text(effort).Key("model-effort").Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Shrink(0), style.TextColor(p.MutedForeground))
	}
}

func (s *State) botCard(c *ui.Context, ctx *Context, role Role, m Model, choice *MemberModel, modelSummary string, scoped bool, onSave func(*MemberModel)) {
	s.mountModelPanel(nil, func(page *modelPanel) { page.botCard(c, ctx, role, m, choice, modelSummary, scoped, onSave) })
}

func (s *modelPanel) botCard(c *ui.Context, ctx *Context, role Role, _ Model, _ *MemberModel, modelSummary string, scoped bool, _ func(*MemberModel)) {
	p := theme.Of(c)
	ui.Column().Key("bot-card").Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(8, 8, 4, 8), style.Align(style.Center), style.Gap(4)).Children(func() {
		if ctx.EditRole != nil {
			ui.Row().Key("bot-actions").Style(style.Position(style.Absolute), style.Right(0), style.Top(0)).Children(func() {
				kit.IconButton(c, icons.Settings, i18n.T(c, "composer_edit_bot"), 28, false).Key("edit-bot").Style(style.Radius(14)).OnClick(func() {
					s.close()
					ctx.EditRole(role.ID)
				})
			})
		}
		ui.Box().Key("bot-avatar-ring").Style(style.Padding(4), style.Radius(30), style.Background(p.Secondary), style.Margin(0, 0, 8, 0)).Children(func() {
			kit.RoleAvatar(c, role.ID, role.Avatar, 52)
		})
		if !scoped {
			kit.Ghost(c, role.Name, false).Key("choose-execution").Style(style.Height(32), style.PaddingX(12), style.Gap(4), style.Radius(16), style.MaxWidth(style.Percent(100))).Children(func() {
				ui.Text(role.Name).Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(p.PopoverForeground))
				ui.Icon(icons.ChevronRight).Style(style.FontSize(13), style.Shrink(0), style.TextColor(p.MutedForeground))
			}).OnClick(func() {
				s.openUnifiedPicker(s.Chosen(ctx.Models), railBots)
				s.changed.Notify()
			})
		} else {
			ui.Text(role.Name).Key("bot-name").Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(style.Percent(100)), style.TextColor(p.PopoverForeground))
		}
		if desc := strings.TrimSpace(role.Description); desc != "" {
			ui.Text(desc).Key("bot-desc").Style(style.FontSize(kit.CaptionFont), style.LineHeight(1.45), style.MaxLines(2), style.TextAlign(style.Center), style.MaxWidth(240), style.TextColor(p.MutedForeground), style.Margin(2, 0, 0, 0))
		}
		if modelSummary != "" {
			ui.Row().Key("bot-model-pill").Style(style.Width(style.Fill), style.Height(36), style.PaddingX(14), style.Radius(18), style.Background(p.Secondary), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Margin(12, 0, 0, 0)).Children(func() {
				modelSummaryPillContent(c, modelSummary)
			})
		} else {
			ui.Row().Key("bot-model-pill").Style(style.Width(style.Fill), style.Height(36), style.PaddingX(14), style.Radius(18), style.Background(p.Secondary), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Margin(12, 0, 0, 0)).Children(func() {
				ui.Icon(icons.Cpu).Style(style.FontSize(13), style.Shrink(0), style.TextColor(p.Warning))
				ui.Text(i18n.T(c, "composer_no_model")).Key("bot-model-empty").Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Shrink(0), style.TextColor(p.Warning))
			})
		}
	})
}

func (s *State) teamCard(c *ui.Context, ctx *Context, team Team, scoped bool) {
	s.mountModelPanel(nil, func(page *modelPanel) { page.teamCard(c, ctx, team, scoped) })
}

func (s *modelPanel) teamCard(c *ui.Context, ctx *Context, team Team, scoped bool) {
	p := theme.Of(c)
	members := orderedGroupMembers(team)
	var active *Member
	for i := range members {
		if members[i].ID == s.member {
			active = &members[i]
			break
		}
	}
	if active == nil && len(members) > 0 {
		active = &members[0]
	}
	ui.Column().Key("team-card").Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(8, 8, 4, 8), style.Align(style.Center), style.Gap(4)).Children(func() {
		if ctx.EditTeam != nil && team.ID != "default" {
			ui.Row().Key("team-actions").Style(style.Position(style.Absolute), style.Right(0), style.Top(0)).Children(func() {
				kit.IconButton(c, icons.Settings, i18n.T(c, "composer_edit_group"), 28, false).Key("edit-group").Style(style.Radius(14)).OnClick(func() {
					s.close()
					ctx.EditTeam(team.ID)
				})
			})
		}
		if len(members) > 0 {
			btnSize, avSize, gap := teamAvatarMetrics(len(members), 192)
			ui.Row().Key("members").Style(style.Width(style.Fill), style.PaddingX(28), style.Align(style.Center), style.Justify(style.Center), style.Gap(gap), style.Margin(0, 0, 8, 0)).Children(func() {
				for _, m := range members {
					id := m.ID
					selected := active != nil && active.ID == id
					b := ui.ButtonBase().Key("member-"+id).Label(m.Name).Style(style.Size(btnSize), style.Shrink(0), style.Radius(btnSize/2), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).AccessSelected(selected)
					if selected {
						b.Style(style.BorderWidth(2), style.BorderColor(p.Primary))
					} else {
						b.Style(style.Opacity(0.55), style.Hover(style.Opacity(1), style.BorderWidth(2), style.BorderColor(p.Border)))

					}
					tip := m.Name
					if team.LeadID != "" && m.ID == team.LeadID {
						tip += " · " + i18n.T(c, "composer_team_lead")
					}
					if summary := s.memberModelSummary(c, ctx, m); summary != "" {
						tip += " · " + formatModelSummaryInline(summary)
					}
					kit.Tooltip(c, b, tip)
					b.Children(func() {
						kit.RoleAvatar(c, id, m.Avatar, avSize)
					}).OnClick(func() { s.member = id; s.changed.Notify() })

				}
			})
		} else {
			ui.Box().Key("team-avatar-ring").Style(style.Padding(4), style.Radius(30), style.Background(p.Secondary), style.Margin(0, 0, 8, 0)).Children(func() {
				teamAvatar(c, team, 52)
			})
		}
		if !scoped {
			kit.Ghost(c, team.Name, false).Key("choose-execution").Style(style.Height(32), style.PaddingX(12), style.Gap(4), style.Radius(16), style.MaxWidth(style.Percent(100))).Children(func() {
				ui.Text(team.Name).Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0), style.TextColor(p.PopoverForeground))
				ui.Icon(icons.ChevronRight).Style(style.FontSize(13), style.Shrink(0), style.TextColor(p.MutedForeground))
			}).OnClick(func() {
				s.openUnifiedPicker(s.Chosen(ctx.Models), "")
				s.changed.Notify()
			})
		} else {
			ui.Text(team.Name).Key("team-name").Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(style.Percent(100)), style.TextColor(p.PopoverForeground))
		}
		if active != nil {
			summary := s.memberModelSummary(c, ctx, *active)
			ui.Row().Key("team-member-pill").Style(style.Width(style.Fill), style.Height(36), style.PaddingX(14), style.Radius(18), style.Background(p.Secondary), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Margin(12, 0, 0, 0)).Children(func() {
				if summary != "" {
					modelSummaryPillContent(c, summary)
				} else {
					ui.Icon(icons.Cpu).Style(style.FontSize(13), style.Shrink(0), style.TextColor(p.Warning))
					ui.Text(i18n.T(c, "composer_no_model")).Key("member-model-empty").Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Shrink(0), style.TextColor(p.Warning))
				}
			})
		}
	})
}

func noModels(c *ui.Context) {
	ui.Text(i18n.T(c, "composer_model_empty")).Style(style.FontSize(kit.RowFont), style.Padding(8), style.TextColor(theme.Of(c).MutedForeground))
}

// teamAvatarMetrics scales member avatar buttons to stay on a single centered
// row without wrapping onto an orphan second line or clipping past the card.
func teamAvatarMetrics(count int, maxWidth float32) (btnSize, avSize, gap float32) {
	if count <= 4 {
		return 42, 36, 6
	}
	gap = 4
	if count >= 7 {
		gap = 2
	}
	avail := maxWidth - float32(count-1)*gap
	btnSize = min(float32(42), max(float32(16), avail/float32(count)))
	inset := float32(6)
	if btnSize < 26 {
		inset = 4
	}
	avSize = max(float32(12), btnSize-inset)
	return btnSize, avSize, gap
}

const persistentLabel = "Persistent"

// mainPanel shows the model controls, effort slider and optional inherit reset.
func (s *State) mainPanel(c *ui.Context, ctx *Context, m Model, choice *MemberModel, scoped bool, onSave func(*MemberModel)) {
	s.mountModelPanel(nil, func(page *modelPanel) { page.mainPanel(c, ctx, m, choice, scoped, onSave) })
}

func (s *modelPanel) mainPanel(c *ui.Context, ctx *Context, m Model, choice *MemberModel, scoped bool, onSave func(*MemberModel)) {
	p := theme.Of(c)
	effortIndex := s.controlEffort(choice)
	persistent := s.nativeLongTask(ctx, m)
	list := efforts(m)
	if persistent {
		list = nil
	}
	level := ui.NewSignal(int(*effortIndex))
	highest := func() bool { return len(list) > 1 && level.Get() == len(list)-1 }
	ui.Column().Key("controls").Style(style.Width(style.Fill), style.Shrink(0), style.Gap(4), style.Align(style.Center)).Children(func() {
		if !scoped || persistent || len(list) > 0 || slices.ContainsFunc(m.Features, func(f Feature) bool { return len(f.Options) > 0 }) {
			ui.Box().Key("effort-row").Style(style.Width(style.Fill), style.Height(28)).Children(func() {
				ui.Row().Key("features").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Height(28), style.Gap(4), style.Align(style.Center)).Children(func() {
					s.features(c, m, choice, !scoped, onSave)
				})
				if !scoped || persistent || len(list) > 0 {
					effort := func() string {
						if persistent {
							return persistentLabel
						}
						level.Get()
						return s.controlEffortName(c, m, choice)
					}
					ui.Row().Key("effort-label").Style(style.Width(style.Fill), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Gap(4)).Children(func() {
						ui.Text(effort).Key("effort").Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.TextColor(p.Primary), style.When(highest, style.TextColor(p.Warning)))
					})
				}
				ui.Row().Key("reset-row").Style(style.Position(style.Absolute), style.Right(0), style.Top(0), style.Height(28), style.Align(style.Center)).Children(func() {
					disabled := func() bool {
						return (len(list) == 0 || level.Get() == defaultEffort(m)) && len(s.controlFeatures(choice)) == 0
					}
					kit.IconButton(c, icons.Restore, i18n.T(c, "composer_effort_reset"), 28, false).Key("reset").Style(style.Radius(14)).Disabled(disabled).OnClick(func() {
						if !persistent {
							*effortIndex = float64(defaultEffort(m))
						}
						s.setControlFeatures(choice, map[string]string{})
						s.changed.Notify()
						if choice != nil && onSave != nil {
							onSave(choice)
						}
					})
				})
			})
		}
		kit.Ghost(c, m.Name, false).Key("choose").Style(style.Height(28), style.PaddingX(8), style.Gap(4), style.Radius(14), style.MaxWidth(style.Percent(100))).Children(func() {
			ui.Text(m.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			ui.Icon(icons.ChevronRight).Style(style.FontSize(12), style.TextColor(p.MutedForeground))
		}).OnClick(func() {
			s.openUnifiedPicker(m, "")
			s.switchingExecution = choice == nil
			s.changed.Notify()
		})
	})
	if len(list) > 1 {
		slider := track(c, effortIndex, len(list), int(*effortIndex) == len(list)-1)
		slider.OnChange(func() { level.Set(int(*effortIndex)) })
		if choice != nil {
			slider.OnChange(func() {
				choice.Overridden = true
				if onSave != nil {
					onSave(choice)
				}
			})
		}
	}
}

// defaultEffort is the level a model starts at: medium, or the middle.
func defaultEffort(m Model) int {
	list := efforts(m)
	if m.DefaultEffort != "" {
		for i, e := range list {
			if e == m.DefaultEffort {
				return i
			}
		}
	}
	for i, e := range list {
		if e == "medium" {
			return i
		}
	}
	return len(list) / 2
}

// features are Fast toggles, a one-option feature toggles, others choose from
// a menu with Off. The full picker also shows Fast off on unsupported models.
func (s *State) features(c *ui.Context, m Model, choice *MemberModel, showUnsupported bool, onSave func(*MemberModel)) {
	s.mountModelPanel(nil, func(page *modelPanel) { page.features(c, m, choice, showUnsupported, onSave) })
}

func (s *modelPanel) features(c *ui.Context, m Model, choice *MemberModel, showUnsupported bool, onSave func(*MemberModel)) {
	if showUnsupported && !slices.ContainsFunc(m.Features, func(f Feature) bool { return f.ID == "speed" && len(f.Options) > 0 }) {
		kit.IconButton(c, icons.Zap, i18n.T(c, "composer_feature_fast_unsupported"), 28, false).Key("fast-unsupported").Label(i18n.T(c, "composer_feature_fast")).Style(style.Radius(14)).Disabled(true)
	}
	features := s.controlFeatures(choice)
	for _, f := range m.Features {
		if len(f.Options) == 0 {
			continue
		}
		current := features[f.ID]
		var opt *FeatureOption
		for i := range f.Options {
			if f.Options[i].ID == current {
				opt = &f.Options[i]
			}
		}
		set := opt != nil
		cycles := f.ID == "speed" || len(f.Options) == 1
		name := func(o FeatureOption) string {
			if f.ID == "speed" && o.ID == "fast" {
				return i18n.T(c, "composer_feature_fast")
			}
			if o.Name != "" {
				return o.Name
			}
			return o.ID
		}
		label := f.Name
		icon := f.Icon
		if cycles {
			switch {
			case opt != nil:
				label = name(*opt)
			case len(f.Options) > 0:
				label = name(f.Options[0])
			}
			if f.ID == "speed" {
				icon = icons.Zap
				if opt != nil && opt.ID == "ultrafast" {
					icon = icons.ZapDouble
				}
			} else if opt != nil && opt.Icon != nil {
				icon = opt.Icon
			}
		}
		if icon == nil {
			icon = icons.Settings2
		}
		tip := label + " · " + i18n.T(c, "composer_feature_description")
		if cycles && len(f.Options) > 1 && !set {
			tip = i18n.T(c, "composer_feature_off") + " · " + label
		}
		if cycles {
			b := kit.IconButton(c, icon, tip, 28, set).Key(f.ID).Label(label).Style(style.Radius(14))
			if set {
				// A chosen option is marked in the brand color, not the
				// ghost's faint fill alone.
				p := theme.Of(c)
				b.Style(style.Background(p.Primary.Alpha(0.14)), style.TextColor(p.Primary))
			}
			b.AccessSelected(set).OnClick(func() {
				defer s.changed.Notify()
				// off, then each option in turn.
				i := 0
				if set {
					i = len(f.Options)
					for j, o := range f.Options {
						if o.ID == current {
							i = j + 1
						}
					}
				}
				if i < len(f.Options) {
					s.selectControlFeature(choice, f.ID, &f.Options[i])
				} else {
					s.selectControlFeature(choice, f.ID, nil)
				}
				if choice != nil && onSave != nil {
					onSave(choice)
				}
			})
			continue
		}
		kit.MenuButton(c, s.menuID("feature-"+f.ID), func(b ui.Element) {
			b.Key(f.ID)
			kit.IconLook(c, b, icon, tip, "", 28, set).Label(label).Style(style.Radius(14))
			if set {
				p := theme.Of(c)
				b.Style(style.Background(p.Primary.Alpha(0.14)), style.TextColor(p.Primary))
			}
		}, func(menu *kit.Menu) {
			if menu.Item(i18n.T(c, "composer_feature_off")).Checked(!set).Chosen() {
				defer s.changed.Notify()
				s.selectControlFeature(choice, f.ID, nil)
				if choice != nil && onSave != nil {
					onSave(choice)
				}
			}
			for _, o := range f.Options {
				if menu.Item(name(o)).Checked(set && o.ID == current).Chosen() {
					defer s.changed.Notify()
					s.selectControlFeature(choice, f.ID, &o)
					if choice != nil && onSave != nil {
						onSave(choice)
					}
				}
			}
		})
	}
}

func teamAvatar(c *ui.Context, team Team, size float32) ui.Element {
	if role := team.AvatarRole; role != nil {
		return kit.RoleAvatar(c, role.ID, role.Avatar, size)
	}
	faces := make([]string, len(team.Members))
	for i, m := range team.Members {
		faces[i] = kit.MemberAvatar(m.ID, m.Avatar)
	}
	return kit.SquadAvatar(c, team.ID, faces, size)
}

// modelPicker delegates to the shared kit.ModelPickerPanel so the conversation
// composer and settings/forms use the exact same compact Scheme 1 picker.
func (s *State) modelPicker(c *ui.Context, ctx *Context, models []Model, choice *MemberModel, onSave func(*MemberModel)) {
	s.mountModelPanel(nil, func(page *modelPanel) { page.modelPicker(c, ctx, models, choice, onSave) })
}

func (s *modelPanel) modelPicker(c *ui.Context, ctx *Context, models []Model, choice *MemberModel, onSave func(*MemberModel)) {
	options := s.pickerOptions(ctx, models)
	var roles []kit.RoleOption
	var teams []kit.TeamOption
	if choice == nil && ctx.FixedRecipient == (FixedRecipient{}) && !ctx.DiscussionOnly {
		for _, r := range ctx.Roles {
			roles = append(roles, kit.RoleOption{ID: r.ID, Name: r.Name, Summary: r.ModelSummary, Avatar: r.Avatar})
		}
		for _, tm := range ctx.Teams {
			members := make([]string, len(tm.Members))
			for i, mem := range tm.Members {
				members[i] = kit.MemberAvatar(mem.ID, mem.Avatar)
			}
			summary := ""
			if len(tm.Members) > 0 {
				summary = fmt.Sprintf("%d", len(tm.Members))
			}
			teams = append(teams, kit.TeamOption{ID: tm.ID, Name: tm.Name, Summary: summary, Members: members})
		}
	}
	// A row pick keeps the list open until an effort is confirmed. Only
	// navigation replaces the page. Publish the accepted choice separately.
	picked := ui.NewSignal(struct{}{})
	current := ui.NewMemo(func() kit.ModelPickerValue {
		picked.Get()
		s.observe(ToolbarPart)
		s.observe(PickerCatalogPart)
		chosen := s.controlModel(models, choice)
		v := kit.ModelPickerValue{Model: chosen.ID, Role: s.Role, Team: s.Team}
		if (s.Team != "" || s.Role != "") && choice == nil {
			v.Model = ""
		}
		if !s.nativeLongTask(ctx, chosen) && len(efforts(chosen)) > 0 {
			v.Effort = s.controlEffortName(c, chosen, choice)
		}
		return v
	})
	wh := c.Size().Get().Height
	maxList := max(120, min(pickerHeight, wh-pickerReserve)-140)
	kit.ModelPickerPanel(c, &s.modelPickerState, kit.ModelPickerPanelProps{
		Selection:     s.trackModelSelection(c, ctx, ui.Rect{}),
		Label:         i18n.T(c, "composer_model_settings"),
		Models:        options,
		Roles:         roles,
		Teams:         teams,
		Current:       current.Get,
		AlwaysSearch:  true,
		MaxListHeight: maxList,
		Hooks:         ctx.ModelPickerHooks,
		Placement:     "composer",
		Close:         s.close,
		OpenSettings:  ctx.modelSettingsAction(),
		OnBack: func() {
			defer s.changed.Notify()
			s.layer, s.switchingExecution = layerMain, false
		},
		OnSelectModel: func(id, effort string, close bool) {
			for _, m := range models {
				if m.ID != id {
					continue
				}
				if close {
					defer s.changed.Notify()
				} else {
					defer picked.Notify()
				}
				if m.ID == current.Peek().Model && s.nativeLongTask(ctx, m) {
					if close {
						s.layer, s.switchingExecution = layerMain, false
					}
					return
				}
				idx := defaultEffort(m)
				if effort != "" {
					if at := slices.Index(efforts(m), effort); at >= 0 {
						idx = at
					}
				}
				s.pick(ctx, m, idx, choice, onSave, close)
				return
			}
		},
		OnSelectRole: func(id string) {
			if s.SelectRole != nil && !s.SelectRole(id) {
				return
			}
			s.Role, s.Team, s.member, s.layer, s.switchingExecution = id, "", "", layerMain, false
			s.MemberModels = nil
			s.changed.Notify()
		},
		OnSelectTeam: func(id string) {
			if s.SelectTeam != nil {
				if !s.SelectTeam(id) {
					return
				}
			} else if s.Team != id {
				s.MemberModels = nil
			}
			s.Team, s.Role, s.member, s.layer, s.switchingExecution = id, "", "", layerMain, false
			s.changed.Notify()
		},
	})
}

// pick chooses a model at an effort and optionally returns to the main controls.
func (s *State) pick(ctx *Context, m Model, effort int, choice *MemberModel, onSave func(*MemberModel), done bool) {
	previous := s.Model
	if choice != nil {
		previous = choice.Model
		features := maps.Clone(choice.Features)
		if choice.InheritFeatures {
			features = maps.Clone(s.Features)
		}
		for id, selected := range features {
			if !slices.ContainsFunc(m.Features, func(feature Feature) bool {
				return feature.ID == id && slices.ContainsFunc(feature.Options, func(option FeatureOption) bool { return option.ID == selected })
			}) {
				delete(features, id)
			}
		}
		choice.Model, choice.Effort, choice.Features, choice.Overridden = m.ID, float64(effort), features, true
		if onSave != nil {
			onSave(choice)
		}
	} else {
		if !ctx.DiscussionOnly && ctx.FixedRecipient == (FixedRecipient{}) {
			if s.Team != "" && s.SelectTeam != nil && !s.SelectTeam("") {
				return
			}
			if s.Role != "" && s.SelectRole != nil && !s.SelectRole("") {
				return
			}
			s.Team, s.Role, s.member = "", "", ""
		}
		s.Model, s.Effort, s.Features = m.ID, float64(effort), map[string]string{}
	}
	if previous != m.ID && ctx.PreconnectModel != nil {
		ctx.PreconnectModel(m.ID)
	}
	if done {
		s.layer, s.switchingExecution = layerMain, false
	}
}
