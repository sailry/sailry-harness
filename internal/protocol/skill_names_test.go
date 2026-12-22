package protocol

import (
	"strings"
	"testing"
)

func TestSkillDisplayName(t *testing.T) {
	const name = "godot-animation"
	for prefix, size := range map[string]int{"skill-": 32, "skill-import-": 24, "skillhub-": 24} {
		owner := prefix + strings.Repeat("ab", size/2)
		if GeneratedSkillPrefix(owner) != prefix || SkillDisplayName(owner+":"+name) != name {
			t.Fatalf("unrecognized generated name %q", owner)
		}
	}
	long := "skill-" + strings.Repeat("f", 63)
	if SkillDisplayName(long+":动画") != "动画" {
		t.Fatal("legacy generated name was not shortened")
	}
	for _, key := range []string{name, "game-dev:game-qa", "skill-1234abcd:inspect", "skill-" + strings.Repeat("g", 32) + ":inspect", long + "00:inspect", long + ":", long + ":a:b", long + ":a/b", long + ":a--b"} {
		if got := SkillDisplayName(key); got != key {
			t.Errorf("unexpected rewrite of %q to %q", key, got)
		}
	}
}
