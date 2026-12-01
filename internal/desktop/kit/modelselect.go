package kit

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ModelSelect is the one control that chooses a model outside the composer:
// in the settings pages and in the forms and views of packages. It is a
// select's trigger over a popover of its own, since a Menu has neither
// groups with a mark, a query, nor more columns: as the composer's picker,
// the brands' rail where the models come from more than one, the models
// under their providers, each group folding under its name, and beside them
// the efforts of the model the keys are on, of the chosen one until then. The rows are the composer picker's: 32 high,
// the chosen one told by the neutral Palette.Selected alone, a score and
// nothing else at a row's end (AGENTS.md, Removed UI).

// ModelFeatureOption is one selectable option of a model feature (e.g. Fast / Ultrafast).
type ModelFeatureOption struct {
	ID, Name string
}

// ModelOption is a model a ModelSelect offers.
type ModelOption struct {
	// ID is what the call site stores; Name is what the user reads.
	ID, Name string
	// Provider heads the model's group; models without one come first,
	// under no heading. Mark is the provider's mark (icons.Brand), and
	// without one the provider's initial stands for it.
	Provider string
	Mark     *ui.SVG
	// Brand is the family the rail files the model under, an icons.Brand
	// name ("openai", "anthropic"); BrandName labels its tile, by the
	// "provider_" key of Brand without one. A tile's mark is the brand's,
	// else the generic one.
	Brand, BrandName string
	// Efforts are the levels the model takes, none for a model without
	// reasoning; DefaultEffort is the one it starts at.
	Efforts       []string
	DefaultEffort string
	// SpeedOptions are the model's supported speed feature options (e.g. fast, ultrafast).
	SpeedOptions []ModelFeatureOption
	// Score is the model's measured fit, 0 when unmeasured.
	Score float64
}

// RoleOption is a Bot selectable in ModelSelect when Roles is populated.
type RoleOption struct {
	ID, Name, Summary, Avatar string
}

// TeamOption is a group chat selectable in ModelSelect when Teams is populated.
type TeamOption struct {
	ID, Name, Summary, Avatar string
	Members                   []string
}

// ModelSelectProps is what a ModelSelect shows and reports.
type ModelSelectProps struct {
	// Label names the control for assistive technology; Placeholder shows,
	// muted, while no model is chosen and there is no None.
	Label, Placeholder string
	// None labels the choice of no model (Model ""), the list's first row,
	// as a role inheriting the conversation's model; "" offers none.
	None   string
	Models []ModelOption
	// Roles and Teams optionally add Bots and Group chats tabs to the left
	// rail so callers such as schedules can pick a Bot or group in the same
	// picker while pure model fields leave them nil.
	Roles        []RoleOption
	Teams        []TeamOption
	SelectedRole string
	SelectedTeam string
	OnSelectRole func(id string)
	OnSelectTeam func(id string)
	// Model and Effort are the chosen ones. AutoEffort labels the effort
	// "" as the first of a model's efforts; "" offers none.
	Model, Effort string
	AutoEffort    string
	// Speed is the selected speed feature value ("" for off/inherit, "off" when
	// AutoSpeed is set and explicitly off, "fast", "ultrafast").
	// When OnSpeedChange is non-nil and the focused model declares SpeedOptions,
	// the right parameter column offers Fast selection beneath Efforts.
	Speed         string
	AutoSpeed     string
	OnSpeedChange func(speed string)
	// Stored names a chosen model that is not among Models, as one whose
	// provider was removed: the trigger shows it muted, with a warning.
	// Without it the model's ID after its provider's stands for it.
	Stored string
	// Unavailable says why the chosen model cannot run: the trigger then
	// shows it as it shows one that is not among Models, and tells why in
	// its tooltip and its description.
	Unavailable string
	// ReadOnly shows the choice without opening.
	Disabled, ReadOnly bool
	// OnChange reports another model or effort chosen. A model is chosen at
	// the effort chosen now where it has that one, else at Auto where the
	// control offers it, else at the model's default.
	OnChange func(model, effort string)
}

const (
	// modelPanelWidth is the least width of the models' column, the
	// popover taking its trigger's width where that is wider; modelEffortWidth is the efforts'
	// column, a hairline in a gap of modelColumnGap on each side before it.
	modelPanelWidth  = 320
	modelEffortWidth = 132
	modelColumnGap   = 6
	// modelListHeight is ten rows: longer lists scroll.
	modelListHeight = 340
	// modelSearchAt is how many models a list has before it gets a query.
	modelSearchAt  = 8
	modelRowHeight = 32
	// The brands' rail, as the composer picker's: tiles of modelRailTile
	// with modelRailPad around them.
	modelRailTile  = 32
	modelRailPad   = 6
	modelRailWidth = modelRailTile + 2*modelRailPad
)

// modelSelectState is what a ModelSelect keeps while it shows.
type modelSelectState struct {
	open  bool
	query string
	// cursor is the model whose efforts show: the one the keys were on
	// last or that was chosen in this popover, "" for the chosen one.
	cursor string
	// column tells that the efforts show, which widens the popover.
	column bool
	// enter gives the chosen row the focus as the popover opens, and
	// efforts gives it to the effort a model was just chosen at.
	enter, efforts bool
	// brand is the rail's filter, "" for all, "__roles__" for Bots, "__teams__"
	// for groups; expanded tracks provider groups explicitly opened (default
	// folded except the chosen model's provider).
	brand    string
	expanded map[string]bool
	// rail tells that the brands' rail shows, which widens the popover.
	rail bool
}

const (
	modelRailRoles = "__roles__"
	modelRailTeams = "__teams__"
)

type modelSelectKey struct{}

// ModelSelect draws the control in c and returns its trigger, for the call
// site to size as it sizes a select.
func ModelSelect(c *ui.Context, o ModelSelectProps) ui.Element {
	p := theme.Of(c)
	b := ui.ButtonBase(c)
	st := ui.Local(b, modelSelectKey{}, func() modelSelectState { return modelSelectState{} })
	chosen, listed := o.find(o.Model)
	var chosenRole *RoleOption
	if o.SelectedRole != "" {
		for i := range o.Roles {
			if o.Roles[i].ID == o.SelectedRole {
				chosenRole = &o.Roles[i]
				break
			}
		}
	}
	var chosenTeam *TeamOption
	if o.SelectedTeam != "" {
		for i := range o.Teams {
			if o.Teams[i].ID == o.SelectedTeam {
				chosenTeam = &o.Teams[i]
				break
			}
		}
	}
	name, effort := chosen.Name, ""
	switch {
	case chosenRole != nil:
		name = chosenRole.Name
	case chosenTeam != nil:
		name = chosenTeam.Name
	case o.Model == "":
		name = o.None
	case !listed:
		if name = o.Stored; name == "" {
			name = o.Model[strings.LastIndex(o.Model, "/")+1:]
		}
	case slices.Contains(chosen.Efforts, o.Effort):
		effort = o.Effort
	}
	value := name
	if effort != "" {
		value += " · " + effort
	}
	warned := chosenRole == nil && chosenTeam == nil && o.Model != "" && (!listed || o.Unavailable != "")
	selectFrame(c, b.Label(o.Label).Value(value).Disabled(o.Disabled).HasPopup(ui.PopupListBox).Expanded(st.open))
	if o.ReadOnly {
		b.Cursor(ui.CursorDefault)
	}
	if warned {
		Tooltip(c, b, o.Unavailable)
	}
	b.Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			text := func(s string) ui.Element {
				return ui.Text(c, s).FontSize(14).SingleLine().Shrink(1).MinWidth(0)
			}
			switch {
			case chosenRole != nil:
				RoleAvatar(c, chosenRole.ID, chosenRole.Avatar, 16)
				text(name)
			case chosenTeam != nil:
				SquadAvatar(c, chosenTeam.ID, chosenTeam.Members, 16)
				text(name)
			case name == "":
				text(o.Placeholder).TextColor(p.MutedForeground)
			case o.Model == "":
				text(name)
			case warned:
				ui.Icon(c, icons.TriangleAlert).FontSize(14).Shrink(0).TextColor(p.Warning)
				text(name).TextColor(p.MutedForeground)
			default:
				modelMark(c, chosen, 16, p.Foreground)
				text(name)
				if effort != "" {
					ui.Text(c, effort).FontSize(14).SingleLine().Shrink(0).TextColor(p.MutedForeground)
				}
				if o.OnSpeedChange != nil && o.Speed != "" && o.Speed != "off" && len(chosen.SpeedOptions) > 0 {
					zap := icons.Zap
					if o.Speed == "ultrafast" {
						zap = icons.ZapDouble
					}
					ui.Icon(c, zap).FontSize(13).Shrink(0).TextColor(p.Primary)
				}
			}
		})
		if !o.ReadOnly {
			selectChevron(c, st.open)
		}
	}).OnClick(func() {
		if o.ReadOnly {
			return
		}
		expanded := map[string]bool{}
		if o.Model != "" && listed && chosen.Provider != "" {
			expanded[chosen.Provider] = true
		}
		brand := ""
		if chosenRole != nil {
			brand = modelRailRoles
		} else if chosenTeam != nil {
			brand = modelRailTeams
		}
		*st = modelSelectState{open: !st.open, enter: true, brand: brand, expanded: expanded}
	})
	panel := Popover(c, b, &st.open, func() { o.panel(c, st, chosen, listed) })
	if panel != (ui.Element{}) {
		// The popover is as wide as its trigger, the field it drops from,
		// where that holds the models beside the rail and the efforts. A
		// narrower trigger widens it by them, so the models keep their
		// width as the efforts come and go.
		width := max(modelPanelWidth, b.Bounds().W)
		var beside float32
		if st.column {
			beside += modelEffortWidth + 2*modelColumnGap + 1
		}
		if st.rail {
			beside += modelRailWidth + modelColumnGap
		}
		if width < modelPanelWidth+beside {
			width += beside
		}
		window, _ := c.Size()
		Snapped(panel.Padding(6).Width(min(width, window-16)))
	}
	return b
}

// ModelsOffered are the models named ids, in their order, as a field that
// stores a model alone offers them: each as known has it without its
// efforts, and one known has not under the model part of its id.
func ModelsOffered(known []ModelOption, ids []string) []ModelOption {
	offered := make([]ModelOption, 0, len(ids))
	for _, id := range ids {
		model := ModelOption{ID: id, Name: id[strings.LastIndex(id, "/")+1:]}
		if at := slices.IndexFunc(known, func(m ModelOption) bool { return m.ID == id }); at >= 0 {
			model = known[at]
			model.Efforts, model.DefaultEffort = nil, ""
		}
		offered = append(offered, model)
	}
	return offered
}

// find returns the offered model named id.
func (o ModelSelectProps) find(id string) (ModelOption, bool) {
	for _, m := range o.Models {
		if m.ID == id && id != "" {
			return m, true
		}
	}
	return ModelOption{}, false
}

// carried is the effort a model is chosen at from its row, the one its
// column fills: the chosen model's own, else the effort chosen now where
// the model has it, else Auto where the control offers it, else the
// model's default, or its middle one.
func (o ModelSelectProps) carried(m ModelOption) string {
	switch {
	case len(m.Efforts) == 0:
		return ""
	case m.ID == o.Model && (slices.Contains(m.Efforts, o.Effort) || o.Effort == "" && o.AutoEffort != ""):
		return o.Effort
	case m.ID != o.Model && slices.Contains(m.Efforts, o.Effort):
		return o.Effort
	case o.AutoEffort != "":
		return ""
	case slices.Contains(m.Efforts, m.DefaultEffort):
		return m.DefaultEffort
	}
	return m.Efforts[len(m.Efforts)/2]
}

// modelMark is a provider's mark size across in color: its brand mark, or
// its name's initial in a tile where it has none. A model without a
// provider has no mark.
func modelMark(c *ui.Context, m ModelOption, size float32, color ui.Color) {
	if m.Mark != nil {
		ui.Icon(c, m.Mark).FontSize(size).Shrink(0).TextColor(color)
		return
	}
	initial := []rune(strings.TrimSpace(m.Provider))
	if len(initial) == 0 {
		return
	}
	ui.Row(c).Size(size, size).Shrink(0).Radius(4).Center().Background(theme.Of(c).Secondary).Children(func() {
		ui.Text(c, string(unicode.ToUpper(initial[0]))).FontSize(size * 0.62).FontWeight(600).SingleLine().TextColor(color)
	})
}

// modelRow is a row of the popover, a model's or an effort's, as the
// composer picker's: 32 high, the chosen one filled with the neutral
// Palette.Selected and selected for assistive technology, with no check.
func modelRow(c *ui.Context, key any, label string, selected bool, content func()) ui.Element {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key(key)).Label(label).Role(ui.RoleOption).AccessSelected(selected).FillWidth().MinWidth(0).
		Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).Justify(ui.Start).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).TextColor(p.PopoverForeground)
	switch {
	case selected || b.Pressed():
		b.Background(p.Selected())
	case b.Hovered():
		b.Background(p.Hover)
	}
	return b.Children(func() {
		ui.Text(c, label).FontSize(14).LineHeight(20.0 / 14).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if content != nil {
			content()
		}
	})
}

// ModelColumnHeading heads a column of model choices: a row's height, its
// text as muted as a provider group's name and as large, the efforts'
// column's in both pickers.
func ModelColumnHeading(c *ui.Context, text string) ui.Element {
	return ui.Row(c.Key("heading")).FillWidth().Height(modelRowHeight).Shrink(0).PaddingX(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(14).LineHeight(20.0 / 14).SingleLine().Shrink(1).MinWidth(0).TextColor(theme.Of(c).MutedForeground)
	})
}

// rail is the brands' tiles, All first, as the composer picker's families:
// a brand's mark in a rounded square, filled as a chosen row while it is the
// filter, named by its tooltip.
func (o ModelSelectProps) rail(c *ui.Context, st *modelSelectState, brands []ModelOption) {
	p := theme.Of(c)
	ui.Scroll(c.Key("brands")).Width(modelRailWidth).Shrink(0).MaxHeight(modelListHeight).Padding(modelRailPad).Gap(4).
		Radius(p.Radius2xl()).Background(p.Secondary).Role(ui.RoleListBox).Label(i18n.T(c, "provider_type")).Children(func() {
		tile := func(id, label string, mark *ui.SVG) {
			selected := st.brand == id
			b := ui.ButtonBase(c.Key("brand-"+id)).Label(label).Role(ui.RoleOption).AccessSelected(selected).
				Size(modelRailTile, modelRailTile).Shrink(0).Radius(p.RadiusLg).Center().Cursor(ui.CursorPointer).TextColor(p.MutedForeground)
			Tooltip(c, b, label)
			switch {
			case selected || b.Pressed():
				b.Background(p.Selected()).TextColor(p.Foreground)
			case b.Hovered():
				b.Background(p.Hover)
			}
			b.Children(func() { ui.Icon(c, mark).FontSize(18) }).OnClick(func() {
				st.brand, st.cursor = id, ""
				if id != "" && id != modelRailRoles && id != modelRailTeams {
					if st.expanded == nil {
						st.expanded = map[string]bool{}
					}
					for _, m := range o.Models {
						if m.Brand == id && m.Provider != "" {
							st.expanded[m.Provider] = true
						}
					}
				}
			})
		}
		tile("", i18n.T(c, "provider_all"), icons.Settings2)
		for _, m := range brands {
			label := m.BrandName
			if label == "" {
				if label = i18n.T(c, "provider_"+m.Brand); label == "provider_"+m.Brand {
					label = m.Brand
				}
			}
			mark := icons.Brand(m.Brand)
			if mark == nil {
				mark = icons.Settings2
			}
			tile(m.Brand, label, mark)
		}
		if len(o.Roles) > 0 || len(o.Teams) > 0 {
			ui.Box(c.Key("rail-sep")).FillWidth().Height(1).Margin(2, 0).Background(p.Border).Shrink(0)
			if len(o.Roles) > 0 {
				tile(modelRailRoles, i18n.T(c, "composer_rail_bots"), icons.Bot)
			}
			if len(o.Teams) > 0 {
				tile(modelRailTeams, i18n.T(c, "composer_rail_groups"), icons.Users)
			}
		}
	})
}

// panel is the popover's content: the query over a list of many models,
// then the models and, a hairline apart, the efforts of the one the keys
// are on or that is chosen, where it has any. Up and Down move in a
// column, Right or Tab from the models to the efforts, Left back; Enter
// chooses, in the query the first match.
func (o ModelSelectProps) panel(c *ui.Context, st *modelSelectState, chosen ModelOption, listed bool) {
	p := theme.Of(c)
	change := func(model, effort string) {
		if o.OnChange != nil && (model != o.Model || effort != o.Effort) {
			o.OnChange(model, effort)
		}
	}
	// A model's row chooses it and closes, or leaves its efforts to choose.
	choose := func(m ModelOption) {
		if m.ID != o.Model {
			change(m.ID, o.carried(m))
		}
		st.cursor = m.ID
		if st.efforts = len(m.Efforts) > 0; !st.efforts {
			st.open = false
		}
	}
	query := strings.ToLower(strings.TrimSpace(st.query))
	// The rail shows where the models come from more than one brand.
	var brands []ModelOption
	for _, m := range o.Models {
		if m.Brand != "" && !slices.ContainsFunc(brands, func(b ModelOption) bool { return b.Brand == m.Brand }) {
			brands = append(brands, m)
		}
	}
	if st.rail = len(brands) > 1 || len(o.Roles) > 0 || len(o.Teams) > 0; !st.rail {
		st.brand = ""
	}
	if st.expanded == nil {
		st.expanded = map[string]bool{}
		if o.Model != "" && listed && chosen.Provider != "" {
			st.expanded[chosen.Provider] = true
		}
	}
	var shown []ModelOption
	var firstRoleID, firstTeamID string
	var providers []string
	switch st.brand {
	case modelRailRoles:
		for _, role := range o.Roles {
			if query != "" && !strings.Contains(strings.ToLower(role.Name+" "+role.Summary), query) {
				continue
			}
			firstRoleID = role.ID
			break
		}
	case modelRailTeams:
		for _, team := range o.Teams {
			if query != "" && !strings.Contains(strings.ToLower(team.Name+" "+team.Summary), query) {
				continue
			}
			firstTeamID = team.ID
			break
		}
	default:
		for _, m := range o.Models {
			if query != "" && !strings.Contains(strings.ToLower(m.Name+" "+m.Provider), query) || st.brand != "" && m.Brand != st.brand {
				continue
			}
			shown = append(shown, m)
			if !slices.Contains(providers, m.Provider) {
				providers = append(providers, m.Provider)
			}
		}
	}
	// The models without a provider come first, under no heading.
	slices.SortStableFunc(providers, func(a, b string) int {
		if (a == "") != (b == "") && a == "" {
			return -1
		} else if (a == "") != (b == "") {
			return 1
		}
		return 0
	})
	ui.Column(c.Key("model-select")).FillWidth().Gap(6).Children(func() {
		var field ui.Element
		searched := len(o.Models) > modelSearchAt || len(o.Roles) > modelSearchAt || len(o.Teams) > modelSearchAt
		ui.Row(c.Key("columns")).FillWidth().Gap(modelColumnGap).AlignItems(ui.Stretch).Children(func() {
			if st.rail {
				// The rail's own tiles set it apart from the models: no rule.
				o.rail(c, st, brands)
			}
			rows := map[string]ui.Element{}
			var first ui.Element
			// The query heads the models it filters, not the whole popover:
			// the rail and the efforts beside them take no part in it.
			var list ui.Element
			ui.Column(c.Key("model-column")).Grow(1).Basis(0).MinWidth(0).Gap(6).Children(func() {
				if searched {
					label := i18n.T(c, "search")
					field = ui.SearchField(c.Key("query"), &st.query).Label(label).Placeholder(label).Radius(999).FillWidth().AutoFocus()
					if field.Submitted() {
						switch {
						case st.brand == modelRailRoles && firstRoleID != "":
							if o.OnSelectRole != nil {
								o.OnSelectRole(firstRoleID)
							}
							st.open = false
						case st.brand == modelRailTeams && firstTeamID != "":
							if o.OnSelectTeam != nil {
								o.OnSelectTeam(firstTeamID)
							}
							st.open = false
						case len(shown) > 0:
							choose(shown[0])
						}
					}
				}
				height := float32(modelListHeight)
				if searched {
					height -= field.Bounds().H + 6
				}
				list = ui.Scroll(c.Key("models")).FillWidth().MinWidth(0).MaxHeight(height).Gap(2).
					Role(ui.RoleListBox).Label(o.Label).FocusGroup(ui.Vertical)
			})
			list.Children(func() {
				if st.brand == modelRailRoles {
					matched := 0
					for _, role := range o.Roles {
						if query != "" && !strings.Contains(strings.ToLower(role.Name+" "+role.Summary), query) {
							continue
						}
						matched++
						r := role
						row := ui.ButtonBase(c.Key("role-"+r.ID)).Label(r.Name).Role(ui.RoleOption).AccessSelected(r.ID == o.SelectedRole).
							FillWidth().MinWidth(0).Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).
							AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.Foreground)
						switch {
						case r.ID == o.SelectedRole:
							row.Background(p.Selected())
						case row.Pressed():
							row.Background(p.Active)
						case row.Hovered():
							row.Background(p.Hover)
						}
						row.Children(func() {
							RoleAvatar(c, r.ID, r.Avatar, 18)
							ui.Text(c, r.Name).FontSize(14).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
							if r.Summary != "" {
								ui.Text(c, r.Summary).FontSize(12).SingleLine().Ellipsis("…").MaxWidth(110).Shrink(0).TextColor(p.MutedForeground)
							}
						}).OnClick(func() {
							if o.OnSelectRole != nil {
								o.OnSelectRole(r.ID)
							}
							st.open = false
						})
						if first == (ui.Element{}) {
							first = row
						}
					}
					if matched == 0 {
						ui.Text(c, i18n.T(c, "composer_model_empty")).FontSize(14).LineHeight(20.0/14).Padding(6, 8).TextColor(p.MutedForeground)
					}
					return
				}
				if st.brand == modelRailTeams {
					matched := 0
					for _, team := range o.Teams {
						if query != "" && !strings.Contains(strings.ToLower(team.Name+" "+team.Summary), query) {
							continue
						}
						matched++
						tm := team
						row := ui.ButtonBase(c.Key("team-"+tm.ID)).Label(tm.Name).Role(ui.RoleOption).AccessSelected(tm.ID == o.SelectedTeam).
							FillWidth().MinWidth(0).Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).
							AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.Foreground)
						switch {
						case tm.ID == o.SelectedTeam:
							row.Background(p.Selected())
						case row.Pressed():
							row.Background(p.Active)
						case row.Hovered():
							row.Background(p.Hover)
						}
						row.Children(func() {
							SquadAvatar(c, tm.ID, tm.Members, 18)
							ui.Text(c, tm.Name).FontSize(14).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
							if tm.Summary != "" {
								ui.Text(c, tm.Summary).FontSize(12).SingleLine().Ellipsis("…").MaxWidth(110).Shrink(0).TextColor(p.MutedForeground)
							}
						}).OnClick(func() {
							if o.OnSelectTeam != nil {
								o.OnSelectTeam(tm.ID)
							}
							st.open = false
						})
						if first == (ui.Element{}) {
							first = row
						}
					}
					if matched == 0 {
						ui.Text(c, i18n.T(c, "composer_model_empty")).FontSize(14).LineHeight(20.0/14).Padding(6, 8).TextColor(p.MutedForeground)
					}
					return
				}
				if o.None != "" && query == "" {
					first = modelRow(c, "none", o.None, o.Model == "" && o.SelectedRole == "" && o.SelectedTeam == "", nil).OnClick(func() {
						change("", "")
						st.open = false
					})
					rows[""] = first
				}
				if len(shown) == 0 && first == (ui.Element{}) {
					ui.Text(c, i18n.T(c, "composer_model_empty")).FontSize(14).LineHeight(20.0/14).Padding(6, 8).TextColor(p.MutedForeground)
				}
				for i, provider := range providers {
					// A provider's name heads its models at the rows' size,
					// and folds and unfolds them, by a click, Enter or Space:
					// providers start folded except the chosen model's provider,
					// and a query shows every match.
					open := provider == "" || query != "" || st.expanded[provider]
					if provider != "" {
						if i > 0 || first != (ui.Element{}) {
							ui.Box(c.Key("gap-" + provider)).Height(4).Shrink(0)
						}
						group := ui.ButtonBase(c.Key("provider-" + provider)).Role(ui.RoleDisclosure).Label(provider).Expanded(open).
							FillWidth().MinWidth(0).Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).
							AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.MutedForeground)
						if group.Hovered() {
							group.Background(p.Hover)
						}
						group.Children(func() {
							for _, m := range shown {
								if m.Provider == provider {
									modelMark(c, m, 16, p.MutedForeground)
									break
								}
							}
							ui.Text(c, provider).FontSize(14).LineHeight(20.0 / 14).SingleLine().Grow(1).Shrink(1).MinWidth(0)
							chevron := icons.ChevronRight
							if open {
								chevron = icons.ChevronDown
							}
							ui.Icon(c, chevron).FontSize(14).Shrink(0)
						})
						if query == "" {
							group.OnClick(func() { st.expanded[provider] = !open })
						}
					}
					if !open {
						continue
					}
					for _, m := range shown {
						if m.Provider != provider {
							continue
						}
						row := modelRow(c, "model-"+m.ID, m.Name, m.ID == o.Model, func() {
							if m.Score > 0 {
								ui.Text(c, fmt.Sprintf("%.1f", m.Score)).Font("monospace").FontSize(14).SingleLine().Shrink(0).
									TextColor(p.MutedForeground)
							}
						}).OnClick(func() { choose(m) })
						if provider != "" {
							row.Padding(0, 8, 0, 32)
						}
						rows[m.ID] = row
						if first == (ui.Element{}) {
							first = row
						}
					}
				}
			})
			// The popover opens with the focus in the query, or on the
			// chosen row, which a long list brings into view.
			if row, ok := rows[o.Model]; st.enter && ok {
				row.ScrollIntoView()
				if !searched {
					row.Focus()
				}
			} else if st.enter && !searched && first != (ui.Element{}) {
				first.Focus()
			}
			st.enter = false
			if searched && field.Shortcut(0, ui.KeyDown) && first != (ui.Element{}) {
				first.Focus()
			}
			// The efforts are of the model the keys are on, else of the one
			// chosen in this popover, else of the chosen one.
			for id, row := range rows {
				if row.Focused() {
					st.cursor = id
				}
			}
			// A model the query leaves out shows none.
			_, visible := rows[chosen.ID]
			column, has := chosen, listed && visible
			for _, m := range shown {
				if m.ID == st.cursor {
					column, has = m, true
				}
			}
			if st.cursor == "" && rows[""].Focused() {
				has = false
			}
			hasSpeed := o.OnSpeedChange != nil && len(column.SpeedOptions) > 0
			st.column = has && (len(column.Efforts) > 0 || hasSpeed)
			if !st.column {
				st.efforts = false
				return
			}
			row := rows[column.ID]
			if column.ID != o.Model && !row.Pressed() {
				// The column's model stays marked while the pointer or the
				// focus is in the column.
				row.Background(p.Hover)
			}
			right := list.Shortcut(0, ui.KeyRight) || list.Shortcut(0, ui.KeyTab)
			ui.Box(c.Key("divider")).Width(1).Shrink(0).Background(p.Border)
			current := o.carried(column)
			levels := column.Efforts
			if o.AutoEffort != "" {
				levels = append([]string{""}, levels...)
			}
			// The efforts and optional speed options under their headings.
			var efforts ui.Element
			ui.Column(c.Key("effort-column")).Width(modelEffortWidth).Shrink(0).Gap(2).Children(func() {
				if len(column.Efforts) > 0 {
					ModelColumnHeading(c, i18n.T(c, "model_effort"))
					efforts = ui.Scroll(c.Key("efforts")).FillWidth().MaxHeight(modelListHeight - modelRowHeight - 2).Gap(2).
						Role(ui.RoleListBox).Label(i18n.T(c, "composer_effort")).FocusGroup(ui.Vertical)
					efforts.Children(func() {
						for i, level := range levels {
							label := level
							if level == "" {
								label = o.AutoEffort
							}
							selected := level == current
							option := modelRow(c, "effort-"+level, label, selected, nil).OnClick(func() {
								change(column.ID, level)
								st.open = false
							})
							if (right || st.efforts) && (selected || i == 0 && !slices.Contains(levels, current)) {
								option.Focus()
							}
						}
					})
				}
				if hasSpeed {
					ui.Column(c.Key("speed-section")).FillWidth().Gap(2).Children(func() {
						if len(column.Efforts) > 0 {
							ui.Box(c.Key("speed-divider")).FillWidth().Height(1).Margin(4, 0).Background(p.Border)
						}
						ModelColumnHeading(c, i18n.T(c, "composer_feature_fast"))
						curSpeed := ""
						if column.ID == o.Model {
							curSpeed = o.Speed
						}
						if o.AutoSpeed != "" {
							modelRow(c, "speed-auto", o.AutoSpeed, curSpeed == "", nil).OnClick(func() {
								if column.ID != o.Model {
									change(column.ID, current)
								}
								o.OnSpeedChange("")
							})
						}
						offValue := ""
						if o.AutoSpeed != "" {
							offValue = "off"
						}
						offLabel := i18n.T(c, "composer_feature_off")
						modelRow(c, "speed-off", offLabel, curSpeed == offValue, nil).OnClick(func() {
							if column.ID != o.Model {
								change(column.ID, current)
							}
							o.OnSpeedChange(offValue)
						})
						for _, opt := range column.SpeedOptions {
							optID := opt.ID
							optLabel := opt.Name
							if optID == "fast" {
								optLabel = i18n.T(c, "composer_feature_fast")
							} else if optLabel == "" {
								optLabel = optID
							}
							selected := curSpeed == optID
							zap := icons.Zap
							if optID == "ultrafast" {
								zap = icons.ZapDouble
							}
							modelRow(c, "speed-"+optID, optLabel, selected, func() {
								ink := p.MutedForeground
								if selected {
									ink = p.Primary
								}
								ui.Icon(c, zap).FontSize(13).Shrink(0).TextColor(ink)
							}).OnClick(func() {
								if column.ID != o.Model {
									change(column.ID, current)
								}
								o.OnSpeedChange(optID)
							})
						}
					})
				}
			})
			st.efforts = false
			if efforts != (ui.Element{}) && efforts.Shortcut(0, ui.KeyLeft) {
				row.Focus()
			}
		})
	})
}
