//go:build mygo1

package kit

import (
	"context"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
)

// ModelPickerRenderer draws the open picker body. Return false without
// drawing to keep the host's default body for this placement.
type ModelPickerRenderer func(*ui.Context, ModelPickerView) bool

// ModelPickerView is a snapshot. Commands are UI-thread callbacks for this
// render only. The host owns the trigger, focus, popover and stored selection.
type ModelPickerView struct {
	Context                                     context.Context
	Owner, Placement, Label, None               string
	Model, Effort, AutoEffort, Speed, AutoSpeed string
	Kinds                                       []ModelKind
	Models                                      []ModelOption
	Roles                                       []RoleOption
	Teams                                       []TeamOption
	SelectedRole, SelectedTeam                  string
	MaxListHeight                               float32
	Choose                                      func(model, effort string, close bool)
	ChooseRole, ChooseTeam, SetSpeed            func(string)
	Back, Close, OpenSettings                   func()
}

func copyModels(models []ModelOption) []ModelOption {
	out := slices.Clone(models)
	for i := range out {
		out[i].BadgeTooltipLocales = maps.Clone(out[i].BadgeTooltipLocales)
		out[i].Efforts = slices.Clone(out[i].Efforts)
		out[i].SpeedOptions = slices.Clone(out[i].SpeedOptions)
	}
	return out
}

// renderReplacement keeps permission checks and accepted values outside the
// renderer. In particular a transformed catalog cannot unlock a model.
func renderReplacement(c *ui.Context, o ModelPickerPanelProps, offered []ModelOption) bool {
	w := currentModelWindow(c)
	s := o.Selection
	if w == nil || w.Renderer == nil || s == nil || !s.Active() {
		return false
	}
	s.revision++
	revision := s.revision
	ui.OnCleanup(func() {
		if s.revision == revision {
			s.revision++
		}
	})
	valid := func() bool { return s.Active() && revision == s.revision }
	guard := func(f func()) func() {
		if f == nil {
			return nil
		}
		return func() {
			if valid() {
				f()
			}
		}
	}
	v := ModelPickerView{
		Context: s.Context(), Owner: s.request.Owner, Placement: o.Placement, Label: o.Label, None: o.None,
		Model: o.SelectedModel, Effort: o.Effort, AutoEffort: o.AutoEffort, Speed: o.Speed, AutoSpeed: o.AutoSpeed,
		SelectedRole: o.SelectedRole, SelectedTeam: o.SelectedTeam, MaxListHeight: o.MaxListHeight,
		Kinds: slices.Clone(o.Kinds), Models: copyModels(offered), Roles: slices.Clone(o.Roles), Teams: slices.Clone(o.Teams),
		Back: guard(o.OnBack), Close: guard(o.Close), OpenSettings: guard(o.OpenSettings),
	}
	for i := range v.Teams {
		v.Teams[i].Members = slices.Clone(v.Teams[i].Members)
	}
	allowed := func(id string, effort string) (ModelOption, bool) {
		m, ok := findModelOption(offered, id)
		stored, exists := findModelOption(o.Models, id)
		if !ok || !exists || !modelMatchesKinds(stored, o.Kinds) {
			return ModelOption{}, false
		}
		if m.Locked || stored.Locked {
			if o.Hooks != nil && o.Hooks.OnLockedClick != nil {
				o.Hooks.OnLockedClick(c, m)
			}
			return ModelOption{}, false
		}
		return m, effort == "" || slices.Contains(m.Efforts, effort) && slices.Contains(stored.Efforts, effort)
	}
	if o.OnSelectModel != nil {
		v.Choose = func(id, effort string, close bool) {
			if !valid() {
				return
			}
			if id == "" {
				if o.None == "" || effort != "" {
					return
				}
			} else if _, ok := allowed(id, effort); !ok {
				return
			}
			o.OnSelectModel(id, effort, close)
		}
	}
	if o.OnSelectRole != nil && len(o.Roles) > 0 {
		v.ChooseRole = func(id string) {
			if valid() && slices.ContainsFunc(o.Roles, func(x RoleOption) bool { return x.ID == id }) {
				o.OnSelectRole(id)
			}
		}
	}
	if o.OnSelectTeam != nil && len(o.Teams) > 0 {
		v.ChooseTeam = func(id string) {
			if valid() && slices.ContainsFunc(o.Teams, func(x TeamOption) bool { return x.ID == id }) {
				o.OnSelectTeam(id)
			}
		}
	}
	if o.OnSpeedChange != nil {
		v.SetSpeed = func(value string) {
			if !valid() {
				return
			}
			m, ok := allowed(o.SelectedModel, "")
			if !ok {
				return
			}
			original, _ := findModelOption(o.Models, m.ID)
			matches := func(f ModelFeatureOption) bool { return f.ID == value }
			if len(m.SpeedOptions) > 0 && len(original.SpeedOptions) > 0 && (value == "" || value == "off" || slices.ContainsFunc(m.SpeedOptions, matches) && slices.ContainsFunc(original.SpeedOptions, matches)) {
				o.OnSpeedChange(value)
			}
		}
	}
	if w.Renderer(c, v) {
		return true
	}
	s.revision++
	return false
}

// HasModelPicker avoids materializing a product catalog for an unused slot.
func HasModelPicker(c *ui.Context) bool {
	if c == nil {
		return false
	}
	w := currentModelWindow(c)
	return w != nil && w.Renderer != nil
}

// RenderModelPicker offers a custom surface to the window's registered
// renderer. A nested tab can reuse the enclosing composer's open flag.
func RenderModelPicker(c *ui.Context, open *bool, o ModelSelectProps) bool {
	if c == nil || open == nil || !*open || o.Disabled || o.ReadOnly {
		return false
	}
	w := currentModelWindow(c)
	if w == nil || w.Renderer == nil {
		return false
	}
	s := w.current
	if s == nil || s.open != open {
		s = TrackModelSelection(c, open, ModelSelectionRequest{Context: o.SelectionContext, Owner: o.SelectionOwner, Placement: o.Placement, Model: o.Model, Effort: o.Effort, Kinds: o.Kinds, Hooks: o.Hooks})
	}
	if s == nil || !s.Active() {
		return false
	}
	panel := ModelPickerPanelProps{
		Selection: s, Label: o.Label, None: o.None, Models: o.Models, Kinds: o.Kinds, SelectedModel: o.Model, Effort: o.Effort, AutoEffort: o.AutoEffort,
		Speed: o.Speed, AutoSpeed: o.AutoSpeed, OnSpeedChange: o.OnSpeedChange, Placement: o.Placement, Hooks: o.Hooks,
		Roles: o.Roles, Teams: o.Teams, SelectedRole: o.SelectedRole, SelectedTeam: o.SelectedTeam,
		OnSelectRole: o.OnSelectRole, OnSelectTeam: o.OnSelectTeam,
		OpenSettings: o.OpenSettings, Close: func() { w.Cancel() },
		OnSelectModel: func(id, effort string, close bool) {
			if o.OnChange != nil {
				o.OnChange(id, effort)
			}
			if close {
				s.Complete(ModelSelectionResult{Model: id, Effort: effort})
			}
		},
	}
	return renderReplacement(c, panel, panel.eligibleModels())
}
