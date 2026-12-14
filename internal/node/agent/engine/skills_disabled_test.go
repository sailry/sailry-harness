//go:build sailry_no_skills

package engine

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSkillsDisabledRuntime(t *testing.T) {
	f, x := delegationFixture(t)
	f.r.nativeSkills = []operations.NativeSkillPackage{{Package: "sample", Skills: []protocol.PluginSkill{{Name: "native", Description: "unavailable"}}, Tree: fstest.MapFS{"skills/native/SKILL.md": &fstest.MapFile{Data: []byte("hidden")}}}}
	x.inv.ChildRole = &protocol.RoleProfile{Instructions: "Keep the role policy", Skills: []string{"sample:native"}, BotSkills: []protocol.RoleSkillSummary{{ID: "private", Name: "hidden"}}}
	if err := f.r.captureResources(x); err != nil {
		t.Fatal(err)
	}
	if x.rolePolicy != x.inv.ChildRole.Instructions || x.skillContext != "" || x.botSkillCatalog != "" || len(x.botSkills) != 0 || len(x.resources.Skills()) != 0 {
		t.Fatalf("role policy or skill context changed: %q %q %q", x.rolePolicy, x.skillContext, x.botSkillCatalog)
	}
	if strings.Contains(discussionPolicy(), "skill") || f.r.discussionHasBotSkills(x) {
		t.Fatal("discussion still advertises skills")
	}
	if _, err := x.resources.Read(x.ctx, "sample:native", "SKILL.md"); err == nil {
		t.Fatal("skill content is still accessible")
	}
	if err := f.r.captureTools(x); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"load_skill", "read_skill_resource", "manage_skills", "load_bot_skill", "read_bot_skill_resource"} {
		if findTool(x.tools, name) != nil {
			t.Errorf("unexpected tool %q", name)
		}
	}
	for _, name := range []string{"ask_user", "read_tool_output"} {
		if findTool(x.tools, name) == nil {
			t.Errorf("missing ordinary tool %q", name)
		}
	}
}
