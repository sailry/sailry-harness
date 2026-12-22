package operations

import (
	"os"
	"testing"
	"testing/fstest"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDesktopOnlySkillScope(t *testing.T) {
	if !plugins.SkillsEnabled {
		t.Skip("skills disabled")
	}
	t.Parallel()
	const manifest = `{"$schema":"` + plugins.ManifestSchema + `","name":"workspace","version":"1.0.0",
		"extensions":{"dev.sailry.platform":{"api_version":"v1","scope":"desktop",
		"desktop":{"entry":"dev.sailry.platform/main.js","resources":["dev.sailry.platform/main.js"]}}}}`
	tree := fstest.MapFS{
		"plugin.json":                 {Data: []byte(manifest)},
		"dev.sailry.platform/main.js": {Data: []byte("export function mount() {}")},
		"skills/inspect/SKILL.md":     {Data: []byte("---\nname: inspect\ndescription: Inspect the workspace\n---\nDesktop instructions.\n")},
	}
	source, profile := t.TempDir(), t.TempDir()
	if err := os.CopyFS(source, tree); err != nil {
		t.Fatal(err)
	}
	info, err := plugins.NewManager(profile).Install(t.Context(), source, "", "workspace")
	if err != nil {
		t.Fatal(err)
	}
	if info.Extension == nil || info.Extension.Scope != protocol.PluginScopeDesktop || len(info.Skills) != 1 || info.Skills[0].Name != "inspect" {
		t.Fatal("expected a desktop-only package with a discovered skill")
	}
	r, err := CaptureResources(t.Context(), profile, []protocol.PluginReference{plugins.PackageReference(info)})
	if err != nil {
		t.Fatal(err)
	}
	if skills := r.Skills(); len(skills) != 0 {
		t.Errorf("desktop skill in turn inventory: %v", skills)
	}
	for _, child := range []bool{false, true} {
		if catalog, err := r.Catalog(child); err != nil || catalog != "" {
			t.Errorf("child=%t catalog: %q, %v", child, catalog, err)
		}
	}
	for _, input := range []string{"inspect", "workspace:inspect"} {
		if key, label, err := r.ResolveSkill(input); err == nil || key != "" || label != "" {
			t.Errorf("resolved desktop skill %q as %q (%q): %v", input, key, label, err)
		}
		if _, err := r.Read(t.Context(), input, "SKILL.md"); err == nil {
			t.Errorf("read desktop skill %q", input)
		}
	}
	// A desktop skill must not make the host's short name ambiguous.
	r.AddNativeSkills([]NativeSkillPackage{{Package: "host", Skills: info.Skills, Tree: tree}})
	if key, label, err := r.ResolveSkill("inspect"); err != nil || key != "host:inspect" || label != "inspect" {
		t.Fatalf("host skill resolved to %q (%q): %v", key, label, err)
	}
}
