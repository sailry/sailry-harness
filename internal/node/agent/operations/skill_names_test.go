package operations

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func skillFixture(owner, name string) NativeSkillPackage {
	return NativeSkillPackage{Package: owner, Skills: []protocol.PluginSkill{{Name: name, Description: "Test skill"}}, Tree: fstest.MapFS{}}
}

func TestResolveSkillWithinCapture(t *testing.T) {
	const owner = "skill-0123456789abcdef0123456789abcdef"
	mistyped := owner[:26] + strings.Repeat("b", 43)
	const name = "godot-animation"
	const key = owner + ":" + name
	other := "skill-" + strings.Repeat("f", 32)
	r := &Resources{}
	r.AddNativeSkills([]NativeSkillPackage{skillFixture(owner, name), skillFixture(other, "different"), skillFixture("game-dev", "game-qa")})
	if !plugins.SkillsEnabled {
		if _, _, err := r.ResolveSkill(name); err == nil || len(r.SkillKeys()) != 0 {
			t.Fatal("skills disabled but short names are available")
		}
		return
	}
	for _, input := range []string{name, key, mistyped + ":" + name} {
		got, label, err := r.ResolveSkill(input)
		if err != nil || got != key || label != name {
			t.Errorf("resolve %q: %q, %q, %v", input, got, label, err)
		}
	}
	for _, input := range []string{"", "Godot-animation", " " + name, name + " ", name + "/file", "other:" + name, "skill-abc:" + name, "skill-import-" + strings.Repeat("a", 24) + ":" + name, mistyped + ":game-qa", mistyped + ":missing", mistyped + ":" + key, other + ":" + name} {
		if got, _, err := r.ResolveSkill(input); err == nil {
			t.Errorf("resolved %q to %q", input, got)
		}
	}
	if r.SkillKeys()[mistyped+":"+name] != "" || r.SkillLabel(name) != "" || r.SkillLabel(mistyped+":"+name) != "" {
		t.Fatal("recovery changed the exact keys used for persistent selections")
	}
	if _, err := r.Python(t.Context(), mistyped+":"+name, nil); err == nil {
		t.Fatal("Python accepted an uncaptured key")
	}
	r.AddNativeSkills([]NativeSkillPackage{skillFixture("animation", name)})
	for _, input := range []string{name, mistyped + ":" + name} {
		if _, _, err := r.ResolveSkill(input); err == nil || !strings.Contains(err.Error(), "animation:godot-animation, skill-89abcdef:godot-animation") {
			t.Errorf("expected qualified choices for %q: %v", input, err)
		}
	}
}

func TestSkillLabelCollisions(t *testing.T) {
	if !plugins.SkillsEnabled {
		t.Skip("skills disabled")
	}
	const suffix = "00000001"
	a, b := "skill-"+strings.Repeat("a", 24)+suffix, "skill-"+strings.Repeat("b", 24)+suffix
	for _, conflict := range []string{b, "skill-" + suffix} {
		packages := []NativeSkillPackage{skillFixture(a, "inspect"), skillFixture(conflict, "inspect")}
		var previous string
		for range 2 {
			r := &Resources{}
			r.AddNativeSkills(packages)
			catalog, err := r.Catalog(false)
			if err != nil || previous != "" && previous != catalog {
				t.Fatalf("catalog varied with package order: %q, %v", catalog, err)
			}
			previous = catalog
			for _, owner := range []string{a, conflict} {
				key := owner + ":inspect"
				if actual, label, err := r.ResolveSkill(key); err != nil || actual != key || label != key || !strings.Contains(catalog, key+" — ") {
					t.Fatalf("lost or shadowed %q: %q, %q, %v", key, actual, label, err)
				}
			}
			slices.Reverse(packages)
		}
	}
}
