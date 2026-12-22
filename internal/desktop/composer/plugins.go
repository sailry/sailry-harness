package composer

import "github.com/egoist/mygo/ui"

type StatusCallbacks struct {
	Enabled func(string) bool
	Open    func(string) bool
	SetOpen func(string, bool) bool
	Render  func(*ui.Context, string) bool
}

// ControlPlace is where a slot's package controls are asked for. The
// composer slot has the toolbar's start and end groups, by each control's
// alignment, and the compact settings popover, which takes them all as rows;
// the other slots have one place, ControlStart.
type ControlPlace int

const (
	ControlStart ControlPlace = iota
	ControlEnd
	ControlMenu
)

type pluginControls struct {
	scope  any
	render func(*ui.Context, string, ControlPlace)
}

func (state *State) SetPluginControls(render func(*ui.Context, string, ControlPlace)) {
	state.pluginControls = nil
	if render != nil {
		state.pluginControls = &pluginControls{render: render}
	}
}

// BindPluginControls keeps the slot mounted while its owner and registry
// match. Each slot tracks changes to its own entries inside the renderer.
func BindPluginControls[K comparable](state *State, scope K, render func(*ui.Context, string, ControlPlace)) {
	if current := state.pluginControls; current != nil && current.scope == any(scope) {
		return
	}
	state.pluginControls = &pluginControls{scope: scope, render: render}
}

func (state *State) SetPluginCommand(command func(Reference) (string, bool)) {
	state.pluginCommand = command
}

func (state *State) SetStatusCallbacks(callbacks *StatusCallbacks) {
	state.statusCallbacks = callbacks
}

func (state *State) renderPluginControls(view *ui.Context, slot string, place ControlPlace) {
	if state.pluginControls != nil {
		state.pluginControls.render(view, slot, place)
	}
}
