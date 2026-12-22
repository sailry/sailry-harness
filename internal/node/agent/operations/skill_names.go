package operations

import (
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Build both directions from the frozen turn, including native packages.
// Bare names are never assigned by discovery order. For duplicate names,
// shorten generated owners only if the result cannot shadow another owner.
func (r *Resources) indexSkills() {
	if !plugins.SkillsEnabled || len(r.packages) == 0 {
		return
	}
	counts := make(map[string]int)
	owners := make(map[string]int)
	short := make(map[string]string)
	for _, p := range r.packages {
		owner := p.Reference.Name
		owners[owner]++
		if prefix := protocol.GeneratedSkillPrefix(owner); prefix != "" {
			short[owner] = prefix + owner[len(owner)-8:]
			owners[short[owner]]++
		}
		for _, skill := range p.Skills {
			counts[skill.Name]++
		}
	}
	r.skillLabels = make(map[string]string, len(counts))
	r.skillKeys = make(map[string]string, len(counts))
	for _, p := range r.packages {
		owner := p.Reference.Name
		qualifier := owner
		if alias := short[owner]; alias != "" && owners[alias] == 1 {
			qualifier = alias
		}
		for _, skill := range p.Skills {
			key, label := owner+":"+skill.Name, skill.Name
			if counts[label] > 1 {
				label = qualifier + ":" + label
			}
			r.skillLabels[key] = label
			r.skillKeys[key], r.skillKeys[label] = key, key
		}
	}
}

// SkillLabel looks up a canonical key only. Stored role selections must never
// migrate to another package because its skill happens to have the same name.
func (r *Resources) SkillLabel(key string) string { return r.skillLabels[key] }

// SkillKeys is the read-only set of exact spellings for this turn. Persistent
// selections may use these spellings, but never the digest recovery below.
func (r *Resources) SkillKeys() map[string]string { return r.skillKeys }

// ResolveSkill is for model tool arguments only. A copied digest may be
// repaired only within its generated package family, for an unambiguous name
// and only when the supplied owner is not itself part of this turn.
func (r *Resources) ResolveSkill(input string) (key, label string, err error) {
	if !plugins.SkillsEnabled {
		return "", "", plugins.SkillsUnavailable()
	}
	if key, ok := r.skillKeys[input]; ok {
		return key, r.skillLabels[key], nil
	}
	owner, name, qualified := strings.Cut(input, ":")
	if !qualified {
		name = input
	} else if prefix := protocol.GeneratedSkillPrefix(owner); prefix != "" && protocol.ValidSkillName(name) {
		key := r.skillKeys[name]
		actual, _, _ := strings.Cut(key, ":")
		if protocol.GeneratedSkillPrefix(actual) == prefix && !slices.ContainsFunc(r.packages, func(p Package) bool { return p.Reference.Name == owner }) {
			return key, name, nil
		}
	}
	if protocol.ValidSkillName(name) {
		var choices []string
		for _, candidate := range r.skillLabels {
			if _, suffix, ok := strings.Cut(candidate, ":"); ok && suffix == name {
				choices = append(choices, candidate)
			}
		}
		if len(choices) > 1 {
			slices.Sort(choices)
			return "", "", resourceFault(protocol.ErrorCodeInvalidRequest, "ambiguous skill name, use a qualified name from this turn's catalog: "+strings.Join(choices[:min(4, len(choices))], ", "))
		}
	}
	return "", "", resourceFault(protocol.ErrorCodeInvalidRequest, "skill is not listed in this turn's catalog. Use an exact name from the skills list")
}
