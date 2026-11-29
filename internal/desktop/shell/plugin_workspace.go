package shell

import "github.com/egoist/mygo/ui"

// PluginWorkspacePrefs belong to one workspace, including the core Files
// and Git pages. Conversation panels and other workspaces keep their own
// widths and fold choices.
type PluginWorkspacePrefs struct {
	Width  float32 `json:"width"`
	Folded bool    `json:"folded,omitempty"`
}

// SetPluginWorkspace projects the mounted Workspace's constraints. A default
// width initializes a Workspace once; subsequent projections preserve drags.
func (a *App) SetPluginWorkspace(key string, minNavigation, minDetails, defaultDetails float32) {
	a.setPluginWorkspace(key, minNavigation, minDetails, defaultDetails, false)
}

// pluginDetailsMax is the widest a side column of details grows.
const pluginDetailsMax = 480

// setPluginWorkspace is SetPluginWorkspace, with wide details (see
// WorkspaceSlots.WideDetails) kept at 0 until dragged, meaning half of the
// main area, and not held to the side column's maximum.
func (a *App) setPluginWorkspace(key string, minNavigation, minDetails, defaultDetails float32, wide bool) {
	a.pluginWorkspace = key
	a.pluginDetailsWide = wide
	a.pluginNavigationMin = min(max(minNavigation, 0), NavMax)
	a.pluginDetailsMin = min(max(minDetails, 0), pluginDetailsMax)
	a.pluginDetailsDefault = min(max(defaultDetails, 260), pluginDetailsMax)
	if wide {
		a.pluginDetailsDefault = 0
	}
	state := a.pluginWorkspacePrefs()
	if !wide {
		state.Width = min(max(state.Width, a.pluginDetailsMin), pluginDetailsMax)
	}
}

func (a *App) pluginWorkspacePrefs() *PluginWorkspacePrefs {
	if a.pluginWorkspaces == nil {
		a.pluginWorkspaces = map[string]*PluginWorkspacePrefs{}
	}
	state := a.pluginWorkspaces[a.pluginWorkspace]
	if state == nil {
		width := a.pluginDetailsDefault
		if width == 0 && !a.pluginDetailsWide {
			width = 400
		}
		state = &PluginWorkspacePrefs{Width: width}
		a.pluginWorkspaces[a.pluginWorkspace] = state
	}
	return state
}

func (a *App) savedPluginWorkspaces() map[string]PluginWorkspacePrefs {
	if len(a.pluginWorkspaces) == 0 {
		return nil
	}
	states := make(map[string]PluginWorkspacePrefs, len(a.pluginWorkspaces))
	for key, state := range a.pluginWorkspaces {
		states[key] = *state
	}
	return states
}

func (a *App) clampNavigation(width float32) float32 {
	if a.Page == PluginPage || a.Page == a.nativeWorkspacePage {
		width = max(width, a.pluginNavigationMin)
	}
	return ClampNav(width)
}

func (a *App) clampPluginDetails(width, window, navigation float32) float32 {
	room := window - RailWidth - navigation
	if a.pluginDetailsWide {
		if width <= 0 {
			width = room / 2
		}
		return max(min(width, room-MainMin), a.pluginDetailsMin)
	}
	return max(min(width, pluginDetailsMax, room-MainMin), a.pluginDetailsMin)
}

func (a *App) workspaceSlots() WorkspaceSlots {
	if a.Page == PluginPage {
		return WorkspaceSlots{Navigation: a.PluginNavigation, Details: a.PluginDetails, DetailsHeader: a.PluginDetailsHeader, DetailsLabel: a.PluginDetailsLabel}
	}
	if a.nativeWorkspacePage == a.Page {
		return a.nativeWorkspace
	}
	return WorkspaceSlots{}
}

func workspaceSlot(c *ui.Context, draw func(*ui.Context)) {
	target := c.Key("workspace-slot")
	ui.Column(target).Fill().MinWidth(0).MinHeight(0).Children(func() { draw(target) })
}
