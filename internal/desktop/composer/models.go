package composer

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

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

// The model picker has a gap after the rail and a hairline with two gaps
// between the models and the efforts. The list is listWidth where the window
// has room for it. The rail fits its tiles and railPad on each side.
const (
	railTile    = 32
	railIcon    = 18
	railPad     = 6
	railWidth   = railTile + 2*railPad
	listWidth   = 236
	effortWidth = 132
	columnGap   = 8
	pickerWidth = railWidth + listWidth + effortWidth + 3*columnGap + 1
	// pickerReserve is what the picker's page leaves of the window's height:
	// the composer under the popover, the popover's own edges and the rows
	// the compact settings popover has under the page.
	pickerReserve = 320
	// windowInset is how far a popover stays from the window's sides.
	windowInset = 8
)

// effortState is the model picker's effort column: the model whose efforts
// it lists and how a click and the keys reach it.
type effortState struct {
	// model is the model whose efforts show: the one whose row was clicked
	// or that the keys were on last, the chosen one until then.
	model string
	// focused is the model row that had the keyboard focus last frame, so
	// the focus takes the column once, as it comes to a row.
	focused string
	// enter gives the chosen model's row the focus as the picker opens,
	// back gives the shown model's row the focus the column had, and open
	// gives the column the focus once a model's row opened it.
	enter, back, open bool
}

// layer is the page the model popover shows.
type layer int

const (
	layerMain layer = iota
	layerModels
)

const (
	railBots  = "__bots__"
	railTeams = "__teams__"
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

// profileModelMenu selects a single model for a mounted composer.
func (s *State) profileModelMenu(c *ui.Context, ctx *Context) {
	selected := s.Chosen(ctx.Models)
	inline := ctx.ToolbarSlot != nil || ctx.ToolbarCompactSlot != nil
	if selected.ID == "" {
		profileModelPlaceholder(c, ctx, inline)
		return
	}
	kit.MenuButton(c.Key("profile-model"), s.menuID("profile-model"), func(b ui.Element) {
		b.Disabled(ctx.Readonly)
		if inline && s.inlineToolbarCompact() {
			kit.IconLook(c, b, icons.Bot, selected.Name, selected.Name, 32, false)
		} else {
			subtle(c, b, icons.Bot, selected.Name, theme.Of(c).Foreground)
			if inline {
				b.MaxWidth(144)
			}
		}
	}, func(menu *kit.Menu) {
		for _, model := range ctx.Models {
			if menu.Item(model.Name).Description(model.Provider).Checked(model.ID == s.Model).Chosen() {
				s.Model, s.Effort, s.Features = model.ID, 0, nil
			}
		}
	}, kit.MenuOptions{At: ui.AnchorTopEnd, Self: ui.AnchorBottomEnd, CheckRight: true})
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
		if ctx.SelectModel != nil {
			label := i18n.T(c, key)
			button := kit.Ghost(c.Key("no-model"), label, false).Height(32).PaddingX(8).Radius(16)
			if inline {
				button.MaxWidth(96).MinWidth(0).Shrink(1)
			}
			kit.Tooltip(c, button, i18n.T(c, "composer_manage_models"))
			button.Children(func() { ui.Text(c, label).FontSize(14).SingleLine().MinWidth(0).Shrink(1) }).OnClick(ctx.SelectModel)
			return
		}
	}
	notice := ui.Text(c.Key("no-model"), i18n.T(c, key)).FontSize(12).TextColor(theme.Of(c).MutedForeground)
	if inline {
		notice.SingleLine().MaxWidth(96)
	}
}

// modelChip opens the full model controls above it, right-aligned.
func (s *State) modelChip(c *ui.Context, ctx *Context, actions Actions) {
	p := theme.Of(c)
	narrow := s.width > 0 && s.width < iconWidth
	width := float32(chipWidth)
	if narrow {
		width = narrowChip
	}
	if len(ctx.Models) == 0 {
		if ctx.SelectModel != nil {
			label := i18n.T(c, "composer_select_model")
			kit.GhostLook(c, ui.ButtonBase(c.Key("model")), false).Label(label).Height(32).PaddingX(10).Gap(8).Radius(16).
				MaxWidth(width).MinWidth(0).Shrink(1).Disabled(ctx.Readonly).
				Children(func() { ui.Text(c, label).FontSize(14).LineHeight(20.0 / 14).SingleLine().Shrink(1).MinWidth(0) }).
				OnClick(ctx.SelectModel)
		}
		return
	}
	team := s.team(ctx)
	unscopedRole := (*Role)(nil)
	if ctx.FixedRecipient.Role == "" {
		unscopedRole = s.activeRole(ctx)
	}
	m, selected := s.Chosen(ctx.Models), s.Features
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
	effort := ""
	if len(efforts(m)) > 0 {
		effort = s.controlEffortName(c, m, choice)
	}
	lead := m.Name
	if effort != "" {
		lead += " · " + effort
	}
	label := i18n.T(c, "composer_model_settings") + ": " + m.Name
	if unscopedRole != nil && team == nil {
		summary := unscopedRole.ModelSummary
		if summary == "" {
			summary = lead
		}
		label = i18n.T(c, "composer_model_settings") + ": " + unscopedRole.Name + " · " + summary
	} else if team != nil {
		label = i18n.T(c, "composer_model_settings") + ": " + team.Name + " · " + lead
	}
	fast, other := chosenFeatures(c, m, selected)
	for _, f := range append(fast, other...) {
		label += " · " + f.label
	}
	chip := kit.GhostLook(c, ui.ButtonBase(c.Key("model")), s.picker).Label(label).Height(32).PaddingX(10).Gap(8).Radius(16).
		MaxWidth(width).MinWidth(0).Shrink(1).Disabled(ctx.Readonly)
	if unscopedRole != nil && team == nil {
		if unscopedRole.ModelSummary != "" {
			kit.Tooltip(c, chip, unscopedRole.ModelSummary)
		}
	} else if team != nil {
		kit.Tooltip(c, chip, lead)
	}
	badge := func(f featureBadge) {
		if f.icon != nil {
			kit.Tooltip(c, ui.Icon(c, f.icon).FontSize(16).Shrink(0).TextColor(p.Foreground), f.label)
		} else {
			kit.Tooltip(c, ui.Text(c, f.label).FontSize(14).SingleLine().Shrink(0).TextColor(p.Primary), f.label)
		}
	}
	chip.HasPopup(ui.PopupDialog).Expanded(s.picker).Children(func() {
		if team == nil && unscopedRole == nil && !narrow {
			kit.Tooltip(c, kit.Tag(c, Badge(m.Provider)).Shrink(0), m.Provider)
		}
		if team == nil && unscopedRole == nil {
			for _, f := range fast {
				badge(f)
			}
		}
		switch {
		case unscopedRole != nil && team == nil:
			kit.RoleAvatar(c, unscopedRole.ID, unscopedRole.Avatar, 20)
			ui.Text(c, unscopedRole.Name).FontSize(14).SingleLine().Shrink(1).MinWidth(0)
		case team != nil:
			teamAvatar(c, *team, 20)
			ui.Text(c, team.Name).FontSize(14).SingleLine().Shrink(1).MinWidth(0)
		default:
			ui.Text(c, m.Name).FontSize(14).SingleLine().Shrink(1).MinWidth(0)
			if effort != "" {
				if narrow {
					kit.Tooltip(c, ui.Icon(c, icons.Brain).FontSize(16).Shrink(0).TextColor(p.MutedForeground), effort)
				} else {
					ui.Text(c, effort).FontSize(14).SingleLine().Shrink(0).TextColor(p.MutedForeground)
				}
			}
			if sc := measuredAt(m, effort); sc != nil && !narrow {
				scoreHelp(c, sc)
			}
		}
		if team == nil && unscopedRole == nil {
			for _, f := range other {
				if !narrow || f.icon != nil {
					badge(f)
				}
			}
		}
	}).OnClick(func() { s.picker, s.layer = !s.picker, layerMain })
	panel := kit.Popover(c, chip, &s.picker, func() { s.controls(c, ctx, actions) })
	if panel != (ui.Element{}) {
		panel.AttachTo(chip, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0).Padding(12).Width(s.popoverWidth(c, 12))
		s.sizePopover(panel)
	}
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
		width = pickerWidth + 2*(pad+1)
	}
	w, _ := c.Size()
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

// controls is the popover's body: its height animates between the main
// page's and the team list's own (up to the picker's); the picker's page
// has its own at once.
func (s *State) controls(c *ui.Context, ctx *Context, actions Actions) {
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
		_, wh := c.Size()
		h = max(panelHeight/2, min(panelHeight, wh-pickerReserve))
	}
	body := ui.Column(c.Key("model-controls")).FillWidth().MinWidth(0).Clip().AlignItems(ui.Center).Gap(8).
		Disabled(ctx.Readonly || s.TeamLocked)
	if h > 0 {
		body.Height(h)
	}
	if s.layer != layerModels {
		body.MaxWidth(panelWidth).Transition(ui.ElementTransition{Height: true, Duration: 200e6})
	}
	body.Children(func() {
		if !available {
			noModels(c)
			return
		}
		switch s.layer {
		case layerModels:
			pickerModels, pickerChoice, pickerSave := models, choice, onSave
			if s.switchingExecution {
				pickerModels, pickerChoice, pickerSave = ctx.Models, nil, nil
			}
			s.modelPicker(c, ctx, pickerModels, pickerChoice, pickerSave)
		default:
			switch {
			case activeRole != nil && team == nil:
				s.botCard(c, ctx, *activeRole, s.controlModel(models, choice), choice, s.roleModelSummary(c, ctx, *activeRole, choice), scoped, onSave)
			case team != nil:
				s.teamCard(c, ctx, *team, scoped)
			case len(models) == 0:
				noModels(c)
			default:
				s.mainPanel(c, s.controlModel(models, choice), choice, scoped, false, onSave)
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
	s.family = initialFamily
	s.open = map[string]bool{}
	if initialFamily != railBots && initialFamily != railTeams && m.Provider != "" {
		s.open[m.Provider] = true
	}
	s.efforts = effortState{enter: true}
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

func (s *State) cardFastToggle(c *ui.Context, m Model, choice *MemberModel, onSave func(*MemberModel)) {
	var speed *Feature
	for i := range m.Features {
		if m.Features[i].ID == "speed" && len(m.Features[i].Options) > 0 {
			speed = &m.Features[i]
			break
		}
	}
	if speed == nil {
		return
	}
	features := s.controlFeatures(choice)
	current := features[speed.ID]
	var opt *FeatureOption
	for i := range speed.Options {
		if speed.Options[i].ID == current {
			opt = &speed.Options[i]
			break
		}
	}
	set := opt != nil
	icon := icons.Zap
	if opt != nil && opt.ID == "ultrafast" {
		icon = icons.ZapDouble
	}
	optionName := func(o FeatureOption) string {
		if o.ID == "fast" {
			return i18n.T(c, "composer_feature_fast")
		}
		if o.Name != "" {
			return o.Name
		}
		return o.ID
	}
	label := optionName(speed.Options[0])
	if opt != nil {
		label = optionName(*opt)
	}
	tip := label + " · " + i18n.T(c, "composer_feature_description")
	if !set && len(speed.Options) > 1 {
		tip = i18n.T(c, "composer_feature_off") + " · " + label
	}
	ui.Row(c.Key("card-fast-action")).Absolute().Left(0).Top(0).Children(func() {
		b := kit.IconButton(c.Key("fast"), icon, tip, 28, set).Radius(14)
		if set {
			p := theme.Of(c)
			b.Background(p.Primary.Alpha(0.14)).TextColor(p.Primary)
		}
		b.AccessSelected(set).OnClick(func() {
			i := 0
			if set {
				i = len(speed.Options)
				for j, o := range speed.Options {
					if o.ID == current {
						i = j + 1
					}
				}
			}
			if i < len(speed.Options) {
				s.selectControlFeature(choice, speed.ID, &speed.Options[i])
			} else {
				s.selectControlFeature(choice, speed.ID, nil)
			}
			if choice != nil && onSave != nil {
				onSave(choice)
			}
		})
	})
}

func (s *State) botCard(c *ui.Context, ctx *Context, role Role, m Model, choice *MemberModel, modelSummary string, scoped bool, onSave func(*MemberModel)) {
	p := theme.Of(c)
	ui.Column(c.Key("bot-card")).FillWidth().MinWidth(0).Padding(8, 8, 4, 8).AlignItems(ui.Center).Gap(4).Children(func() {
		s.cardFastToggle(c, m, choice, onSave)
		if ctx.EditRole != nil {
			ui.Row(c.Key("bot-actions")).Absolute().Right(0).Top(0).Children(func() {
				kit.IconButton(c.Key("edit-bot"), icons.Settings, i18n.T(c, "composer_edit_bot"), 28, false).Radius(14).
					OnClick(func() {
						s.picker, s.settings = false, false
						ctx.EditRole(role.ID)
					})
			})
		}
		ui.Box(c.Key("bot-avatar-ring")).Padding(4).Radius(30).Background(p.Secondary).Margin(0, 0, 8, 0).Children(func() {
			kit.RoleAvatar(c, role.ID, role.Avatar, 52)
		})
		if !scoped {
			kit.Ghost(c.Key("choose-execution"), role.Name, false).Height(32).PaddingX(12).Gap(4).Radius(16).MaxWidthPercent(100).Children(func() {
				ui.Text(c, role.Name).FontSize(16).FontWeight(600).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.PopoverForeground)
				ui.Icon(c, icons.ChevronRight).FontSize(13).Shrink(0).TextColor(p.MutedForeground)
			}).OnClick(func() {
				s.openUnifiedPicker(s.Chosen(ctx.Models), railBots)
			})
		} else {
			ui.Text(c.Key("bot-name"), role.Name).FontSize(16).FontWeight(600).SingleLine().Ellipsis("…").MaxWidthPercent(100).TextColor(p.PopoverForeground)
		}
		if desc := strings.TrimSpace(role.Description); desc != "" {
			ui.Text(c.Key("bot-desc"), desc).FontSize(12).LineHeight(1.45).MaxLines(2).TextAlign(ui.Center).
				MaxWidth(240).TextColor(p.MutedForeground).Margin(2, 0, 0, 0)
		}
		if modelSummary != "" {
			sc := measuredAt(m, s.controlEffortName(c, m, choice))
			ui.Row(c.Key("bot-model-pill")).FillWidth().Height(36).PaddingX(14).Radius(18).Background(p.Secondary).
				Center().Gap(6).Margin(12, 0, 0, 0).Children(func() {
				ui.Icon(c, icons.Cpu).FontSize(13).Shrink(0).TextColor(p.MutedForeground)
				ui.Text(c, modelSummary).FontSize(12).FontWeight(500).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.PopoverForeground)
				if sc != nil {
					scoreHelp(c, sc)
				}
			})
		}
	})
}

func (s *State) teamCard(c *ui.Context, ctx *Context, team Team, scoped bool) {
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
	var activeChoice *MemberModel
	var activeModel Model
	var activeSave func(*MemberModel)
	if active != nil {
		activeChoice = s.MemberModels[active.ID]
		activeModels := controlModels(ctx, activeChoice)
		activeModel = s.controlModel(activeModels, activeChoice)
		if ctx.SaveTeamMemberModel != nil && team.ID != "default" {
			teamID, memberID := team.ID, active.ID
			activeSave = func(ch *MemberModel) { ctx.SaveTeamMemberModel(teamID, memberID, ch) }
		}
	}
	ui.Column(c.Key("team-card")).FillWidth().MinWidth(0).Padding(8, 8, 4, 8).AlignItems(ui.Center).Gap(4).Children(func() {
		if active != nil {
			s.cardFastToggle(c, activeModel, activeChoice, activeSave)
		}
		if ctx.EditTeam != nil && team.ID != "default" {
			ui.Row(c.Key("team-actions")).Absolute().Right(0).Top(0).Children(func() {
				kit.IconButton(c.Key("edit-group"), icons.Settings, i18n.T(c, "composer_edit_group"), 28, false).Radius(14).
					OnClick(func() {
						s.picker, s.settings = false, false
						ctx.EditTeam(team.ID)
					})
			})
		}
		if len(members) > 0 {
			ui.Row(c.Key("members")).FillWidth().PaddingX(30).Wrap().Center().Gap(6).Margin(0, 0, 8, 0).Children(func() {
				for _, m := range members {
					id := m.ID
					selected := active != nil && active.ID == id
					b := ui.ButtonBase(c.Key("member-"+id)).Label(m.Name).
						Size(42, 42).Shrink(0).Radius(21).Center().Cursor(ui.CursorPointer).AccessSelected(selected)
					if selected {
						b.Border(2, p.Primary)
					} else if b.Hovered() {
						b.Border(2, p.Border)
					}
					tip := m.Name
					if summary := s.memberModelSummary(c, ctx, m); summary != "" {
						tip += " · " + summary
					}
					kit.Tooltip(c, b, tip)
					b.Children(func() {
						drawn := kit.RoleAvatar(c, id, m.Avatar, 36)
						if !selected && !b.Hovered() {
							drawn.Opacity(0.55)
						}
					}).OnClick(func() { s.member = id })
				}
			})
		} else {
			ui.Box(c.Key("team-avatar-ring")).Padding(4).Radius(30).Background(p.Secondary).Margin(0, 0, 8, 0).Children(func() {
				teamAvatar(c, team, 52)
			})
		}
		if !scoped {
			kit.Ghost(c.Key("choose-execution"), team.Name, false).Height(32).PaddingX(12).Gap(4).Radius(16).MaxWidthPercent(100).Children(func() {
				ui.Text(c, team.Name).FontSize(16).FontWeight(600).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.PopoverForeground)
				ui.Icon(c, icons.ChevronRight).FontSize(13).Shrink(0).TextColor(p.MutedForeground)
			}).OnClick(func() {
				s.openUnifiedPicker(s.Chosen(ctx.Models), railTeams)
			})
		} else {
			ui.Text(c.Key("team-name"), team.Name).FontSize(16).FontWeight(600).SingleLine().Ellipsis("…").MaxWidthPercent(100).TextColor(p.PopoverForeground)
		}
		if active != nil {
			summary := s.memberModelSummary(c, ctx, *active)
			isLead := team.LeadID != "" && active.ID == team.LeadID
			ui.Row(c.Key("team-member-pill")).FillWidth().MinHeight(36).Padding(8, 14).Radius(16).Background(p.Secondary).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Margin(12, 0, 0, 0).Children(func() {
				ui.Row(c.Key("member-meta")).MinWidth(0).Shrink(1).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c.Key("member-name"), active.Name).FontSize(12).FontWeight(500).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.PopoverForeground)
					if isLead {
						ui.Text(c.Key("member-lead"), "· "+i18n.T(c, "composer_team_lead")).FontSize(12).FontWeight(500).SingleLine().Shrink(0).TextColor(p.Primary)
					}
				})
				if summary != "" {
					sc := measuredAt(activeModel, s.controlEffortName(c, activeModel, activeChoice))
					ui.Row(c.Key("member-model-wrap")).AlignItems(ui.Center).Gap(2).Shrink(0).Children(func() {
						ui.Text(c.Key("member-model"), summary).FontSize(12).SingleLine().Ellipsis("…").Shrink(0).MaxWidth(132).TextColor(p.MutedForeground)
						if sc != nil {
							scoreHelp(c, sc)
						}
					})
				}
			})
		}
	})
}

func noModels(c *ui.Context) {
	ui.Text(c, i18n.T(c, "composer_model_empty")).FontSize(14).Padding(8).TextColor(theme.Of(c).MutedForeground)
}

// mainPanel shows the model controls, effort slider and optional inherit reset.
func (s *State) mainPanel(c *ui.Context, m Model, choice *MemberModel, scoped, showInherit bool, onSave func(*MemberModel)) {
	p := theme.Of(c)
	effortIndex := s.controlEffort(choice)
	list := efforts(m)
	highest := len(list) > 1 && int(*effortIndex) == len(list)-1
	ui.Column(c.Key("controls")).FillWidth().Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
		if !scoped || len(list) > 0 || slices.ContainsFunc(m.Features, func(f Feature) bool { return len(f.Options) > 0 }) {
			ui.Box(c.Key("effort-row")).FillWidth().Height(28).Children(func() {
				ui.Row(c.Key("features")).Absolute().Left(0).Top(0).Height(28).Gap(4).AlignItems(ui.Center).Children(func() {
					s.features(c, m, choice, !scoped, onSave)
				})
				if !scoped || len(list) > 0 {
					effort := s.controlEffortName(c, m, choice)
					// The effort stays centered; its score's help mark follows it.
					ui.Row(c.Key("effort-label")).FillWidth().Height(28).Center().Gap(4).Children(func() {
						e := ui.Text(c.Key("effort"), effort).FontSize(16).SingleLine().TextColor(p.Primary)
						if highest {
							e.TextColor(p.Warning)
						}
						if sc := measuredAt(m, effort); sc != nil {
							scoreHelp(c, sc)
						}
					})
				}
				ui.Row(c.Key("reset-row")).Absolute().Right(0).Top(0).Height(28).AlignItems(ui.Center).Children(func() {
					resettable := len(list) > 0 && int(*effortIndex) != defaultEffort(m) || len(s.controlFeatures(choice)) > 0
					kit.IconButton(c.Key("reset"), icons.Restore, i18n.T(c, "composer_effort_reset"), 28, false).Radius(14).
						Disabled(!resettable).OnClick(func() {
						*effortIndex = float64(defaultEffort(m))
						s.setControlFeatures(choice, map[string]string{})
						if choice != nil && onSave != nil {
							onSave(choice)
						}
					})
				})
			})
		}
		kit.Ghost(c.Key("choose"), m.Name, false).Height(28).PaddingX(8).Gap(4).Radius(14).MaxWidthPercent(100).Children(func() {
			ui.Text(c, m.Name).FontSize(14).SingleLine().Shrink(1).MinWidth(0)
			ui.Icon(c, icons.ChevronRight).FontSize(12).TextColor(p.MutedForeground)
		}).OnClick(func() {
			s.layer, s.family = layerModels, m.Family
			s.switchingExecution = choice == nil
			// The picker opens on the chosen model's group, whatever was
			// folded the time before.
			s.open = map[string]bool{m.Provider: true}
			s.efforts = effortState{enter: true}
		})
	})
	if len(list) > 1 {
		slider := track(c, effortIndex, len(list), highest)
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
	if showUnsupported && !slices.ContainsFunc(m.Features, func(f Feature) bool { return f.ID == "speed" && len(f.Options) > 0 }) {
		kit.IconButton(c.Key("fast-unsupported"), icons.Zap, i18n.T(c, "composer_feature_fast_unsupported"), 28, false).
			Label(i18n.T(c, "composer_feature_fast")).Radius(14).Disabled(true)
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
			b := kit.IconButton(c.Key(f.ID), icon, tip, 28, set).Label(label).Radius(14)
			if set {
				// A chosen option is marked in the brand color, not the
				// ghost's faint fill alone.
				p := theme.Of(c)
				b.Background(p.Primary.Alpha(0.14)).TextColor(p.Primary)
			}
			b.AccessSelected(set).OnClick(func() {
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
		kit.MenuButton(c.Key(f.ID), s.menuID("feature-"+f.ID), func(b ui.Element) {
			kit.IconLook(c, b, icon, tip, "", 28, set).Label(label).Radius(14)
			if set {
				p := theme.Of(c)
				b.Background(p.Primary.Alpha(0.14)).TextColor(p.Primary)
			}
		}, func(menu *kit.Menu) {
			if menu.Item(i18n.T(c, "composer_feature_off")).Checked(!set).Chosen() {
				s.selectControlFeature(choice, f.ID, nil)
				if choice != nil && onSave != nil {
					onSave(choice)
				}
			}
			for _, o := range f.Options {
				if menu.Item(name(o)).Checked(set && o.ID == current).Chosen() {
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

// modelPicker is three columns: the families' rail under Back to the
// controls, a tile for each; the providers' groups of the rail's family,
// each folding its models under its name; and, a hairline apart, the efforts
// of the model last clicked or that the keys are on, of the chosen one until
// then. A model's row with efforts opens them, and an effort's row chooses
// the model at that effort; a model without efforts is chosen from its row.
// Up and Down move in a column, Right or Tab from the models to the efforts,
// Left or Shift+Tab back. The fill alone marks what is chosen
// (Palette.Selected); the rail filters by family only and a score opens
// nothing (AGENTS.md, Removed UI).
func (s *State) modelPicker(c *ui.Context, ctx *Context, models []Model, choice *MemberModel, onSave func(*MemberModel)) {
	p := theme.Of(c)
	e := &s.efforts
	if s.open == nil {
		s.open = map[string]bool{}
	}
	shown := func(m Model) bool { return s.family == "" || m.Family == s.family }
	var providers []string
	seen := map[string]bool{}
	for _, m := range models {
		if !shown(m) {
			continue
		}
		if !seen[m.Provider] {
			seen[m.Provider] = true
			providers = append(providers, m.Provider)
		}
	}
	// open_first: a list whose groups were neither opened nor folded shows
	// its first one open. A group the user folded has its entry, false, so
	// it stays folded, here and when the rail comes back to its family; the
	// reference opens the first group as the list is revealed and as the
	// family changes, never under a fold.
	if len(providers) > 0 && !slices.ContainsFunc(providers, func(pr string) bool { _, set := s.open[pr]; return set }) {
		s.open[providers[0]] = true
	}
	// The column's model: the one a row gave it, while that row is in the
	// list, else the chosen one.
	chosen := s.controlModel(models, choice)
	column := chosen
	for _, m := range models {
		if m.ID == e.model && shown(m) && s.open[m.Provider] {
			column = m
		}
	}
	e.model = column.ID
	line := func(key string) {
		ui.Box(c.Key(key)).Width(1).Shrink(0).Background(p.Border)
	}
	picker := ui.Row(c.Key("model-picker")).FillWidth().Grow(1).MinHeight(0).Gap(columnGap).AlignItems(ui.Stretch)
	picker.Children(func() {
		ui.Scroll(c.Key("families")).Width(railWidth).Shrink(0).Padding(railPad).Gap(4).Radius(p.Radius2xl()).Background(p.Secondary).
			Children(func() {
				kit.IconButton(c.Key("back"), icons.ArrowLeft, i18n.T(c, "composer_model_settings"), railTile, false).Radius(p.RadiusLg).
					OnClick(func() { s.layer, s.switchingExecution = layerMain, false })
				railTileBtn := func(id, label string, icon *ui.SVG) {
					selected := s.family == id
					b := ui.ButtonBase(c.Key("family-"+id)).Label(label).Size(railTile, railTile).Radius(p.RadiusLg).Center().
						Cursor(ui.CursorPointer).AccessSelected(selected).TextColor(p.MutedForeground)
					kit.Tooltip(c, b, label)
					switch {
					case selected || b.Pressed():
						b.Background(p.Selected()).TextColor(p.Foreground)
					case b.Hovered():
						b.Background(p.Hover)
					}
					b.Children(func() { ui.Icon(c, icon).FontSize(railIcon) }).
						OnClick(func() { s.family, e.model = id, "" })
				}
				for _, f := range ctx.Families {
					railTileBtn(f.ID, i18n.T(c, f.Label), f.Icon)
				}
				if choice == nil && ctx.FixedRecipient == (FixedRecipient{}) && !ctx.DiscussionOnly && (len(ctx.Roles) > 0 || len(ctx.Teams) > 0) {
					ui.Box(c.Key("rail-sep")).FillWidth().Height(1).Margin(2, 0).Background(p.Border).Shrink(0)
					if len(ctx.Roles) > 0 {
						railTileBtn(railBots, i18n.T(c, "composer_rail_bots"), icons.Bot)
					}
					if len(ctx.Teams) > 0 {
						railTileBtn(railTeams, i18n.T(c, "composer_rail_groups"), icons.Users)
					}
				}
			})
		if s.family == railBots {
			ui.Scroll(c.Key("bots-list")).Grow(1).MinWidth(0).MaxHeight(panelHeight).Gap(2).FocusGroup(ui.Vertical).Children(func() {
				for _, r := range ctx.Roles {
					role := r
					row := rowLook(c, ui.ButtonBase(c.Key("bot-"+role.ID)).Label(role.Name), s.Role == role.ID && s.Team == "")
					row.Children(func() {
						kit.RoleAvatar(c, role.ID, role.Avatar, 20).Shrink(0)
						ui.Text(c, role.Name).FontSize(14).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
						if role.ModelSummary != "" {
							ui.Text(c, role.ModelSummary).FontSize(12).SingleLine().Ellipsis("…").MaxWidth(110).Shrink(0).TextColor(p.MutedForeground)
						}
					}).OnClick(func() {
						if s.SelectRole != nil && !s.SelectRole(role.ID) {
							return
						}
						s.Role, s.Team, s.member, s.layer, s.switchingExecution = role.ID, "", "", layerMain, false
						s.MemberModels = nil
					})
				}
			})
			return
		}
		if s.family == railTeams {
			ui.Scroll(c.Key("teams-list")).Grow(1).MinWidth(0).MaxHeight(panelHeight).Gap(2).FocusGroup(ui.Vertical).Children(func() {
				for _, t := range ctx.Teams {
					tm := t
					row := rowLook(c, ui.ButtonBase(c.Key("team-"+tm.ID)).Label(tm.Name), s.Team == tm.ID)
					row.Children(func() {
						teamAvatar(c, tm, 20).Shrink(0)
						ui.Text(c, tm.Name).FontSize(14).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
						if len(tm.Members) > 0 {
							ui.Textf(c, "%d", len(tm.Members)).FontSize(12).Shrink(0).TextColor(p.MutedForeground)
						}
					}).OnClick(func() {
						if s.SelectTeam != nil {
							if !s.SelectTeam(tm.ID) {
								return
							}
						} else if s.Team != tm.ID {
							s.MemberModels = nil
						}
						s.Team, s.Role, s.member, s.layer, s.switchingExecution = tm.ID, "", "", layerMain, false
					})
				}
			})
			return
		}
		rows := map[string]ui.Element{}
		var first ui.Element
		list := ui.Scroll(c.Key("groups")).Grow(1).MinWidth(0).MaxHeight(panelHeight).FocusGroup(ui.Vertical)
		list.Children(func() {
			if len(providers) == 0 {
				noModels(c)
				return
			}
			for i, pr := range providers {
				open := s.open[pr]
				// A group's name folds and unfolds its models, by a click,
				// Enter or Space: a disclosure, expanded while they show,
				// its chevron down then and to the right while folded. The
				// fold is kept in s.open, false for a folded group.
				group := ui.ButtonBase(c.Key("group-"+pr)).Role(ui.RoleDisclosure).Label(pr).FillWidth().Height(32).Shrink(0).Padding(0, 14, 0, 8).Gap(4).Radius(p.RadiusLg).AlignItems(ui.Center).
					Justify(ui.SpaceBetween).Expanded(open).Cursor(ui.CursorPointer).TextColor(p.MutedForeground)
				if group.Hovered() {
					group.Background(p.Hover)
				}
				group.Children(func() {
					ui.Text(c, pr).FontSize(14).LineHeight(20.0 / 14).SingleLine()
					chevron := icons.ChevronRight
					if open {
						chevron = icons.ChevronDown
					}
					ui.Icon(c, chevron).FontSize(12)
				}).OnClick(func() { s.open[pr], e.model = !open, "" })
				if i == 0 {
					first = group
				}
				if !open {
					continue
				}
				for _, m := range models {
					if m.Provider == pr && shown(m) {
						rows[m.ID] = s.modelRow(c, ctx, m, chosen, choice, onSave).Padding(0, rowPad, 0, 20)
					}
				}
			}
		})
		// The picker opens with the focus on the chosen model's row, so the
		// keys move from it.
		if row, ok := rows[chosen.ID]; ok && e.enter {
			row.Focus()
		}
		e.enter = false
		// The focus takes the column as it comes to a row; the pointer only
		// by a click on one.
		focused := ""
		for id, row := range rows {
			if row.Focused() {
				if focused = id; e.focused != id {
					e.model = id
				}
			}
		}
		e.focused = focused
		for _, m := range models {
			if m.ID == e.model {
				column = m
			}
		}
		levels := efforts(column)
		// Right and Tab go to the efforts, where there are any; Left comes
		// back to the model they are of.
		right, tab := false, false
		if len(levels) > 0 {
			right, tab = list.Shortcut(0, ui.KeyRight), list.Shortcut(0, ui.KeyTab)
		}
		row, listed := rows[column.ID]
		// The column's model stays marked while the pointer or the focus is
		// in the column.
		if listed && column.ID != chosen.ID && !row.Pressed() {
			row.Background(p.Hover)
		}
		switch {
		case !e.back:
		case listed:
			row.Focus()
		case len(providers) > 0:
			// The chosen model is not in the list: its first group.
			first.Focus()
		}
		e.back = false
		if len(levels) > 0 || ctx.FixedRecipient == (FixedRecipient{}) {
			line("effort-line")
			s.effortColumn(c, ctx, column, chosen, choice, right || tab || e.open, onSave)
		}
		e.open = false
	})
}

// rowPad is a picker row's padding at each end: its score ends there.
const rowPad = 8

// rowLook is a row of the picker, a model's or an effort's: 32 high, its
// content from rowPad. The chosen one is told by its fill alone, the
// neutral Palette.Selected, with no check; assistive technology has it as
// selected.
func rowLook(c *ui.Context, b ui.Element, selected bool) ui.Element {
	p := theme.Of(c)
	b.FillWidth().MinWidth(0).Height(32).Shrink(0).PaddingX(rowPad).Gap(8).Radius(p.RadiusLg).Justify(ui.Start).
		Cursor(ui.CursorPointer).AccessSelected(selected).TextColor(p.PopoverForeground)
	if b.Pressed() || selected {
		b.Background(p.Selected())
	}
	return b
}

// score is a row's last child: the score in the monospace font, muted, its
// digits ending at the row's padding. It is text alone: nothing opens
// over it (AGENTS.md, Removed UI).
func score(c *ui.Context, sc *Score) ui.Element {
	return ui.Text(c, fmt.Sprintf("%.1f", sc.Overall)).Font("monospace").FontSize(14).SingleLine().Shrink(0).
		TextColor(theme.Of(c).MutedForeground)
}

// modelRow is a model of a group: its name and, at the row's end, its
// score alone, with no capability marks (AGENTS.md, Removed UI). It opens
// the model's efforts to choose from, or chooses a model that has none.
func (s *State) modelRow(c *ui.Context, ctx *Context, m, chosen Model, choice *MemberModel, onSave func(*MemberModel)) ui.Element {
	b := rowLook(c, ui.ButtonBase(c.Key(m.ID)).Label(m.Name), m.ID == chosen.ID)
	b.Children(func() {
		ui.Text(c, m.Name).FontSize(14).LineHeight(20.0 / 14).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if m.Score != nil {
			score(c, m.Score)
		}
	}).OnClick(func() {
		if len(efforts(m)) == 0 {
			s.pick(ctx, m, 0, choice, onSave)
			return
		}
		s.efforts.model, s.efforts.open = m.ID, true
	})
	return b
}

// carried is the effort its column checks for a model: the chosen model's
// current effort, else another model's first.
func (s *State) carried(m, chosen Model, choice *MemberModel) int {
	list := efforts(m)
	if len(list) == 0 || m.ID != chosen.ID {
		return 0
	}
	return min(max(int(*s.controlEffort(choice)), 0), len(list)-1)
}

// effortColumn is the efforts of a model under their heading, as high and as
// muted as a group's name (kit.ModelColumnHeading), rows as the models' are:
// the level and, at the row's end, the score measured at it.
// The chosen effort is filled and selected. In the full picker, a model
// without efforts has a muted line so the column keeps its place. focus gives
// the selected row the keyboard focus.
func (s *State) effortColumn(c *ui.Context, ctx *Context, m, chosen Model, choice *MemberModel, focus bool, onSave func(*MemberModel)) {
	p := theme.Of(c)
	name := i18n.T(c, "composer_effort")
	list := efforts(m)
	current := s.carried(m, chosen, choice)
	// It scrolls, as the models do: a model declares as many levels as it
	// has.
	var column ui.Element
	ui.Column(c.Key("effort-column")).Width(effortWidth).Shrink(0).Children(func() {
		kit.ModelColumnHeading(c, i18n.T(c, "model_effort"))
		column = ui.Scroll(c.Key("efforts")).FillWidth().Grow(1).MinHeight(0).Role(ui.RoleListBox).Label(name).FocusGroup(ui.Vertical)
	})
	column.Children(func() {
		if len(list) == 0 {
			ui.Text(c.Key("none"), i18n.T(c, "composer_effort_unavailable")).FontSize(14).LineHeight(20.0/14).
				Padding(6, 8).TextColor(p.MutedForeground)
			return
		}
		for i, level := range list {
			selected := i == current
			b := rowLook(c, ui.ButtonBase(c.Key("effort-"+level)).Label(level).Role(ui.RoleOption), selected)
			if b.Hovered() && !selected && !b.Pressed() {
				b.Background(p.Hover)
			}
			if focus && selected {
				b.Focus()
			}
			b.Children(func() {
				ui.Text(c, level).FontSize(14).LineHeight(20.0 / 14).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				measured := m.Score
				if at, ok := m.Scores[level]; ok {
					measured = at
				}
				if measured != nil && measured.Tested == level {
					score(c, measured)
				}
			}).OnClick(func() { s.pick(ctx, m, i, choice, onSave) })
		}
	})
	if column.Shortcut(0, ui.KeyLeft) {
		s.efforts.back = true
	}
}

// pick chooses a model at an effort and goes back to the controls.
func (s *State) pick(ctx *Context, m Model, effort int, choice *MemberModel, onSave func(*MemberModel)) {
	if choice != nil {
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
	s.layer, s.switchingExecution, s.efforts = layerMain, false, effortState{}
}
