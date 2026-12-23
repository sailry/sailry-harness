package live

import (
	"encoding/json"
	"slices"
	"strings"

	sty "github.com/egoist/mygo/style"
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
	visits   int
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
	r.localRuntime().App.TrackComposerRegistry(registry)
	if registry == nil {
		comp.SetPluginControls(nil)
	} else {
		type owner struct {
			runtime  *Runtime
			registry *plugins.Registry
		}
		composer.BindPluginControls(comp, owner{r, registry}, func(view *ui.Context, slot string, place composer.ControlPlace) {
			r.renderPluginControls(view, registry, protocol.PluginUiSlot(slot), place)
		})
	}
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
	session, hasSession := r.session(cv.ID)
	config, hasConfig := r.composerBases[comp]
	if hasSession {
		config, hasConfig = session.Config, true
	}
	// Metrics need the selected provider and model, not a submission's effort,
	// permissions and feature map. Resolve them with the same picker checks.
	if comp != nil {
		if provider, model, ok := r.composerModel(comp.Model); ok {
			config.Provider, config.Model, hasConfig = provider.ID, model.ID, true
		}
	}
	buildTarget := func(provider *protocol.ConversationProvider, modelID string, roleName string, primary bool) shell.ComposerProviderTarget {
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
	providersByID := make(map[protocol.ProviderID]*protocol.ConversationProvider, len(snap.Providers))
	for i := range snap.Providers {
		provider := &snap.Providers[i]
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
			if roleName != "" && !slices.Contains(teamTargets[idx].Roles, roleName) {
				teamTargets[idx].Roles = append(teamTargets[idx].Roles, roleName)
			}
			return
		}
		targetIdx[provID] = len(teamTargets)
		target := buildTarget(provider, modelID, roleName, primary)
		teamTargets = append(teamTargets, target)
		if primary {
			scope.Provider = target.Provider
			scope.ProviderName = target.ProviderName
			scope.ProviderRev = target.ProviderRev
			scope.Auth = target.Auth
			scope.Credential = target.Credential
			scope.CredRev = target.CredRev
			scope.PluginPackage = target.PluginPackage
			scope.PluginProvider = target.PluginProvider
		}
	}
	if hasConfig {
		scope.Model = config.Model
		primaryRole := ""
		if hasSession {
			primaryRole = r.sessionRoleDisplayName(session)
		}
		addProviderTarget(config.Provider, config.Model, primaryRole, true)
	}
	// Collect team members' providers and child subagent sessions' providers
	// so the quota popover shows every quota-bearing model used by the team.
	var teamID protocol.TeamID
	if hasSession && session.Roles.Team != nil {
		teamID = session.Roles.Team.ID
	} else if comp != nil && comp.Team != "" {
		if parsed, err := protocol.ParseTeamID(comp.Team); err == nil {
			teamID = parsed
		}
	}
	if teamID != (protocol.TeamID{}) {
		rolesByID := make(map[protocol.RoleID]*protocol.RoleProfile, len(snap.Roles))
		for i := range snap.Roles {
			role := &snap.Roles[i]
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
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		if s.Delegation != nil && *s.Delegation != nil && (**s.Delegation).Session == sessionID && s.Config.Provider != (protocol.ProviderID{}) {
			addProviderTarget(s.Config.Provider, s.Config.Model, r.sessionRoleDisplayName(*s), false)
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
				ui.Column().Style(sty.Width(320), sty.Padding(8)).Children(func() { r.renderPluginContribution(view, entry.Key) })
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
	root := r.localRuntime()
	root.holdPluginRegistry(registry)
	ui.For(func() []plugins.ContributionEntry {
		root.App.Observe()
		return registry.Entries(slot)
	}, func(entry plugins.ContributionEntry) string { return pluginControlIdentity(entry.Key) }, func(entry plugins.ContributionEntry) {
		if r.legacyPluginControlReplaced(entry.Key.Package, entry.Declaration) {
			return
		}
		kind := entry.Declaration.Kind
		switch slot {
		case protocol.PluginUiSlotComposer:
			end := entry.Declaration.Align == protocol.PluginUiAlignEnd
			if kind == "indicator" || place != composer.ControlMenu && end != (place == composer.ControlEnd) {
				return
			}
		case protocol.PluginUiSlotHeader:
			if kind == "indicator" || kind == "metric" {
				return
			}
		case protocol.PluginUiSlotStatistics, protocol.PluginUiSlotFooter:
			return
		}
		r.renderPluginControl(view, registry, entry, place == composer.ControlMenu)
	})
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
	state.visits++
	ui.OnCleanup(func() {
		state.visits--
		if state.visits == 0 && state.header {
			state.open = false
		}
	})
	label, icon := pluginEntryLabel(entry, view.Locale()), pluginEntryIcon(entry)
	foreground := func() sty.Color { return theme.Of(view).Foreground }
	selected := false
	_ = json.Unmarshal(entry.State.Value, &selected)
	header := entry.Declaration.Slot == protocol.PluginUiSlotHeader
	if entry.Retry {
		if header {
			kit.IconButton(view, icons.RotateCw, label+" "+i18n.T(view, "plugins_retry"), shell.HeaderButton, false).Key(identity + "/retry").
				OnClick(func() { r.retryPluginContribution(entry.Key) })
			return
		}
		kit.Ghost(view, label, false).Disabled(true)
		kit.IconButton(view, icons.RotateCw, i18n.T(view, "plugins_retry"), 28, false).Key(identity + "/retry").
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
			composer.MenuRow(view, kit.GhostLook(view, button, selected).Label(label), icon, label, foreground, nil)
			return
		}
		if entry.Declaration.Slot == protocol.PluginUiSlotProject {
			// The overview's own secondary button, as New terminal beside it.
			kit.SecondaryLook(view, button.Label(label)).Children(func() {
				if entry.State.Loading {
					kit.Busy(view)
				} else {
					ui.Icon(icon).Style(sty.FontSize(16))
				}
				ui.Text(label).Style(sty.FontSize(kit.RowFont))
			})
			return
		}
		if entry.Declaration.Slot == protocol.PluginUiSlotContext && entry.Declaration.Kind != "indicator" {
			// The context bar's own look, as the project and worktree beside it.
			composer.ContextButton(view, button, icon, label, selected, entry.Declaration.Kind == "select" || entry.Declaration.Kind == "menu")
			return
		}
		kit.GhostLook(view, button, selected).Label(label).Style(sty.Height(32), sty.PaddingX(12), sty.Gap(6), sty.Radius(16), sty.TextColor(foreground)).
			Children(func() {
				if entry.State.Loading {
					kit.Busy(view)
				} else if entry.Declaration.Kind == "indicator" {
					kit.Ring(view, indicatorPercent(indicator), indicator.Loading, indicatorTone(indicator), label)
				} else {
					ui.Icon(icon).Style(sty.FontSize(16))
				}
				if entry.Declaration.Slot != "model" && entry.Declaration.Kind != "indicator" {
					ui.Text(label).Style(sty.FontSize(kit.RowFont), sty.SingleLine(true))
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
		}, kit.MenuOptions{At: sty.AnchorTopStart, Self: sty.AnchorBottomStart, MaxHeight: 360})
	case "picker":
		button := ui.ButtonBase().Key(identity)
		look(button)
		r.pluginChoicePicker(view, button, registry, entry, state)
	case "popover", "indicator":
		button := ui.ButtonBase().Key(identity)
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
			open := ui.NewSignal(state.open)
			ui.Watch(open.Get, func(v, _ bool) { state.open = v })
			button.HasPopup(ui.PopupDialog).Expanded(open).OnClick(func() { open.Set(!open.Peek()) })
			size := view.Size()
			declared := float32(pluginHeaderPanelWidth)
			if entry.Declaration.Width != nil {
				declared = float32(*entry.Declaration.Width)
			}
			kit.Popover(view, button, open, func(panel ui.Element) {
				panel.Style(sty.Padding(0), sty.Width(func() float32 {
					return max(min(declared, size.Get().Width-pluginHeaderPanelMargin), pluginHeaderPanelLeast)
				}))
				ui.ScrollView().Key("panel").Style(sty.Width(sty.Fill), sty.MaxHeight(func() float32 { return max(size.Get().Height-pluginHeaderPanelRoom, pluginHeaderPanelLeast) })).Children(func() { r.renderPluginContribution(view, entry.Key) })
			}, ui.Placement{Side: ui.SideBottom, Align: sty.End})
			return
		}
		look(button)
		if entry.Declaration.Handler == nil {
			return
		}
		open := ui.NewSignal(selected)
		button.HasPopup(ui.PopupDialog).Expanded(open).OnClick(func() { r.invokePluginControl(registry, entry.Key, "change", !open.Peek()) })
		placement := ui.Placement{Side: ui.SideTop, Align: sty.Start}
		if header {
			placement = ui.Placement{Side: ui.SideBottom, Align: sty.End}
		}
		kit.Popover(view, button, open, func(panel ui.Element) {
			panel.Style(sty.Width(320), sty.Padding(12))
			r.renderPluginContribution(view, entry.Key)
		}, placement)
		ui.Watch(open.Get, func(v, was bool) {
			state.open = v
			if was && !v {
				r.invokePluginControl(registry, entry.Key, "change", false)
			}
		})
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
		kit.Tooltip(view, ui.Text(value).Style(sty.FontSize(kit.CaptionFont), sty.TextColor(func() sty.Color { return theme.Of(view).MutedForeground })), label)
	default:
		button := ui.ButtonBase().Key(identity)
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
		if presentation.visits > 0 {
			continue
		}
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
				menu.Item(label).Disabled(true)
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

func (r *Runtime) pluginChoicePicker(view *ui.Context, button ui.Element, registry *plugins.Registry, entry plugins.ContributionEntry, state *pluginControlPresentation) {
	open := ui.NewSignal(state.open)
	query := ui.NewSignal(state.query)
	selected := ui.NewSignal(state.selected)
	ui.Watch(open.Get, func(v, _ bool) { state.open = v })
	ui.Watch(selected.Get, func(v, _ int) { state.selected = v })
	ui.Watch(query.Get, func(v, _ string) {
		state.query = v
		if open.Peek() && state.previous != v {
			state.previous = v
			r.invokePluginControl(registry, entry.Key, "search", v)
		}
	})
	button.OnClick(func() {
		state.previous = ""
		query.Set("")
		selected.Set(0)
		open.Set(true)
		r.invokePluginControl(registry, entry.Key, "search", "")
	})
	items := func() []kit.CommandItem {
		var items []kit.CommandItem
		search := strings.ToLower(query.Get())
		for _, choice := range pluginEntryChoices(entry) {
			label := pluginLabel(choice.Label, view.Locale())
			if !strings.Contains(strings.ToLower(label), search) {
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
		return items
	}
	kit.Command(view, pluginControlIdentity(entry.Key), open, query, selected, items, kit.CommandProps{Placeholder: i18n.T(view, "connection_search"), Empty: i18n.T(view, "connection_search_empty")}, func(index int) {
		choices := items()
		if index >= 0 && index < len(choices) {
			open.Set(false)
			r.invokePluginControl(registry, entry.Key, "change", choices[index].ID)
		}
	})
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
