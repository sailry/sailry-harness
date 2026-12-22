package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSkillCallDisplay(t *testing.T) {
	const digest = "0123456789abcdef0123456789abcdef"
	const skill = "godot-animation"
	const key = "skill-" + digest + ":" + skill
	for _, row := range []struct {
		name, tool, input, want string
	}{
		{"repository", "load_skill", key, skill},
		{"archive", "read_skill_resource", "skill-import-" + digest[:24] + ":rigging", "rigging"},
		{"skillhub", "load_skill", "skillhub-" + digest + digest + ":" + skill, skill},
		{"full digest", "load_skill", "skill-" + digest + digest + ":" + skill, skill},
		{"historical digest", "load_skill", "skill-" + digest + digest[:31] + ":" + skill, skill},
		{"mistyped digest", "read_skill_resource", "skill-" + digest[:31] + ":" + skill, skill},
		{"alias", "load_skill", skill, skill},
		{"package", "load_skill", "studio:" + skill, "studio:" + skill},
		{"named skill package", "read_skill_resource", "skill-face:rigging", "skill-face:rigging"},
		{"other tool", "read_file", key, key},
		{"resource path", "read_skill_resource", key + "/ref.md", key + "/ref.md"},
		{"missing skill", "load_skill", "skill-" + digest + ":", "skill-" + digest + ":"},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := New()
			call := Call{ID: "1", Name: row.tool, Label: "Tool", Detail: row.input, Output: &Output{Failure: "Skill unavailable"}}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				s.row(c, call)
			}, 980, 480, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			if textCount(tt, row.want) != 1 {
				t.Fatalf("want detail %q in %q", row.want, tt.Texts())
			}
			clickRow(t, tt, call.Label)
			tt.Frame()
			if textCount(tt, row.want) != 1 || !tt.HasText(call.Output.Failure) || call.Detail != row.input {
				t.Fatalf("lost the display name, failure or original input: %q", tt.Texts())
			}
		})
	}
}

func TestSkillGroupDisplayKeepsDistinctInputs(t *testing.T) {
	calls := []*Call{
		{ID: "first", Name: "load_skill", Label: "Load skill", Detail: "skill-" + strings.Repeat("a", 32) + ":animation"},
		{ID: "last", Name: "load_skill", Label: "Load skill", Detail: "skill-" + strings.Repeat("b", 32) + ":animation"},
	}
	s := New()
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		s.kindGroup(c, "tool-kind-first", func() []*Call { return calls })
	}, 900, 500, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if textCount(tt, "animation") != 1 || toolKindHead(calls).count != 2 {
		t.Fatalf("group lost its short name or count: %q", tt.Texts())
	}
	clickRow(t, tt, calls[0].Label)
	tt.Frame()
	if textCount(tt, "animation") != 3 || tt.HasText(calls[0].Detail) || tt.HasText(calls[1].Detail) {
		t.Fatalf("expanded group exposed package IDs: %q", tt.Texts())
	}
}

func TestSkillOutputDisplaysOnlyTopLevelSkillName(t *testing.T) {
	const key = "skill-0123456789abcdef0123456789abcdef:godot-animation"
	const raw = `{
  "nested": {"skill": "` + key + `"},
  "skill": "` + key + `",
  "path": "references/` + key + `",
  "content": "` + key + `"
}`
	const short = `{
  "nested": {"skill": "` + key + `"},
  "skill": "godot-animation",
  "path": "references/` + key + `",
  "content": "` + key + `"
}`
	for _, tool := range []string{"load_skill", "read_skill_resource", "read_file"} {
		t.Run(tool, func(t *testing.T) {
			s := New()
			call := Call{ID: "call", Name: tool, Label: "Read", Detail: key, Output: &Output{Text: raw}}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				s.row(c, call)
			}, 900, 520, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			clickRow(t, tt, call.Label)
			tt.Frame()
			want := short
			if tool == "read_file" {
				want = raw
			}
			if textCount(tt, want) != 1 || copyOf(call.Output) != raw || call.Detail != key {
				t.Fatalf("wrong display or copy for %s: %q", tool, tt.Texts())
			}
		})
	}
}
