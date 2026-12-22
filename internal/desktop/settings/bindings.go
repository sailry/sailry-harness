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

// ObserveValue tracks a setting without making the surrounding controls
// depend on every host notification.
func ObserveValue[T comparable](m *Model, read func() T) func() T {
	return ui.NewMemo(func() T {
		m.observe()
		return read()
	}).Get
}

// ObserveRows owns the last displayed values. Host adapters may replace a
// slice with an equal copy or edit it in place. Copy only on a real change.
func ObserveRows[T comparable](m *Model, read func() []T) func() []T {
	return ObserveRowsBy(m, read, func(t T) T { return t })
}

// ObserveRowsBy compares only what the row displays. The projection should
// return values independent of any mutable storage in the underlying slice.
func ObserveRowsBy[T any, R comparable](m *Model, read func() []T, project func(T) R) func() []R {
	var snapshot *[]R
	value := ObserveValue(m, func() *[]R {
		rows := read()
		if snapshot != nil && len(*snapshot) == len(rows) {
			same := true
			for i, row := range rows {
				if project(row) != (*snapshot)[i] {
					same = false
					break
				}
			}
			if same {
				return snapshot
			}
		}
		next := make([]R, len(rows))
		for i, row := range rows {
			next[i] = project(row)
		}
		snapshot = &next
		return snapshot
	})
	return func() []R { return *value() }
}
