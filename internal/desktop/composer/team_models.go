package composer

import (
	"maps"

	"github.com/egoist/mygo/ui"
)

// MemberModel keeps a member's controls separate from the lead model.
type MemberModel struct {
	Overridden      bool
	Model           string
	Effort          float64
	Features        map[string]string
	InheritFeatures bool
}

func (s *State) controlMember(ctx *Context) *MemberModel {
	if ctx.DiscussionOnly {
		return nil
	}
	if role := ctx.FixedRecipient.Role; role != "" {
		return s.MemberModels[role]
	}
	target := ""
	switch {
	case s.Team != "" && s.member != "":
		target = s.member
	case s.Team == "" && s.Role != "":
		target = s.Role
	default:
		return nil
	}
	if s.MemberModels == nil {
		s.MemberModels = map[string]*MemberModel{}
	}
	if s.MemberModels[target] == nil {
		s.MemberModels[target] = &MemberModel{Model: s.Model, Effort: s.Effort, Features: maps.Clone(s.Features), InheritFeatures: true}
	}
	return s.MemberModels[target]
}

// controlModels are the models the controls choose among: a member's own
// list when the context has one, otherwise the lead's.
func controlModels(ctx *Context, member *MemberModel) []Model {
	if member != nil && ctx.MemberModels != nil {
		return ctx.MemberModels
	}
	return ctx.Models
}

func (s *State) controlModel(models []Model, member *MemberModel) Model {
	if member != nil {
		copy := *s
		copy.Model = member.Model
		return copy.Chosen(models)
	}
	return s.Chosen(models)
}

func (s *State) controlEffort(member *MemberModel) *float64 {
	if member != nil {
		return &member.Effort
	}
	return &s.Effort
}

func (s *State) controlEffortName(c *ui.Context, model Model, member *MemberModel) string {
	copy := *s
	copy.Effort = *s.controlEffort(member)
	return copy.EffortName(c, model)
}

func (s *State) controlFeatures(member *MemberModel) map[string]string {
	if member != nil {
		return member.Features
	}
	return s.Features
}

func (s *State) setControlFeatures(member *MemberModel, features map[string]string) {
	if member != nil {
		member.Features = features
		member.Overridden, member.InheritFeatures = true, false
	} else {
		s.Features = features
	}
}

func (s *State) selectControlFeature(member *MemberModel, id string, option *FeatureOption) {
	features := s.controlFeatures(member)
	if option == nil {
		delete(features, id)
	} else {
		if features == nil {
			features = map[string]string{}
		}
		features[id] = option.ID
	}
	s.setControlFeatures(member, features)
}
