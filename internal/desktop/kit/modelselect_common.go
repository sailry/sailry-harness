package kit

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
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

// ModelPickerValue is the mutable selection within a mounted catalog.
type ModelPickerValue struct {
	Model, Role, Team, Effort, Speed string
}

// ModelPickerPanelProps configures the shared compact Scheme 1 model picker body.
type ModelPickerPanelProps struct {
	// Current lets the native list follow accepted changes without discarding
	// its rows. Snapshot callers can use the individual selection fields.
	Current       func() ModelPickerValue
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
