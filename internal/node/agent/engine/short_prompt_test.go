package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestShortAnswerTitlePolicy(t *testing.T) {
	t.Parallel()
	m := &scriptedModel{scripts: []script{
		response(text("Hello!"), finish()), response(text("Saturday."), finish()),
		response(call("rename", "set_session_title", `{"title":"Calendar"}`), finish()), response(text("Renamed."), finish()),
	}}
	f := newFixture(t, m)
	f.start()
	for _, question := range []string{"Hello", "What day of the week is it?"} {
		f.waitRun(f.submit(question), protocol.ConversationStatusCompleted)
	}
	if m.count() != 2 || f.state().Context.Title != nil {
		t.Fatal("a direct answer should keep the local display fallback")
	}
	for _, c := range m.calls {
		if strings.Count(promptText(c), "Never call set_session_title alone unless explicitly requested") != 1 {
			t.Fatal("automatic title policy missing or duplicated")
		}
	}
	if !reflect.DeepEqual(m.calls[0].Tools, m.calls[1].Tools) {
		t.Fatal("renaming policy changed declarations")
	}
	f.waitRun(f.submit("Rename this session to Calendar."), protocol.ConversationStatusCompleted)
	if title := f.state().Context.Title; title == nil || *title != "Calendar" || m.count() != 4 {
		t.Fatal("explicit rename unavailable")
	}
}

func TestSkillDeclarationDoesNotDuplicateCatalog(t *testing.T) {
	if !skillsEnabled {
		t.Skip("skills disabled")
	}
	t.Parallel()
	r, x := builtinsFixture(t)
	if err := os.Chmod(r.profile, 0700); err != nil {
		t.Fatal(err)
	}
	initial := findTool(r.skillTools(x), "load_skill")
	if initial == nil {
		t.Fatal("missing load_skill")
	}
	var packages []operations.NativeSkillPackage
	keys := []string{"fixture:inspect"}
	for i := range 40 {
		name := fmt.Sprintf("skill-%032x", i)
		keys = append(keys, name+":inspect")
		packages = append(packages, operations.NativeSkillPackage{
			Package: name,
			Skills:  []protocol.PluginSkill{{Name: "inspect", Description: "Inspect a fixture", Path: "skills/inspect/SKILL.md"}},
			Tree:    fstest.MapFS{"skills/inspect/SKILL.md": {Data: []byte("Synthetic content")}},
		})
	}
	x.resources.AddNativeSkills(packages)
	tool := findTool(r.skillTools(x), "load_skill")
	if tool == nil || !reflect.DeepEqual(initial.Definition, tool.Definition) || !bytes.Equal(initial.SchemaJSON, tool.SchemaJSON) || bytes.Contains(tool.SchemaJSON, []byte(`"enum"`)) {
		t.Fatal("catalog changed the skill declaration")
	}
	catalog, err := x.resources.Catalog(false)
	if err != nil {
		t.Fatal(err)
	}
	for i, key := range keys {
		label := key
		if i > 0 {
			label = fmt.Sprintf("skill-%08x:inspect", i-1)
			if strings.Contains(catalog, key) {
				t.Fatal("generated package ID leaked into the catalog")
			}
		}
		if !strings.Contains(catalog, label+" — ") {
			t.Fatalf("missing catalog entry for %q", label)
		}
		for _, input := range []string{key, label} {
			gotKey, gotLabel, err := x.resources.ResolveSkill(input)
			if err != nil || gotKey != key || gotLabel != label {
				t.Fatalf("resolve %q: %q, %q, %v", input, gotKey, gotLabel, err)
			}
		}
	}
	for _, key := range []string{keys[1], "wrong:inspect", "fixture:unknown", "", "fixture:../inspect"} {
		args, _ := json.Marshal(map[string]string{"skill": key})
		result := tool.Execute(x.ctx, canonical.ToolRequest{ID: "fixture", Name: "load_skill", Arguments: args})
		if (result.Failure == nil) != (key == keys[1]) {
			t.Fatalf("unexpected skill validation for %q: %v", key, result.Failure)
		}
	}
	enum, _ := json.Marshal(keys)
	old := `{"type":"object","additionalProperties":false,"required":["skill"],"properties":{"skill":{"type":"string","enum":` + string(enum) + `}}}`
	t.Logf("%d synthetic keys: load_skill input schema %d -> %d bytes", len(keys), len(old), len(tool.SchemaJSON))
}
