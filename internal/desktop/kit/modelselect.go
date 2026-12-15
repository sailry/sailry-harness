package kit

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// ModelSelect and ModelPickerPanel implement the unified compact single-column
// model picker shared by settings/forms and the conversation composer:
//   - Top search bar (plus optional Back action in composer)
//   - Top icon-only model-family filter strip (plus optional Bots / Groups icons)
//   - Middle single-column list deduplicated by canonical model ID (last '/'
//     segment) displaying canonical models.dev names; single-channel models
//     select in one click, multi-channel models expand their channel list inline
//   - Bottom fixed segmented bar for reasoning effort (hidden when unsupported)

// ModelKind classifies what a model produces so pickers can filter to
// language/chat models vs image, video, audio, or embedding models.
type ModelKind string

const (
	ModelKindAll       ModelKind = "all"
	ModelKindChat      ModelKind = "chat"
	ModelKindImage     ModelKind = "image"
	ModelKindVideo     ModelKind = "video"
	ModelKindAudio     ModelKind = "audio"
	ModelKindEmbedding ModelKind = "embedding"
)

func (k ModelKind) normalized() ModelKind {
	if k == "" {
		return ModelKindChat
	}
	return k
}

func modelMatchesKinds(m ModelOption, allowed []ModelKind) bool {
	if len(allowed) == 0 {
		return m.Kind.normalized() == ModelKindChat
	}
	for _, k := range allowed {
		if k == ModelKindAll || k == m.Kind.normalized() {
			return true
		}
	}
	return false
}

// ModelFeatureOption is one selectable option of a model feature (e.g. Fast / Ultrafast).
type ModelFeatureOption struct {
	ID, Name string
}

// ModelOption is a model offered by ModelSelect or ModelPickerPanel.
type ModelOption struct {
	// ID is what the call site stores; Name is the display name.
	ID, Name string
	// CanonicalID is the normalized short model ID (last '/' segment, e.g.
	// "claude-sonnet-4-6") used to group identical models across channels.
	CanonicalID string
	// CanonicalName is the models.dev canonical display name (e.g. "Claude
	// Sonnet 4.6"). When empty, Name is used.
	CanonicalName string
	// Provider is the channel display name (e.g. "nyro", "ChatGPT OAuth").
	Provider string
	// ProviderTag is the optional short protocol/auth label ("OAuth",
	// "responses", "anthropic") shown subtly beside a channel sub-row.
	ProviderTag string
	Mark        *ui.SVG
	// Brand is the canonical model family slug ("openai", "anthropic",
	// "gemini", "deepseek", ...); BrandName optionally overrides its tooltip.
	Brand, BrandName string
	// Kind classifies the model's output modality ("chat", "image", "video",
	// "audio", "embedding"). Empty defaults to ModelKindChat.
	Kind ModelKind
	// ReleaseDate is the ISO release date ("YYYY-MM-DD") used to sort newer
	// models above older ones within each brand group.
	ReleaseDate string
	// Efforts are the reasoning levels the model takes; DefaultEffort is its default.
	Efforts       []string
	DefaultEffort string
	// SpeedOptions are the model's supported speed feature options (e.g. fast, ultrafast).
	SpeedOptions []ModelFeatureOption
	// Badge is an optional short tag shown beside the model name (e.g. "Pro", "Free").
	Badge               string
	BadgeTooltip        string
	BadgeTooltipLocales map[string]string
	// CustomIcon overrides the default brand icon when set.
	CustomIcon *ui.SVG
	// Locked marks a model that requires login/upgrade; clicking invokes Hooks.OnLockedClick.
	Locked bool
	// Priority raises the brand/model group ordering in the picker (higher first).
	Priority int
	// ManagedSource identifies a product-managed dynamic model source when non-empty.
	ManagedSource string
}

// ModelPickerSlotContext provides context to downstream ModelPickerHooks slots.
type ModelPickerSlotContext struct {
	Placement     string
	HasModels     bool
	SelectedModel string
	Close         func()
	OpenSettings  func()
}

// ModelPickerHooks lets downstream products inject login/account headers,
// footers, empty states, locked-model handlers, and custom model ordering
// into every ModelSelect and ModelPickerPanel.
type ModelPickerHooks struct {
	selectionEpoch  func() uint64
	HeaderSlot      func(c *ui.Context, ctx ModelPickerSlotContext)
	FooterSlot      func(c *ui.Context, ctx ModelPickerSlotContext)
	EmptySlot       func(c *ui.Context, ctx ModelPickerSlotContext) bool
	OnEmptyClick    func(c *ui.Context) bool
	OnLockedClick   func(c *ui.Context, option ModelOption)
	TransformModels func(models []ModelOption) []ModelOption
}

// RoleOption is a Bot selectable in the unified picker when Roles is populated.
type RoleOption struct {
	ID, Name, Summary, Avatar string
}

// TeamOption is a group chat selectable in the unified picker when Teams is populated.
type TeamOption struct {
	ID, Name, Summary, Avatar string
	Members                   []string
}

// ModelSelectProps is what a ModelSelect shows and reports.
type ModelSelectProps struct {
	// SelectionOwner distinguishes drafts that reuse a form. SelectionContext
	// can cancel an active picker when the originating task ends.
	SelectionOwner     string
	SelectionContext   context.Context
	Label, Placeholder string
	// None labels the choice of no model (Model ""), e.g. "未设置模型"; "" omits it.
	None   string
	Models []ModelOption
	// Kinds restricts which ModelKind entries appear in the picker. When empty,
	// defaults to language/chat models only (ModelKindChat). Pass ModelKindAll
	// when the caller already pre-filters models (e.g. Media settings).
	Kinds []ModelKind
	// Roles and Teams optionally add Bots and Group chats icons to the top bar.
	Roles              []RoleOption
	Teams              []TeamOption
	SelectedRole       string
	SelectedTeam       string
	OnSelectRole       func(id string)
	OnSelectTeam       func(id string)
	Model, Effort      string
	AutoEffort         string
	Speed              string
	AutoSpeed          string
	OnSpeedChange      func(speed string)
	Stored             string
	Unavailable        string
	Disabled, ReadOnly bool
	OnChange           func(model, effort string)
	Hooks              *ModelPickerHooks
	Placement          string
	OpenSettings       func()
}

const (
	modelListHeight = 300
	modelSearchAt   = 6
	modelRowHeight  = 34
	modelSubHeight  = 32
	modelBrandTile  = 28

	ModelRailRoles = "__roles__"
	ModelRailTeams = "__teams__"
)

// ModelPickerState holds transient UI state for ModelPickerPanel.
type ModelPickerState struct {
	Query    string
	Brand    string
	Expanded map[string]bool
	Cursor   string
	Enter    bool
}

// ModelPickerPanelProps configures the shared compact Scheme 1 model picker body.
type ModelPickerPanelProps struct {
	Selection     *ModelSelection
	Label         string
	None          string
	Models        []ModelOption
	Kinds         []ModelKind
	Roles         []RoleOption
	Teams         []TeamOption
	SelectedModel string
	SelectedRole  string
	SelectedTeam  string
	Effort        string
	AutoEffort    string
	Speed         string
	AutoSpeed     string
	OnBack        func()
	// OnSelectModel reports a model + effort choice; close is true when the
	// caller should close the picker popover (or return to the main controls).
	OnSelectModel func(model, effort string, close bool)
	OnSelectRole  func(id string)
	OnSelectTeam  func(id string)
	OnSpeedChange func(speed string)
	AlwaysSearch  bool
	MaxListHeight float32
	Hooks         *ModelPickerHooks
	Placement     string
	Close         func()
	OpenSettings  func()
}

type modelSelectState struct {
	open   bool
	picker ModelPickerState
}

type modelSelectKey struct{}

// ModelSelect draws the trigger and its unified Scheme 1 picker popover.
func ModelSelect(c *ui.Context, o ModelSelectProps) ui.Element {
	p := theme.Of(c)
	b := ui.ButtonBase(c)
	st := ui.Local(b, modelSelectKey{}, func() modelSelectState { return modelSelectState{} })
	if o.Disabled || o.ReadOnly {
		st.open = false
	}
	var selection *ModelSelection
	if st.open {
		selection = TrackModelSelection(c, &st.open, ModelSelectionRequest{Context: o.SelectionContext, Owner: o.SelectionOwner, Placement: o.Placement, Model: o.Model, Effort: o.Effort, Kinds: o.Kinds, Anchor: b.Bounds(), Hooks: o.Hooks})
	}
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
	name, effort := optionDisplayName(chosen), ""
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
				return ui.Text(c, s).FontSize(RowFont).SingleLine().Shrink(1).MinWidth(0)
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
					ui.Text(c, effort).FontSize(RowFont).SingleLine().Shrink(0).TextColor(p.MutedForeground)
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
		if o.ReadOnly || o.Disabled {
			return
		}
		expanded := map[string]bool{}
		if o.Model != "" && listed {
			expanded[CanonicalModelKey(chosen)] = true
		}
		brand := ""
		if chosenRole != nil {
			brand = ModelRailRoles
		} else if chosenTeam != nil {
			brand = ModelRailTeams
		}
		*st = modelSelectState{
			open: !st.open,
			picker: ModelPickerState{
				Brand:    brand,
				Expanded: expanded,
				Cursor:   o.Model,
				Enter:    true,
			},
		}
	})
	panel := Popover(c, b, &st.open, func() {
		ModelPickerPanel(c, &st.picker, ModelPickerPanelProps{
			Selection:     selection,
			Label:         o.Label,
			None:          o.None,
			Models:        o.Models,
			Kinds:         o.Kinds,
			Roles:         o.Roles,
			Teams:         o.Teams,
			SelectedModel: o.Model,
			SelectedRole:  o.SelectedRole,
			SelectedTeam:  o.SelectedTeam,
			Effort:        o.Effort,
			AutoEffort:    o.AutoEffort,
			Speed:         o.Speed,
			AutoSpeed:     o.AutoSpeed,
			OnSpeedChange: o.OnSpeedChange,
			Hooks:         o.Hooks,
			Placement:     o.Placement,
			Close:         func() { st.open = false },
			OpenSettings:  o.OpenSettings,
			OnSelectModel: func(model, effort string, close bool) {
				if o.OnChange != nil && (model != o.Model || effort != o.Effort) {
					o.OnChange(model, effort)
				}
				if close {
					if selection != nil {
						selection.Complete(ModelSelectionResult{Model: model, Effort: effort})
					}
					st.open = false
				}
			},
			OnSelectRole: func(id string) {
				if o.OnSelectRole != nil {
					o.OnSelectRole(id)
				}
				st.open = false
			},
			OnSelectTeam: func(id string) {
				if o.OnSelectTeam != nil {
					o.OnSelectTeam(id)
				}
				st.open = false
			},
		})
	})
	if panel != (ui.Element{}) {
		width := b.LayoutBounds().W
		if width <= 0 {
			width = b.Bounds().W
		}
		if width < 320 {
			width = 320
		}
		window, _ := c.Size()
		Snapped(panel.Padding(8).Width(min(width, max(200, window-16))))
	}
	return b
}

// ModelsOffered are the models named ids, in their order, as a field that
// stores a model alone offers them.
func ModelsOffered(known []ModelOption, ids []string) []ModelOption {
	offered := make([]ModelOption, 0, len(ids))
	for _, id := range ids {
		short := id[strings.LastIndex(id, "/")+1:]
		model := ModelOption{ID: id, Name: short, CanonicalID: short}
		if at := slices.IndexFunc(known, func(m ModelOption) bool { return m.ID == id }); at >= 0 {
			model = known[at]
			model.Efforts, model.DefaultEffort = nil, ""
		}
		offered = append(offered, model)
	}
	return offered
}

func (o ModelSelectProps) find(id string) (ModelOption, bool) {
	return findModelOption(o.Models, id)
}

func findModelOption(models []ModelOption, id string) (ModelOption, bool) {
	if id == "" {
		return ModelOption{}, false
	}
	for _, m := range models {
		if m.ID == id {
			return m, true
		}
	}
	return ModelOption{}, false
}

func optionShortID(m ModelOption) string {
	if s := strings.TrimSpace(m.CanonicalID); s != "" {
		return s
	}
	s := strings.TrimSpace(m.ID)
	if i := strings.LastIndex(s, "/"); i >= 0 && i+1 < len(s) {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}

func CanonicalModelKey(m ModelOption) string {
	s := strings.ToLower(optionShortID(m))
	if s == "" {
		s = strings.ToLower(strings.TrimSpace(m.Name))
	}
	// Unify version separator variants (e.g. "claude-fable-5.2" vs "claude-fable-5-2").
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '.' && i > 0 && i+1 < len(s) && s[i-1] >= '0' && s[i-1] <= '9' && s[i+1] >= '0' && s[i+1] <= '9' {
			b.WriteByte('-')
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func optionDisplayName(m ModelOption) string {
	if s := strings.TrimSpace(m.CanonicalName); s != "" {
		return s
	}
	if s := strings.TrimSpace(m.Name); s != "" {
		return s
	}
	return optionShortID(m)
}

func (o ModelPickerPanelProps) carried(m ModelOption) string {
	switch {
	case len(m.Efforts) == 0:
		return ""
	case m.ID == o.SelectedModel && (slices.Contains(m.Efforts, o.Effort) || o.Effort == "" && o.AutoEffort != ""):
		return o.Effort
	case m.ID != o.SelectedModel && slices.Contains(m.Efforts, o.Effort):
		return o.Effort
	case o.AutoEffort != "":
		return ""
	case slices.Contains(m.Efforts, m.DefaultEffort):
		return m.DefaultEffort
	}
	return m.Efforts[len(m.Efforts)/2]
}

// modelMark draws a model's family brand mark (or provider mark/initial fallback).
func modelMark(c *ui.Context, m ModelOption, size float32, color ui.Color) {
	if mark := modelBrandSVG(m); mark != nil {
		ui.Icon(c, mark).FontSize(size).Shrink(0).TextColor(color)
		return
	}
	initial := []rune(strings.TrimSpace(m.Provider))
	if len(initial) == 0 {
		initial = []rune(strings.TrimSpace(optionDisplayName(m)))
	}
	if len(initial) == 0 {
		return
	}
	ui.Row(c).Size(size, size).Shrink(0).Radius(4).Center().Background(theme.Of(c).Secondary).Children(func() {
		ui.Text(c, string(unicode.ToUpper(initial[0]))).FontSize(size * 0.62).SingleLine().TextColor(color)
	})
}

func modelBrandSVG(m ModelOption) *ui.SVG {
	if m.CustomIcon != nil {
		return m.CustomIcon
	}
	if m.Brand != "" {
		if mark := icons.Brand(m.Brand); mark != nil {
			return mark
		}
	}
	if m.Mark != nil {
		return m.Mark
	}
	return nil
}

// Keep hover quieter than the neutral selected surface in built-in dark themes.
func modelHoverBg(p *theme.Palette) ui.Color {
	if p.Dark && p.Variant == nil {
		return p.Tokens.FillQuaternary.Mix(p.Tokens.FillTertiary, 0.5)
	}
	return p.Hover
}

func modelSelectedBg(p *theme.Palette) ui.Color {
	return p.SelectionAccent()
}

func modelBadge(c *ui.Context, m ModelOption) {
	if m.Badge == "" {
		return
	}
	var label ui.Element
	if m.ManagedSource != "" {
		label = Badge(c, m.Badge, Neutral)
	} else {
		label = ui.Text(c, m.Badge).FontSize(BadgeFont).TextColor(theme.Of(c).MutedForeground).SingleLine()
	}
	label.Ellipsis("…").MaxWidth(112).Shrink(0)
	tip := m.BadgeTooltip
	if len(m.BadgeTooltipLocales) > 0 {
		if localized := m.BadgeTooltipLocales[i18n.Match(c.Locale())]; localized != "" {
			tip = localized
		}
	}
	Tooltip(c, label, tip)
}

func modelRow(c *ui.Context, key any, label string, selected bool, content func()) ui.Element {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key(key)).Label(label).Role(ui.RoleOption).AccessSelected(selected).FillWidth().MinWidth(0).
		Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).Justify(ui.Start).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).TextColor(p.PopoverForeground)
	switch {
	case selected || b.Pressed():
		b.Background(modelSelectedBg(p))
	case b.Hovered():
		b.Background(modelHoverBg(p))
	}
	return b.Children(func() {
		ui.Text(c, label).FontSize(RowFont).LineHeight(20.0 / 14).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
		if content != nil {
			content()
		}
	})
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
	b := ui.ButtonBase(c.Key("speed")).Label(label).Size(24, 24).Shrink(0).Radius(12).Center().Cursor(ui.CursorPointer).
		AccessSelected(at >= 0).TextColor(p.MutedForeground)
	switch {
	case at >= 0:
		b.Background(p.Primary.Alpha(0.14)).TextColor(p.Primary)
	case b.Hovered():
		b.Background(p.Hover).TextColor(p.PopoverForeground)
	}
	Tooltip(c, b, label)
	b.Children(func() { ui.Icon(c, icon).FontSize(14) }).OnClick(func() {
		next := off
		if at+1 < len(m.SpeedOptions) {
			next = m.SpeedOptions[at+1].ID
		}
		if m.ID != o.SelectedModel {
			change(m.ID, o.carried(m), false)
		}
		if o.Selection == nil || o.Selection.Active() {
			o.OnSpeedChange(next)
		}
	})
}

// ModelColumnHeading heads a column of model choices.
func ModelColumnHeading(c *ui.Context, text string) ui.Element {
	return ui.Row(c.Key("heading")).FillWidth().Height(modelRowHeight).Shrink(0).PaddingX(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(RowFont).LineHeight(20.0 / 14).SingleLine().Shrink(1).MinWidth(0).TextColor(theme.Of(c).MutedForeground)
	})
}

type canonicalModelGroup struct {
	Key         string
	ShortID     string
	Name        string
	Brand       string
	ReleaseDate string
	Priority    int
	Mark        *ui.SVG
	Entries     []ModelOption
}

func groupModelsByCanonical(models []ModelOption) []canonicalModelGroup {
	groups := make([]canonicalModelGroup, 0, len(models))
	index := make(map[string]int, len(models))
	for _, m := range models {
		key := CanonicalModelKey(m)
		if idx, exists := index[key]; exists {
			g := &groups[idx]
			g.Entries = append(g.Entries, m)
			if g.Brand == "" && m.Brand != "" {
				g.Brand = m.Brand
			}
			if m.Priority > g.Priority {
				g.Priority = m.Priority
			}
			if m.ReleaseDate > g.ReleaseDate {
				g.ReleaseDate = m.ReleaseDate
			}
			if g.Mark == nil {
				g.Mark = modelBrandSVG(m)
			}
			if g.Name == g.ShortID && strings.TrimSpace(m.CanonicalName) != "" {
				g.Name = strings.TrimSpace(m.CanonicalName)
			}
			continue
		}
		index[key] = len(groups)
		groups = append(groups, canonicalModelGroup{
			Key:         key,
			ShortID:     optionShortID(m),
			Name:        optionDisplayName(m),
			Brand:       m.Brand,
			ReleaseDate: strings.TrimSpace(m.ReleaseDate),
			Priority:    m.Priority,
			Mark:        modelBrandSVG(m),
			Entries:     []ModelOption{m},
		})
	}
	return groups
}

var canonicalBrandOrder = map[string]int{
	"openai":    1,
	"anthropic": 2,
	"gemini":    3,
	"deepseek":  4,
	"qwen":      5,
	"zhipu":     6,
	"moonshot":  7,
	"minimax":   8,
	"xai":       9,
	"mistral":   10,
	"meta":      11,
	"other":     99,
}

type brandTab struct {
	ID       string
	Label    string
	Mark     *ui.SVG
	Priority int
}

func collectBrandTabs(c *ui.Context, models []ModelOption) []brandTab {
	var tabs []brandTab
	indexByBrand := map[string]int{}
	for _, m := range models {
		brand := strings.TrimSpace(m.Brand)
		if brand == "" {
			continue
		}
		if idx, exists := indexByBrand[brand]; exists {
			if m.Priority > tabs[idx].Priority {
				tabs[idx].Priority = m.Priority
			}
			if m.CustomIcon != nil && tabs[idx].Mark == icons.Settings2 {
				tabs[idx].Mark = m.CustomIcon
			}
			continue
		}
		label := strings.TrimSpace(m.BrandName)
		if label == "" {
			if t := i18n.T(c, "provider_"+brand); t != "provider_"+brand {
				label = t
			} else {
				label = brand
			}
		}
		mark := m.CustomIcon
		if mark == nil {
			mark = icons.Brand(brand)
		}
		if mark == nil {
			mark = icons.Settings2
		}
		indexByBrand[brand] = len(tabs)
		tabs = append(tabs, brandTab{ID: brand, Label: label, Mark: mark, Priority: m.Priority})
	}
	slices.SortStableFunc(tabs, func(a, b brandTab) int {
		if a.Priority != b.Priority {
			return b.Priority - a.Priority
		}
		pa, oka := canonicalBrandOrder[a.ID]
		if !oka {
			pa = 50
		}
		pb, okb := canonicalBrandOrder[b.ID]
		if !okb {
			pb = 50
		}
		return pa - pb
	})
	return tabs
}

func splitSummaryInline(summary string) (name, effort string) {
	summary = strings.TrimSpace(summary)
	if i := strings.Index(summary, " · "); i >= 0 {
		return strings.TrimSpace(summary[:i]), strings.TrimSpace(summary[i+len(" · "):])
	}
	return summary, ""
}

func (o ModelPickerPanelProps) eligibleModels() []ModelOption {
	eligible := make([]ModelOption, 0, len(o.Models))
	for _, m := range o.Models {
		if modelMatchesKinds(m, o.Kinds) {
			eligible = append(eligible, m)
		}
	}
	if o.Hooks != nil && o.Hooks.TransformModels != nil {
		eligible = o.Hooks.TransformModels(copyModels(eligible))
	}
	return eligible
}

// ModelPickerPanel hosts a replacement or the shared built-in picker.
func ModelPickerPanel(c *ui.Context, st *ModelPickerState, o ModelPickerPanelProps) {
	eligible := o.eligibleModels()
	if renderReplacement(c, o, eligible) {
		return
	}
	p := theme.Of(c)
	slotCtx := ModelPickerSlotContext{
		Placement:     o.Placement,
		HasModels:     len(eligible) > 0,
		SelectedModel: o.SelectedModel,
		Close:         o.Close,
		OpenSettings:  o.OpenSettings,
	}
	chosen, listed := findModelOption(eligible, o.SelectedModel)
	change := func(model, effort string, close bool) {
		if o.OnSelectModel != nil && (o.Selection == nil || o.Selection.Active()) {
			o.OnSelectModel(model, effort, close)
		}
	}
	choose := func(m ModelOption) {
		if m.Locked {
			if o.Hooks != nil && o.Hooks.OnLockedClick != nil {
				o.Hooks.OnLockedClick(c, m)
			}
			return
		}
		same := m.ID == o.SelectedModel
		st.Cursor = m.ID
		closeNow := len(m.Efforts) == 0 || same
		change(m.ID, o.carried(m), closeNow)
	}

	brands := collectBrandTabs(c, eligible)
	showBrandBar := len(brands) > 1 || len(o.Roles) > 0 || len(o.Teams) > 0
	if !showBrandBar {
		st.Brand = ""
	}
	if st.Expanded == nil {
		st.Expanded = map[string]bool{}
		if o.SelectedModel != "" && listed {
			st.Expanded[CanonicalModelKey(chosen)] = true
		}
	}

	query := strings.ToLower(strings.TrimSpace(st.Query))
	var shown []ModelOption
	var firstRoleID, firstTeamID string
	switch st.Brand {
	case ModelRailRoles:
		for _, role := range o.Roles {
			if query != "" && !strings.Contains(strings.ToLower(role.Name+" "+role.Summary), query) {
				continue
			}
			firstRoleID = role.ID
			break
		}
	case ModelRailTeams:
		for _, team := range o.Teams {
			if query != "" && !strings.Contains(strings.ToLower(team.Name+" "+team.Summary), query) {
				continue
			}
			firstTeamID = team.ID
			break
		}
	default:
		for _, m := range eligible {
			if st.Brand != "" && m.Brand != st.Brand {
				continue
			}
			if query != "" {
				haystack := strings.ToLower(optionDisplayName(m) + " " + optionShortID(m) + " " + m.Name + " " + m.Provider + " " + m.ProviderTag)
				if !strings.Contains(haystack, query) {
					continue
				}
			}
			shown = append(shown, m)
		}
	}
	groups := groupModelsByCanonical(shown)
	brandLabels := map[string]string{}
	brandRank := map[string]int{}
	for i, bt := range brands {
		brandLabels[bt.ID] = bt.Label
		brandRank[bt.ID] = i
	}
	groupedByBrand := st.Brand == "" && len(brands) > 1
	slices.SortStableFunc(groups, func(a, b canonicalModelGroup) int {
		if groupedByBrand {
			ra, oka := brandRank[a.Brand]
			if !oka {
				ra = len(brands)
			}
			rb, okb := brandRank[b.Brand]
			if !okb {
				rb = len(brands)
			}
			if ra != rb {
				return ra - rb
			}
		}
		if a.Priority != b.Priority {
			return b.Priority - a.Priority
		}
		// Newer release dates first; undated models follow dated ones.
		if a.ReleaseDate != b.ReleaseDate {
			if a.ReleaseDate == "" {
				return 1
			}
			if b.ReleaseDate == "" {
				return -1
			}
			if a.ReleaseDate > b.ReleaseDate {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	maxList := o.MaxListHeight
	if maxList <= 0 {
		maxList = modelListHeight
	}
	searched := o.AlwaysSearch || len(eligible) > modelSearchAt || len(o.Roles) > modelSearchAt || len(o.Teams) > modelSearchAt || o.OnBack != nil

	ui.Column(c.Key("model-select")).FillWidth().MinWidth(0).MinHeight(0).Shrink(1).Gap(6).Children(func() {
		if o.Hooks != nil && o.Hooks.HeaderSlot != nil {
			o.Hooks.HeaderSlot(c.Key("hooks-header"), slotCtx)
		}
		if len(eligible) == 0 && len(o.Roles) == 0 && len(o.Teams) == 0 && o.Hooks != nil && o.Hooks.EmptySlot != nil {
			if o.Hooks.EmptySlot(c.Key("hooks-empty"), slotCtx) {
				if o.Hooks.FooterSlot != nil {
					o.Hooks.FooterSlot(c.Key("hooks-footer"), slotCtx)
				}
				return
			}
		}
		var field ui.Element
		if searched {
			ui.Row(c.Key("search-row")).FillWidth().MinWidth(0).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
				if o.OnBack != nil {
					IconButton(c.Key("back"), icons.ArrowLeft, i18n.T(c, "composer_model_settings"), 28, false).Radius(p.RadiusLg).
						OnClick(o.OnBack)
				}
				label := i18n.T(c, "search")
				field = ui.SearchField(c.Key("query"), &st.Query).Label(label).Placeholder(label).Radius(999).Grow(1).MinWidth(0).AutoFocus()
				if field.Submitted() {
					switch {
					case st.Brand == ModelRailRoles && firstRoleID != "":
						if o.OnSelectRole != nil && (o.Selection == nil || o.Selection.Active()) {
							o.OnSelectRole(firstRoleID)
						}
					case st.Brand == ModelRailTeams && firstTeamID != "":
						if o.OnSelectTeam != nil && (o.Selection == nil || o.Selection.Active()) {
							o.OnSelectTeam(firstTeamID)
						}
					case len(groups) > 0 && len(groups[0].Entries) > 0:
						choose(groups[0].Entries[0])
					}
				}
			})
		}

		// Top icon-only brand strip (no text labels, tooltip on hover, horizontal scroll on overflow).
		if showBrandBar {
			ui.ScrollHorizontal(c.Key("brands")).FillWidth().MinWidth(0).Shrink(0).Gap(4).Padding(2, 0).AlignItems(ui.Center).Scrollbars(false).
				Role(ui.RoleListBox).Label(i18n.T(c, "provider_type")).Children(func() {
				tile := func(id, label string, mark *ui.SVG) {
					selected := st.Brand == id
					b := ui.ButtonBase(c.Key("brand-"+id)).Label(label).Role(ui.RoleOption).AccessSelected(selected).
						Size(modelBrandTile, modelBrandTile).Shrink(0).Radius(p.RadiusLg).Center().Cursor(ui.CursorPointer).TextColor(p.MutedForeground)
					Tooltip(c, b, label)
					switch {
					case selected || b.Pressed():
						b.Background(p.Selected()).TextColor(p.Foreground)
					case b.Hovered():
						b.Background(p.Hover).TextColor(p.Foreground)
					}
					b.Children(func() { ui.Icon(c, mark).FontSize(16) }).OnClick(func() {
						st.Brand = id
						st.Cursor = ""
					})
				}
				tile("", i18n.T(c, "provider_all"), icons.Grid)
				for _, bt := range brands {
					tile(bt.ID, bt.Label, bt.Mark)
				}
				if len(o.Roles) > 0 || len(o.Teams) > 0 {
					ui.Box(c.Key("brand-sep")).Width(1).Height(16).Margin(0, 2).Background(p.Border).Shrink(0)
					if len(o.Roles) > 0 {
						tile(ModelRailRoles, i18n.T(c, "composer_rail_bots"), icons.Bot)
					}
					if len(o.Teams) > 0 {
						tile(ModelRailTeams, i18n.T(c, "composer_rail_groups"), icons.Users)
					}
				}
			})
			ui.Divider(c.Key("header-sep")).Shrink(0).Background(p.Border)
		} else if searched {
			ui.Divider(c.Key("header-sep")).Shrink(0).Background(p.Border)
		}

		rows := map[string]ui.Element{}
		var first ui.Element
		list := ui.Scroll(c.Key("models")).FillWidth().MinWidth(0).MinHeight(0).Shrink(1).MaxHeight(maxList).Gap(2).
			Role(ui.RoleListBox).Label(o.Label).FocusGroup(ui.Vertical)
		list.Children(func() {
			if st.Brand == ModelRailRoles {
				matched := 0
				for _, role := range o.Roles {
					if query != "" && !strings.Contains(strings.ToLower(role.Name+" "+role.Summary), query) {
						continue
					}
					matched++
					r := role
					row := ui.ButtonBase(c.Key("role-" + r.ID)).Label(r.Name).Role(ui.RoleOption).AccessSelected(r.ID == o.SelectedRole).
						FillWidth().MinWidth(0).Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).
						AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.Foreground)
					switch {
					case r.ID == o.SelectedRole:
						row.Background(modelSelectedBg(p))
					case row.Pressed():
						row.Background(p.Active)
					case row.Hovered():
						row.Background(modelHoverBg(p))
					}
					row.Children(func() {
						RoleAvatar(c, r.ID, r.Avatar, 18)
						ui.Text(c, r.Name).FontSize(RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
						if r.Summary != "" {
							mName, mEffort := splitSummaryInline(r.Summary)
							ui.Row(c.Key("sum")).AlignItems(ui.Center).Gap(4).MaxWidth(140).Shrink(0).Children(func() {
								ui.Text(c.Key("n"), mName).FontSize(CaptionFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.PopoverForeground.Alpha(0.85))
								if mEffort != "" {
									ui.Text(c.Key("e"), mEffort).FontSize(CaptionFont).SingleLine().Shrink(0).TextColor(p.MutedForeground)
								}
							})
						}
					}).OnClick(func() {
						if o.OnSelectRole != nil && (o.Selection == nil || o.Selection.Active()) {
							o.OnSelectRole(r.ID)
						}
					})
					if first == (ui.Element{}) {
						first = row
					}
				}
				if matched == 0 {
					ui.Text(c, i18n.T(c, "composer_model_empty")).FontSize(RowFont).LineHeight(20.0/14).Padding(6, 8).TextColor(p.MutedForeground)
				}
				return
			}
			if st.Brand == ModelRailTeams {
				matched := 0
				for _, team := range o.Teams {
					if query != "" && !strings.Contains(strings.ToLower(team.Name+" "+team.Summary), query) {
						continue
					}
					matched++
					tm := team
					row := ui.ButtonBase(c.Key("team-" + tm.ID)).Label(tm.Name).Role(ui.RoleOption).AccessSelected(tm.ID == o.SelectedTeam).
						FillWidth().MinWidth(0).Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).
						AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.Foreground)
					switch {
					case tm.ID == o.SelectedTeam:
						row.Background(modelSelectedBg(p))
					case row.Pressed():
						row.Background(p.Active)
					case row.Hovered():
						row.Background(modelHoverBg(p))
					}
					row.Children(func() {
						SquadAvatar(c, tm.ID, tm.Members, 18)
						ui.Text(c, tm.Name).FontSize(RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
						if tm.Summary != "" {
							ui.Text(c, tm.Summary).FontSize(CaptionFont).SingleLine().Ellipsis("…").MaxWidth(110).Shrink(0).TextColor(p.MutedForeground)
						}
					}).OnClick(func() {
						if o.OnSelectTeam != nil && (o.Selection == nil || o.Selection.Active()) {
							o.OnSelectTeam(tm.ID)
						}
					})
					if first == (ui.Element{}) {
						first = row
					}
				}
				if matched == 0 {
					ui.Text(c, i18n.T(c, "composer_model_empty")).FontSize(RowFont).LineHeight(20.0/14).Padding(6, 8).TextColor(p.MutedForeground)
				}
				return
			}

			if o.None != "" && query == "" {
				first = modelRow(c, "none", o.None, o.SelectedModel == "" && o.SelectedRole == "" && o.SelectedTeam == "", nil).OnClick(func() {
					st.Cursor = ""
					change("", "", true)
				})
				rows[""] = first
			}
			if len(groups) == 0 && first == (ui.Element{}) {
				ui.Text(c, i18n.T(c, "composer_model_empty")).FontSize(RowFont).LineHeight(20.0/14).Padding(6, 8).TextColor(p.MutedForeground)
				return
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

			lastSection := "\x00"
			sectionIdx := 0
			for _, g := range groups {
				group := g
				if groupedByBrand && group.Brand != lastSection {
					lastSection = group.Brand
					secLabel := brandLabels[group.Brand]
					if secLabel == "" {
						secLabel = i18n.T(c, "provider_other")
					}
					topPad := float32(4)
					if sectionIdx > 0 || first != (ui.Element{}) {
						topPad = 8
					}
					sectionIdx++
					ui.Row(c.Key("sec-"+group.Brand)).FillWidth().Padding(topPad, 8, 2, 8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, secLabel).FontSize(RowFont).SingleLine().TextColor(p.MutedForeground)
					})
				}
				if len(group.Entries) == 1 {
					m := group.Entries[0]
					selected := m.ID == o.SelectedModel
					row := ui.ButtonBase(c.Key("model-" + m.ID)).Label(group.Name).Role(ui.RoleOption).AccessSelected(selected).
						FillWidth().MinWidth(0).Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).
						Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.PopoverForeground)
					switch {
					case selected || row.Pressed():
						row.Background(modelSelectedBg(p))
					case row.Hovered():
						row.Background(modelHoverBg(p))
					}
					row.Children(func() {
						modelMark(c, m, 15, p.MutedForeground)
						ui.Text(c, group.Name).FontSize(RowFont).LineHeight(20.0 / 14).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
						if m.Locked {
							ui.Icon(c, icons.Shield).FontSize(12).Shrink(0).TextColor(p.MutedForeground)
						}
						if showProviderPill && m.Provider != "" {
							Badge(c, m.Provider, Neutral).Ellipsis("…").MaxWidth(128).Shrink(0)
						}
						o.speedToggle(c, m, change)
						modelBadge(c.Key("badge-"+m.ID), m)
					}).OnClick(func() { choose(m) })
					rows[m.ID] = row
					if first == (ui.Element{}) {
						first = row
					}
					continue
				}

				// Multi-channel model: collapsible header row + indented channel rows.
				open := query != "" || st.Expanded[group.Key]
				var activeEntry *ModelOption
				for i := range group.Entries {
					if group.Entries[i].ID == o.SelectedModel {
						activeEntry = &group.Entries[i]
						break
					}
				}
				hdr := ui.ButtonBase(c.Key("group-" + group.Key)).Role(ui.RoleDisclosure).Label(group.Name).Expanded(open).
					FillWidth().MinWidth(0).Height(modelRowHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).
					Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.PopoverForeground)
				switch {
				case !open && activeEntry != nil:
					hdr.Background(modelSelectedBg(p))
				case hdr.Hovered():
					hdr.Background(p.Hover)
				}
				hdr.Children(func() {
					modelMark(c, group.Entries[0], 15, p.MutedForeground)
					ui.Text(c, group.Name).FontSize(RowFont).LineHeight(20.0 / 14).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
					if !open && activeEntry != nil && activeEntry.Provider != "" {
						Tag(c, activeEntry.Provider).Ellipsis("…").MaxWidth(104).Shrink(0)
					}
					chevron := icons.ChevronRight
					if open {
						chevron = icons.ChevronDown
					}
					ui.Icon(c, chevron).FontSize(12).Shrink(0).TextColor(p.MutedForeground)
				})
				if query == "" {
					hdr.OnClick(func() {
						st.Expanded[group.Key] = !open
						if !open {
							if activeEntry != nil {
								st.Cursor = activeEntry.ID
							} else {
								st.Cursor = group.Entries[0].ID
							}
						}
					})
				}
				if first == (ui.Element{}) {
					first = hdr
				}
				if !open {
					continue
				}
				for _, entry := range group.Entries {
					m := entry
					selected := m.ID == o.SelectedModel
					chLabel := m.Provider
					if chLabel == "" {
						chLabel = m.Name
					}
					sub := ui.ButtonBase(c.Key("model-" + m.ID)).Label(chLabel).Role(ui.RoleOption).AccessSelected(selected).
						FillWidth().MinWidth(0).Height(modelSubHeight).Shrink(0).PaddingX(8).Gap(8).Radius(p.RadiusLg).
						Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer)
					switch {
					case selected || sub.Pressed():
						sub.Background(modelSelectedBg(p)).TextColor(p.Foreground)
					case sub.Hovered():
						sub.Background(modelHoverBg(p)).TextColor(p.PopoverForeground)
					default:
						sub.TextColor(p.MutedForeground)
					}
					sub.Children(func() {
						dotColor := p.Border
						if selected {
							dotColor = p.Primary
						}
						ui.Row(c.Key("dot-slot")).Size(15, 15).Shrink(0).Center().Children(func() {
							ui.Box(c.Key("dot")).Size(6, 6).Radius(3).Background(dotColor)
						})
						ui.Text(c, chLabel).FontSize(RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
						if m.Locked {
							ui.Icon(c, icons.Shield).FontSize(12).Shrink(0).TextColor(p.MutedForeground)
						}
						if m.ProviderTag != "" {
							ui.Text(c, m.ProviderTag).FontSize(BadgeFont).SingleLine().Shrink(0).Padding(0, 6).Radius(999).
								Background(p.Foreground.Alpha(0.06)).TextColor(p.MutedForeground)
						}
						o.speedToggle(c, m, change)
						modelBadge(c.Key("badge-"+m.ID), m)
					}).OnClick(func() { choose(m) })
					rows[m.ID] = sub
				}
			}
		})

		// Focus/scroll management on initial open.
		if row, ok := rows[o.SelectedModel]; st.Enter && ok {
			row.ScrollIntoView()
			if !searched {
				row.Focus()
			}
		} else if st.Enter && !searched && first != (ui.Element{}) {
			first.Focus()
		}
		st.Enter = false
		if searched && field.Shortcut(0, ui.KeyDown) && first != (ui.Element{}) {
			first.Focus()
		}
		for id, row := range rows {
			if row.Focused() && !row.Pressed() {
				st.Cursor = id
			}
		}

		// Bottom fixed reasoning effort segmented bar (hidden on Bots/Teams or non-reasoning models).
		renderFooter := func() {
			if o.Hooks != nil && o.Hooks.FooterSlot != nil {
				ui.Divider(c.Key("hooks-footer-sep")).Shrink(0).Background(p.Border)
				o.Hooks.FooterSlot(c.Key("hooks-footer"), slotCtx)
			}
		}
		if st.Brand == ModelRailRoles || st.Brand == ModelRailTeams {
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
		if !hasEffModel && listed {
			if m, ok := findModelOption(shown, chosen.ID); ok {
				effModel, hasEffModel = m, true
			}
		}
		if st.Cursor == "" && rows[""] != (ui.Element{}) && rows[""].Focused() {
			hasEffModel = false
		}
		if !hasEffModel || effModel.Locked || len(effModel.Efforts) == 0 {
			renderFooter()
			return
		}
		current := o.carried(effModel)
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
		ui.Divider(c.Key("effort-sep")).Shrink(0).Background(p.Border)
		ui.Row(c.Key("effort-bar")).FillWidth().MinWidth(0).Shrink(0).Padding(4, 2, 0, 2).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, i18n.T(c, "model_effort")).FontSize(RowFont).SingleLine().Shrink(0).TextColor(p.MutedForeground)
			prev := selectedIdx
			ui.ScrollHorizontal(c.Key("efforts-scroll")).MinWidth(0).Shrink(1).Scrollbars(false).Children(func() {
				Segmented(c, "efforts", &selectedIdx, labels, SegmentedProps{}).Label(i18n.T(c, "composer_effort")).Shrink(0)
			})
			if selectedIdx != prev && selectedIdx >= 0 && selectedIdx < len(levels) {
				change(effModel.ID, levels[selectedIdx], true)
			}
		})
		renderFooter()
	})
}
