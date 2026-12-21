package settings

import (
	"github.com/egoist/mygo/ui"
)

// The shell projects controller data into ordinary Go fields. Signals belong to
// a model, not a window: a floating editor can be bound to another model.
type settingsView struct {
	revision    *ui.Signal[uint64]
	teamCatalog *ui.Signal[uint64]
	theme       themeDetails
}

// ObserveTeamCatalog scopes provider changes to model controls, not the
// surrounding editor and its text inputs.
func (m *Model) ObserveTeamCatalog() {
	if m.view.teamCatalog == nil {
		m.view.teamCatalog = ui.NewSignal(uint64(0))
	}
	m.view.teamCatalog.Get()
}

type routeKey struct {
	section Section
	native  *NativePage
	plugin  *PluginPage
}

func (s *State) routeKey() routeKey {
	section, native, plugin := s.activePage()
	return routeKey{section, native, plugin}
}

func (s *State) routeSignal() *ui.Signal[routeKey] {
	if s.route == nil {
		s.route = ui.NewSignal(s.routeKey())
	}
	return s.route
}

// Refresh publishes shell changes without replacing the mounted settings frame.
func (s *State) Refresh() {
	if s.route != nil {
		s.route.Set(s.routeKey())
	}
	if s.floating != nil {
		s.floating.Set(s.Floating)
	}
	if s.Model != nil {
		s.Model.Refresh()
	}
}

func (m *Model) observe() uint64 {
	if m.view.revision == nil {
		m.view.revision = ui.NewSignal(uint64(0))
	}
	return m.view.revision.Get()
}

// Refresh publishes a controller update to the mounted sections of this model.
func (m *Model) Refresh() {
	if rev := m.view.revision; rev != nil {
		rev.Set(rev.Peek() + 1)
	}
	m.Keys.refresh()
}

// bind mirrors a native control into a draft field. Only edits from that
// control are written back; mounting a row never commits its initial value.
func bind[T comparable](field *T, changed ...func()) *ui.Signal[T] {
	value := ui.NewSignal(*field)
	ui.Watch(value.Get, func(v, _ T) {
		if *field == v {
			return
		}
		*field = v
		for _, fn := range changed {
			fn()
		}
	})
	return value
}

func textInput(field *string) *ui.TextInputElement {
	value := ui.NewSignal(*field)
	return ui.TextInput(value).OnChange(func() { *field = value.Peek() })
}
