package live

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pluginControlPresentation struct {
	key      plugins.ContributionKey
	open     bool
	header   bool
	shown    bool
	query    string
	previous string
	selected int
}

func pluginLabel(value protocol.PluginDesktopNavigation, locale string) string {
	if translated := value.Locales[i18n.Match(locale)]; translated != "" {
		return translated
	}
	return value.Label
}

func pluginControlIdentity(key plugins.ContributionKey) string {
	body, _ := json.Marshal(key)
	return string(body)
}

func composerPluginScope(r *Runtime, cv *viewmodel.Conversation, comp *composer.State) protocol.PluginContext {
	scope := protocol.DefaultPluginContext()
	scope.Surface.Kind = "composer"
	if session, exists := r.session(cv.ID); exists {
		scope.Worktree, scope.Session = &session.Worktree, &session.ID
		return scope
	}
	for _, tree := range r.snapshot().Worktrees {
		if tree.Path == comp.Worktree && (tree.Project == nil && comp.Project == "" || tree.Project != nil && tree.Project.String() == comp.Project) {
			scope.Worktree = &tree.ID
			return scope
		}
	}
	if r.workspace != nil {
		for _, tree := range r.workspace.admitted {
			if tree.Path == comp.Worktree && (tree.Project == nil && comp.Project == "" || tree.Project != nil && tree.Project.String() == comp.Project) {
				scope.Worktree = &tree.ID
				break
			}
		}
	}
	return scope
}

// A header popover's panel is the declared width or 480, at most the
// window's less 32, and scrolls past the window's height less 110; neither
// bound goes under 100 (plugins/contributions/header.rs).
const (
	pluginHeaderPanelWidth  = 480
	pluginHeaderPanelMargin = 32
	pluginHeaderPanelRoom   = 110
	pluginHeaderPanelLeast  = 100
)

func (r *Runtime) projectPluginComposer(view *ui.Context, cv *viewmodel.Conversation, comp *composer.State, context *composer.Context) {
	scope := composerPluginScope(r, cv, comp)
	registry := r.pluginRegistry(scope, cv.ID)
	comp.SetPluginControls(func(view *ui.Context, slot string, place composer.ControlPlace) {
		if registry != nil {
			r.renderPluginControls(view, registry, protocol.PluginUiSlot(slot), place)
		}
	})
	// Indicators and figures report a running conversation: a draft has no
	// usage yet.
	comp.Metrics = nil
	if scope.Session != nil {
		if registry != nil {
			context.Indicators = append(context.Indicators, r.pluginIndicators(registry)...)
		}
		r.projectComposerMetrics(comp, registry, r.composerMetricScope(cv, comp, *scope.Session))
	}
	r.projectPluginStatus(comp, context, scope, registry)
	if registry == nil {
		comp.SetPluginCommand(nil)
		return
	}
	commands := map[string]plugins.ContributionEntry{}
	for _, entry := range registry.Commands() {
		if entry.Declaration.Command == nil {
			continue
		}
		id := pluginControlIdentity(entry.Key)
		commands[id] = entry
		context.Commands = append(context.Commands, composer.Reference{
			ID: id, Source: "plugin-contribution", Kind: composer.Prompt,
			Label: "/" + entry.Declaration.Command.Name, Description: pluginLabel(entry.Declaration.Label, view.Locale()),
			Icon: pluginEntryIcon(entry), Group: "reference_group_plugins",
		})
	}
	comp.SetPluginCommand(func(reference composer.Reference) (string, bool) {
		if reference.Source != "plugin-contribution" {
			return "", false
		}
		entry, exists := commands[reference.ID]
		if !exists || entry.Declaration.Command == nil {
			return "", true
		}
		if entry.Declaration.Command.Kind == "message" {
			return "/" + entry.Declaration.Command.Name + " ", true
		}
		r.invokePluginControl(registry, entry.Key, "invoke", nil)
		return "", true
	})
}

func pluginEntryIcon(entry plugins.ContributionEntry) *ui.SVG {
	name := entry.Declaration.Icon
	if entry.State.Icon != nil {
		name = entry.State.Icon
	}
	if name != nil {
		if icon, err := icons.Plugin(*name); err == nil {
			return icon
		}
	}
	return icons.Settings2
}

func pluginEntryChoices(entry plugins.ContributionEntry) []protocol.PluginUiChoice {
	if entry.State.Choices != nil {
		return *entry.State.Choices
	}
	return entry.Declaration.Choices
}

func pluginEntryLabel(entry plugins.ContributionEntry, locale string) string {
	var value string
	_ = json.Unmarshal(entry.State.Value, &value)
	if entry.Declaration.Kind != "menu" || entry.State.Label == nil {
		var find func([]protocol.PluginUiChoice) string
		find = func(choices []protocol.PluginUiChoice) string {
			for _, choice := range choices {
				if choice.ID == value && len(choice.Children) == 0 {
					return pluginLabel(choice.Label, locale)
				}
				if label := find(choice.Children); label != "" {
					return label
				}
			}
			return ""
		}
		if label := find(pluginEntryChoices(entry)); label != "" {
			return label
		}
	}
	if entry.State.Label != nil {
		return pluginLabel(*entry.State.Label, locale)
	}
	return pluginLabel(entry.Declaration.Label, locale)
}

func (r *Runtime) invokePluginControl(registry *plugins.Registry, key plugins.ContributionKey, kind protocol.PluginUiEventKind, value any) {
	body, err := json.Marshal(value)
	if err == nil {
		err = registry.Invoke(key, kind, body)
	}
	if err != nil {
		r.Report(err)
	}
	r.localRuntime().wake()
}

func (r *Runtime) composerMetricScope(cv *viewmodel.Conversation, comp *composer.State, sessionID protocol.SessionID) shell.ComposerMetricScope {
	scope := shell.ComposerMetricScope{
		Node:        r.controller.Target().String(),
		Connected:   r.controller.Connected(),
		HasMessages: cv != nil && len(cv.Turns) > 0,
	}
	var config protocol.SessionConfig
	hasConfig := false
	if session, exists := r.session(cv.ID); exists {
		config = session.Config
		hasConfig = true
	} else if base, exists := r.composerBases[comp]; exists {
		config = base
		hasConfig = true
	}
	if comp != nil {
		if selected, _, err := r.composerConfig(comp, composer.Message{
			Model: comp.Model, Effort: comp.EffortName(nil, comp.Chosen(r.models())),
			Features: comp.Features, Mode: comp.Mode, Permission: comp.Permission,
		}); err == nil {
			config = selected
			hasConfig = true
		}
	}
	buildTarget := func(provider protocol.ConversationProvider, modelID string, roleName string, primary bool) shell.ComposerProviderTarget {
		target := shell.ComposerProviderTarget{
			Provider:     provider.ID.String(),
			ProviderName: provider.Name,
			ProviderRev:  provider.Revision,
			Model:        modelID,
			Auth:         provider.Authentication,
			Primary:      primary,
		}
		if provider.Binding != nil && *provider.Binding != nil {
			b := *provider.Binding
			if b.Package != nil {
				target.PluginPackage = b.Package.Name
			}
			if b.Adapter != nil {
				target.PluginProvider = b.Adapter.Adapter
			}
		}
		if provider.Credential != nil {
			if r.authorizations != nil && r.authorizations.credentialKey != "" {
				if cred, exists := r.authorizations.credentials[provider.Credential.ID]; exists && cred.Provider == provider.ID && !cred.Revoked {
					ref := *provider.Credential
					target.Credential = &ref
					target.CredRev = cred.Revision
				}
			} else {
				ref := *provider.Credential
				target.Credential = &ref
				target.CredRev = r.controller.CredentialMetadataRevision()
			}
		}
		if roleName != "" {
			target.Roles = []string{roleName}
		}
		return target
	}
	snap := r.snapshot()
	providersByID := make(map[protocol.ProviderID]protocol.ConversationProvider, len(snap.Providers))
	for _, provider := range snap.Providers {
		if provider.Enabled {
			providersByID[provider.ID] = provider
		}
	}
	var teamTargets []shell.ComposerProviderTarget
	targetIdx := map[protocol.ProviderID]int{}
	addProviderTarget := func(provID protocol.ProviderID, modelID, roleName string, primary bool) {
		provider, ok := providersByID[provID]
		if !ok {
			return
		}
		if idx, exists := targetIdx[provID]; exists {
			if primary {
				teamTargets[idx].Primary = true
				if modelID != "" {
					teamTargets[idx].Model = modelID
				}
			}
			if roleName != "" && !slices.Contains(teamTargets[idx].Roles, roleName) {
				teamTargets[idx].Roles = append(teamTargets[idx].Roles, roleName)
			}
			return
		}
		targetIdx[provID] = len(teamTargets)
		teamTargets = append(teamTargets, buildTarget(provider, modelID, roleName, primary))
	}
	if hasConfig {
		scope.Model = config.Model
		if provider, ok := providersByID[config.Provider]; ok {
			t := buildTarget(provider, config.Model, "", true)
			scope.Provider = t.Provider
			scope.ProviderName = t.ProviderName
			scope.ProviderRev = t.ProviderRev
			scope.Auth = t.Auth
			scope.Credential = t.Credential
			scope.CredRev = t.CredRev
			scope.PluginPackage = t.PluginPackage
			scope.PluginProvider = t.PluginProvider
			primaryRole := ""
			if sess, exists := r.session(cv.ID); exists {
				primaryRole = r.sessionRoleDisplayName(sess)
			}
			addProviderTarget(provider.ID, config.Model, primaryRole, true)
		}
	}
	// Collect team members' providers and child subagent sessions' providers
	// so the quota popover shows every quota-bearing model used by the team.
	var teamID protocol.TeamID
	if sess, exists := r.session(cv.ID); exists && sess.Roles.Team != nil {
		teamID = sess.Roles.Team.ID
	} else if comp != nil && comp.Team != "" {
		if parsed, err := protocol.ParseTeamID(comp.Team); err == nil {
			teamID = parsed
		}
	}
	if teamID != (protocol.TeamID{}) {
		rolesByID := make(map[protocol.RoleID]protocol.RoleProfile, len(snap.Roles))
		for _, role := range snap.Roles {
			rolesByID[role.ID] = role
		}
		for _, team := range snap.Teams {
			if team.ID != teamID {
				continue
			}
			for _, memberID := range team.Members {
				role, ok := rolesByID[memberID]
				if !ok {
					continue
				}
				rm := role.Model
				if override, hasOv := team.MemberModels[memberID]; hasOv {
					rm = &override
				}
				if rm != nil && rm.Provider != (protocol.ProviderID{}) {
					addProviderTarget(rm.Provider, rm.Model, role.Name, false)
				}
			}
			break
		}
	}
	for _, s := range snap.Sessions {
		if s.Delegation != nil && *s.Delegation != nil && (**s.Delegation).Session == sessionID && s.Config.Provider != (protocol.ProviderID{}) {
			addProviderTarget(s.Config.Provider, s.Config.Model, r.sessionRoleDisplayName(s), false)
		}
	}
	// Also include composer-selected member overrides if any team member was
	// switched locally in the composer.
	if comp != nil {
		for _, mm := range comp.MemberModels {
			if mm == nil || mm.Model == "" {
				continue
			}
			if prov, model, ok := r.composerModel(mm.Model); ok {
				addProviderTarget(prov.ID, model.ID, "", false)
			}
		}
	}
	scope.TeamProviders = teamTargets
	if history, loaded := r.conversationState(sessionID); loaded {
		scope.Statistics = history.Snapshot.Statistics
		if len(history.Snapshot.Page.Runs) != 0 {
			scope.HasMessages = true
		}
	}
	return scope
}

// pluginIndicators are the composer slot's indicators as the toolbar's rings.
func (r *Runtime) pluginIndicators(registry *plugins.Registry) []composer.Indicator {
	var rings []composer.Indicator
	for _, entry := range registry.Entries(protocol.PluginUiSlotComposer) {
		if entry.Declaration.Kind != "indicator" || r.legacyPluginControlReplaced(entry.Key.Package, entry.Declaration) {
			continue
		}
		// An unknown indicator's ring is the track alone, with no tooltip
		// (indicatorHint).
		ring := composer.Indicator{ID: entry.Key.Package.Name + ":" + entry.Key.ID, Start: entry.Declaration.Align == protocol.PluginUiAlignStart}
		var indicator protocol.PluginUiIndicator
		if json.Unmarshal(entry.State.Value, &indicator) == nil && string(entry.State.Value) != "null" {
			ring.Loading, ring.Hint = indicator.Loading, indicatorHint(indicator)
			if indicator.Percent != nil {
				ring.Percent = *indicator.Percent
			}
			switch indicator.Tone {
			case "warning":
				ring.Tone = kit.Caution
			case "danger":
				ring.Tone = kit.Negative
			}
		}
		if entry.Declaration.Handler != nil {
			ring.Open, ring.Disabled = indicator.Open, !entry.State.Enabled
			ring.Panel = func(view *ui.Context) {
				ui.Column(view).Width(320).Padding(8).Children(func() { r.renderPluginContribution(view, entry.Key) })
			}
			ring.Toggle = func(open bool) { r.invokePluginControl(registry, entry.Key, "change", open) }
		}
		rings = append(rings, ring)
	}
	return rings
}

// renderPluginControls builds a slot's controls for one place. The composer
// slot's are split by their alignment between the toolbar's groups, or are
// all rows of the settings popover; its indicators are the toolbar's rings
// (pluginIndicators) and the worktree actions the location menu already has
// are left out. The header shows no indicator or metric. The statistics and
// footer slots are not controls: their figures are the context bar's
// (projectPluginMetrics).
func (r *Runtime) renderPluginControls(view *ui.Context, registry *plugins.Registry, slot protocol.PluginUiSlot, place composer.ControlPlace) {
	for _, entry := range registry.Entries(slot) {
		if r.legacyPluginControlReplaced(entry.Key.Package, entry.Declaration) {
			continue
		}
		kind := entry.Declaration.Kind
		switch slot {
		case protocol.PluginUiSlotComposer:
			end := entry.Declaration.Align == protocol.PluginUiAlignEnd
			if kind == "indicator" || place != composer.ControlMenu && end != (place == composer.ControlEnd) {
				continue
			}
		case protocol.PluginUiSlotHeader:
			if kind == "indicator" || kind == "metric" {
				continue
			}
		case protocol.PluginUiSlotStatistics, protocol.PluginUiSlotFooter:
			continue
		}
		r.renderPluginControl(view.Key(pluginControlIdentity(entry.Key)), registry, entry, place == composer.ControlMenu)
	}
}

// renderPluginControl is one control: in the header Kit's icon button at the
// header's size, as the native ones; as a row of the composer's settings
// popover; on the context bar the bar's small button; elsewhere the
// composer's round ghost button.
func (r *Runtime) renderPluginControl(view *ui.Context, registry *plugins.Registry, entry plugins.ContributionEntry, row bool) {
	identity := pluginControlIdentity(entry.Key)
	if r.pluginControls == nil {
		r.pluginControls = map[string]*pluginControlPresentation{}
	}
	state := r.pluginControls[identity]
	if state == nil {
		state = &pluginControlPresentation{key: entry.Key, header: entry.Declaration.Slot == protocol.PluginUiSlotHeader}
		r.pluginControls[identity] = state
	}
	state.shown = true
	label, icon := pluginEntryLabel(entry, view.Locale()), pluginEntryIcon(entry)
	palette := theme.Of(view)
	selected := false
	_ = json.Unmarshal(entry.State.Value, &selected)
	header := entry.Declaration.Slot == protocol.PluginUiSlotHeader
	if entry.Retry {
		if header {
			kit.IconButton(view.Key(identity+"/retry"), icons.RotateCw, label+" · "+i18n.T(view, "plugins_retry"), shell.HeaderButton, false).
				OnClick(func() { r.retryPluginContribution(entry.Key) })
			return
		}
		kit.Ghost(view, label, false).Disabled(true)
		kit.IconButton(view.Key(identity+"/retry"), icons.RotateCw, i18n.T(view, "plugins_retry"), 28, false).
			OnClick(func() { r.retryPluginContribution(entry.Key) })
		return
	}
	var indicator protocol.PluginUiIndicator
	if entry.Declaration.Kind == "indicator" {
		_ = json.Unmarshal(entry.State.Value, &indicator)
		selected = indicator.Open
		// A header button keeps the package's label as its name while the
		// value is unknown; a ring elsewhere has no tooltip then.
		if hint := indicatorHint(indicator); hint != "" || !header {
			label = hint
		}
	}
	look := func(button ui.Element) {
		button.Disabled(!entry.State.Enabled)
		switch {
		case header:
			kit.IconLook(view, button, icon, label, "", shell.HeaderButton, selected)
			return
		case row:
			composer.MenuRow(view, kit.GhostLook(view, button, selected).Label(label), icon, label, palette.Foreground, nil)
			return
		}
		if entry.Declaration.Slot == protocol.PluginUiSlotProject {
			// The overview's own secondary button, as New terminal beside it.
			kit.SecondaryLook(view, button.Label(label)).Children(func() {
				if entry.State.Loading {
					kit.Busy(view)
				} else {
					ui.Icon(view, icon).FontSize(16)
				}
				ui.Text(view, label).FontSize(kit.RowFont)
			})
			return
		}
		if entry.Declaration.Slot == protocol.PluginUiSlotContext && entry.Declaration.Kind != "indicator" {
			// The context bar's own look, as the project and worktree beside it.
			composer.ContextButton(view, button, icon, label, selected, entry.Declaration.Kind == "select" || entry.Declaration.Kind == "menu")
			return
		}
		kit.GhostLook(view, button, selected).Label(label).
			Height(32).PaddingX(12).Gap(6).Radius(16).TextColor(palette.Foreground).
			Children(func() {
				if entry.State.Loading {
					kit.Busy(view)
				} else if entry.Declaration.Kind == "indicator" {
					kit.Ring(view, indicatorPercent(indicator), indicator.Loading, indicatorTone(indicator), label)
				} else {
					ui.Icon(view, icon).FontSize(16)
				}
				if entry.Declaration.Slot != "model" && entry.Declaration.Kind != "indicator" {
					ui.Text(view, label).FontSize(kit.RowFont).SingleLine()
				}
			})
		if entry.Declaration.Slot == "model" || entry.Declaration.Kind == "indicator" {
			kit.Tooltip(view, button, label)
		}
	}
	switch entry.Declaration.Kind {
	case "select", "menu":
		kit.MenuButton(view, identity, look, func(menu *kit.Menu) {
			r.pluginChoiceMenu(view, menu, registry, entry, pluginEntryChoices(entry), entry.State.Enabled)
		}, kit.MenuOptions{At: ui.AnchorTopStart, Self: ui.AnchorBottomStart, MaxHeight: 360})
	case "picker":
		button := ui.ButtonBase(view)
		look(button)
		button.OnClick(func() {
			state.open, state.query, state.previous, state.selected = true, "", "", 0
			r.invokePluginControl(registry, entry.Key, "search", "")
		})
		r.pluginChoicePicker(view, registry, entry, state)
	case "popover", "indicator":
		button := ui.ButtonBase(view)
		if header && entry.Declaration.Kind == "popover" {
			// The header's popover is the window's to open and close
			// (plugins/contributions/header.rs): the package draws the panel
			// and hears nothing of it. Asked with a change event, a package
			// that does not answer one, as the statistics package's context
			// panel, never opened it, and the pending interaction disabled
			// the button.
			if entry.Declaration.Handler == nil {
				state.open = false
			}
			selected = state.open
			look(button)
			if entry.Declaration.Handler == nil {
				return
			}
			button.HasPopup(ui.PopupDialog).Expanded(state.open).OnClick(func() { state.open = !state.open })
			width, height := view.Size()
			panel := kit.Popover(view, button, &state.open, func() {
				ui.Scroll(view.Key("panel")).FillWidth().MaxHeight(max(height-pluginHeaderPanelRoom, pluginHeaderPanelLeast)).Children(func() {
					r.renderPluginContribution(view, entry.Key)
				})
			})
			if panel != (ui.Element{}) {
				declared := float32(pluginHeaderPanelWidth)
				if entry.Declaration.Width != nil {
					declared = float32(*entry.Declaration.Width)
				}
				panel.AttachTo(button, ui.AnchorBottomEnd, ui.AnchorTopEnd).Padding(0).
					Width(max(min(declared, width-pluginHeaderPanelMargin), pluginHeaderPanelLeast))
			}
			return
		}
		look(button)
		if entry.Declaration.Handler == nil {
			return
		}
		state.open = selected
		button.HasPopup(ui.PopupDialog).OnClick(func() {
			r.invokePluginControl(registry, entry.Key, "change", !state.open)
		})
		wasOpen := state.open
		panel := kit.Popover(view, button, &state.open, func() {
			r.renderPluginContribution(view, entry.Key)
		})
		if panel != (ui.Element{}) {
			if header {
				panel.AttachTo(button, ui.AnchorBottomEnd, ui.AnchorTopEnd).Width(320).Padding(12)
			} else {
				panel.AttachTo(button, ui.AnchorTopStart, ui.AnchorBottomStart).Width(320).Padding(12)
			}
		}
		if wasOpen && !state.open {
			r.invokePluginControl(registry, entry.Key, "change", false)
		}
	case "metric":
		value := string(entry.State.Value)
		if value == "null" || value == "" {
			value = i18n.T(view, "composer_metric_unknown")
		} else {
			var text string
			if json.Unmarshal(entry.State.Value, &text) == nil {
				value = text
			}
		}
		kit.Tooltip(view, ui.Text(view, value).FontSize(kit.CaptionFont).TextColor(palette.MutedForeground), label)
	default:
		button := ui.ButtonBase(view)
		look(button)
		button.OnClick(func() {
			if entry.Declaration.Kind == "toggle" {
				r.invokePluginControl(registry, entry.Key, "change", !selected)
			} else {
				r.invokePluginControl(registry, entry.Key, "invoke", nil)
			}
		})
	}
}

func (r *Runtime) pluginControlsAfterFrame() {
	for identity, presentation := range r.pluginControls {
		if presentation.header && !presentation.shown {
			presentation.open = false
		}
		presentation.shown = false
		if owner, _ := r.pluginContribution(presentation.key); owner == nil {
			delete(r.pluginControls, identity)
		}
	}
}

func (r *Runtime) pluginChoiceMenu(view *ui.Context, menu *kit.Menu, registry *plugins.Registry, entry plugins.ContributionEntry, choices []protocol.PluginUiChoice, enabled bool) {
	var selected string
	_ = json.Unmarshal(entry.State.Value, &selected)
	group := ""
	for _, choice := range choices {
		if choice.Group != nil {
			label := pluginLabel(*choice.Group, view.Locale())
			if label != group {
				if group != "" {
					menu.Separator()
				}
				group = label
				menu.Item(label).Disabled(true).Chosen()
			}
		}
		label := pluginLabel(choice.Label, view.Locale())
		if len(choice.Children) > 0 {
			menu.Submenu(label, func(child *kit.Menu) {
				r.pluginChoiceMenu(view, child, registry, entry, choice.Children, enabled && choice.Enabled)
			}).Disabled(!enabled || !choice.Enabled)
			continue
		}
		item := menu.Item(label).Disabled(!enabled || !choice.Enabled).Checked(choice.ID == selected)
		if choice.Description != nil {
			item.Description(pluginLabel(*choice.Description, view.Locale()))
		}
		if choice.Icon != nil {
			if icon, err := icons.Plugin(*choice.Icon); err == nil {
				item.Icon(icon)
			}
		}
		if item.Chosen() {
			r.invokePluginControl(registry, entry.Key, "change", choice.ID)
		}
	}
}

func (r *Runtime) pluginChoicePicker(view *ui.Context, registry *plugins.Registry, entry plugins.ContributionEntry, state *pluginControlPresentation) {
	if !state.open {
		return
	}
	var items []kit.CommandItem
	for _, choice := range pluginEntryChoices(entry) {
		label := pluginLabel(choice.Label, view.Locale())
		if !strings.Contains(strings.ToLower(label), strings.ToLower(state.query)) {
			continue
		}
		item := kit.CommandItem{ID: choice.ID, Label: label, Disabled: !entry.State.Enabled || !choice.Enabled}
		if choice.Description != nil {
			item.Detail = pluginLabel(*choice.Description, view.Locale())
		}
		if choice.Group != nil {
			item.Group = pluginLabel(*choice.Group, view.Locale())
		}
		if choice.Icon != nil {
			item.Icon, _ = icons.Plugin(*choice.Icon)
		}
		items = append(items, item)
	}
	kit.Command(view, "plugin-picker", &state.open, &state.query, &state.selected, items,
		kit.CommandProps{Placeholder: i18n.T(view, "connection_search"), Empty: i18n.T(view, "connection_search_empty")}, func(index int) {
			r.invokePluginControl(registry, entry.Key, "change", items[index].ID)
			state.open = false
		})
	if state.query != state.previous {
		state.previous = state.query
		r.invokePluginControl(registry, entry.Key, "search", state.query)
	}
}

// indicatorHint is a published indicator's tooltip. One without a measure
// while nothing loads is unknown and has none, whatever placeholder the
// package sends for it (the statistics package sends "0").
func indicatorHint(indicator protocol.PluginUiIndicator) string {
	if indicator.Percent == nil && !indicator.Loading {
		return ""
	}
	return indicator.Hint
}

// indicatorPercent and indicatorTone are a published indicator as Kit's ring
// takes it: an unmeasured value is 0, any tone but warning and danger muted.
func indicatorPercent(indicator protocol.PluginUiIndicator) float64 {
	if indicator.Percent == nil {
		return 0
	}
	return *indicator.Percent
}

func indicatorTone(indicator protocol.PluginUiIndicator) kit.Tone {
	switch indicator.Tone {
	case "warning":
		return kit.Caution
	case "danger":
		return kit.Negative
	}
	return kit.Neutral
}
