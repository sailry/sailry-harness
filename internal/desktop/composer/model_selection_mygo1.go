//go:build mygo1

package composer

import (
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (s *State) trackModelSelection(c *ui.Context, ctx *Context, anchor ui.Rect) *kit.ModelSelection {
	return kit.TrackModelSelection(c, &s.picker, kit.ModelSelectionRequest{Placement: "composer", Model: s.Model, Hooks: ctx.ModelPickerHooks, Anchor: anchor})
}

// drawModelPicker is the optional data path for the lead model of a mounted
// composer. Never turn a member edit into a change of execution target.
func (s *State) drawModelPicker(c *ui.Context, ctx *Context) bool {
	eligible := func() bool {
		return !ctx.Readonly && !ctx.SingleModel && !ctx.Child && !ctx.HideModelPicker &&
			(ctx.DiscussionOnly || (ctx.FixedRecipient == (FixedRecipient{}) && s.Role == "" && s.Team == ""))
	}
	if ctx.ModelPicker == nil || !eligible() || len(ctx.Models) == 0 {
		return false
	}
	options := s.pickerOptions(ctx, ctx.Models)
	for i, m := range ctx.Models {
		o := &options[i]
		o.BadgeTooltipLocales = maps.Clone(o.BadgeTooltipLocales)
		o.Efforts = slices.Clone(o.Efforts)
		for _, feature := range m.Features {
			if feature.ID == "speed" {
				for _, v := range feature.Options {
					o.SpeedOptions = append(o.SpeedOptions, kit.ModelFeatureOption{ID: v.ID, Name: v.Name})
				}
			}
		}
	}
	hooks := ctx.ModelPickerHooks
	if hooks != nil && hooks.TransformModels != nil {
		options = hooks.TransformModels(options)
	}
	// The renderer can reorder or change its copy. Validate commands against
	// the offered IDs and the original catalog, including both lock states.
	offered := make(map[string]kit.ModelOption, len(options))
	for _, o := range options {
		o.Efforts = slices.Clone(o.Efforts)
		o.SpeedOptions = slices.Clone(o.SpeedOptions)
		offered[o.ID] = o
	}
	selected := s.Model
	current := s.Chosen(ctx.Models)
	props := kit.ModelSelectProps{
		Models: options, Model: selected, Placement: "composer", OpenSettings: ctx.SelectModel,
	}
	if selected == "" {
		props.Model = current.ID
	}
	if current.ID == props.Model {
		if s.nativeLongTask(ctx, current) {
			props.Effort = persistentLabel
		} else if len(efforts(current)) != 0 {
			props.Effort = s.EffortName(c, current)
		}
	}
	selection := s.trackModelSelection(c, ctx, ui.Rect{})
	if selection != nil {
		props.SelectionContext = selection.Context()
	}
	props.OnChange = func(id, effort string) {
		if !eligible() || selected != s.Model || selection != nil && !selection.Active() {
			return
		}
		o, ok := offered[id]
		if !ok {
			return
		}
		for _, m := range ctx.Models {
			if m.ID != id {
				continue
			}
			if m.Locked || o.Locked {
				if hooks != nil && hooks.OnLockedClick != nil {
					hooks.OnLockedClick(c, o)
				}
				return
			}
			index := defaultEffort(m)
			if effort != "" {
				if s.nativeLongTask(ctx, m) {
					return
				}
				index = slices.Index(efforts(m), effort)
				if index < 0 || !slices.Contains(o.Efforts, effort) {
					return
				}
			}
			defer s.Refresh(ToolbarPart)
			if id != s.Model {
				s.pick(ctx, m, index, nil, nil, true)
			} else if effort != "" {
				// An effort-only change must keep unrelated feature selections.
				s.Effort = float64(index)
			}
			return
		}
	}
	if o, ok := offered[props.Model]; ok && !o.Locked && !current.Locked && current.ID == props.Model && len(o.SpeedOptions) != 0 {
		props.Speed = s.Features["speed"]
		props.OnSpeedChange = func(speed string) {
			if !eligible() || selected != s.Model || selection != nil && !selection.Active() {
				return
			}
			for _, feature := range current.Features {
				if feature.ID != "speed" {
					continue
				}
				if speed == "" || speed == "off" {
					s.selectControlFeature(nil, feature.ID, nil)
					s.Refresh(ToolbarPart)
					return
				}
				if !slices.ContainsFunc(o.SpeedOptions, func(v kit.ModelFeatureOption) bool { return v.ID == speed }) {
					return
				}
				for _, option := range feature.Options {
					if option.ID == speed {
						s.selectControlFeature(nil, feature.ID, &option)
						s.Refresh(ToolbarPart)
						return
					}
				}
			}
		}
	}
	if !kit.RenderModelPicker(c, &s.picker, props) {
		ctx.ModelPicker(c, props)
	}
	return true
}
