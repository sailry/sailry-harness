package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/python"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSkillAliasesInParentAndDelegatedChild(t *testing.T) {
	if !skillsEnabled {
		t.Skip("skills disabled")
	}
	t.Parallel()
	const skill = "godot-animation"
	const document = "---\nname: godot-animation\ndescription: Inspect fixture tracks\n---\nUse the animation reference.\n"
	const reference = "Check the keyframe transitions."
	owner := plugins.StandaloneSkillName("https://example.test/animation.git", "skills/"+skill)
	keys := []string{skill, owner + ":" + skill, "skill-" + strings.Repeat("a", 64) + ":" + skill}
	invoke := func(scope string) script {
		var parts []fantasy.StreamPart
		for i, key := range keys {
			id := fmt.Sprintf("%s-%d", scope, i)
			parts = append(parts,
				call(id+"-load", "load_skill", fmt.Sprintf(`{"skill":%q}`, key)),
				call(id+"-read", "read_skill_resource", fmt.Sprintf(`{"skill":%q,"path":"references/tracks.md"}`, key)),
			)
		}
		return response(append(parts, finish())...)
	}
	parent := &scriptedModel{scripts: []script{
		invoke("parent"),
		response(call("spawn", "spawn_agent", `{"task":"Check the animation tracks.","title":"Track review","overlap":false}`), finish()),
		response(text("Integrated the review."), finish()),
	}}
	child := &scriptedModel{scripts: []script{invoke("child"), response(text("Tracks verified."), finish())}}
	f := backgroundFailureFixture(t, parent, child)
	if err := os.Chmod(f.r.profile, 0o700); err != nil {
		t.Fatal(err)
	}
	// Install the same on-disk layout as a standalone Git skill without a network source.
	source := t.TempDir()
	manifest := fmt.Sprintf(`{"$schema":%q,"name":%q,"description":"Inspect fixture tracks","version":"1.0.0"}`, plugins.ManifestSchema, owner)
	if err := os.CopyFS(source, fstest.MapFS{
		"plugin.json":                               {Data: []byte(manifest)},
		"skills/" + skill + "/SKILL.md":             {Data: []byte(document)},
		"skills/" + skill + "/references/tracks.md": {Data: []byte(reference)},
	}); err != nil {
		t.Fatal(err)
	}
	manager := plugins.NewManager(f.r.profile)
	info, err := manager.Install(f.ctx, source, "", owner)
	if err != nil {
		t.Fatal(err)
	}
	root, err := manager.PackageRoot(plugins.PackageReference(info))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		if _, err := store.InstallPlugin(f.ctx, db, info, 0, true); err != nil {
			return err
		}
		_, err := db.ExecContext(f.ctx, "UPDATE node SET plugin_defaults=1 WHERE singleton=1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	interpreter := skillAliasInterpreter(t, f)
	enableChildRecoveryDelegation(t, f)
	f.start()
	f.waitRun(f.submit("Review the animation."), protocol.ConversationStatusCompleted)
	f.waitRun(onlyBackgroundTestChild(t, f), protocol.ConversationStatusCompleted)

	for scope, model := range map[string]*scriptedModel{"parent": parent, "child": child} {
		if got := model.count(); got != len(model.scripts) {
			t.Fatalf("%s calls = %d, want %d", scope, got, len(model.scripts))
		}
		tools := offeredNames(model.calls[0])
		if !slices.Contains(tools, "load_skill") || !slices.Contains(tools, "read_skill_resource") {
			t.Errorf("%s did not receive both skill tools", scope)
		}
		catalog := promptText(model.calls[0])
		if !strings.Contains(catalog, "\n"+skill+" — Inspect fixture tracks") || strings.Contains(catalog, owner+":"+skill+" — ") {
			t.Errorf("%s did not receive the unique short skill name", scope)
		}
		for i, key := range keys {
			for operation, content := range map[string]string{"load": document, "read": reference} {
				id := fmt.Sprintf("%s-%d-%s", scope, i, operation)
				raw := pressureToolText(model.calls[1], id)
				var got struct{ Skill, Path, Content, Directory, Python string }
				path := "references/tracks.md"
				if operation == "load" {
					path = "SKILL.md"
				}
				if json.Unmarshal([]byte(raw), &got) != nil || got.Skill != skill || got.Path != path ||
					got.Content != content || got.Directory != filepath.Join(root, "skills", skill) ||
					operation == "load" && got.Python != interpreter {
					t.Errorf("%s using %q returned %s", id, key, raw)
				}
			}
		}
	}
}

// A valid local runtime makes a missed Python package lookup visible as a null interpreter.
func skillAliasInterpreter(t *testing.T, f *engineFixture) string {
	t.Helper()
	root := filepath.Join(f.r.profile, "fixture-runtime")
	interpreter := python.Interpreter(root)
	relative, err := filepath.Rel(root, interpreter)
	if err != nil {
		t.Fatal(err)
	}
	marker := "lib/python3.12/EXTERNALLY-MANAGED"
	if runtime.GOOS == "windows" {
		marker = "Lib/EXTERNALLY-MANAGED"
	}
	data := []byte("fixture interpreter")
	path := filepath.ToSlash(relative)
	receipt := fmt.Sprintf(`{"version":1,"python_version":%q,"target":"fixture","source":{"url":"https://example.test/runtime","sha256":"%x"},"files":[{"path":%q,"size":%d,"sha256":"%x"}]}`,
		python.Version, sha256.Sum256(data), path, len(data), sha256.Sum256(data))
	if err := os.CopyFS(root, fstest.MapFS{
		path: {Data: data}, marker: {Data: []byte("managed")},
		"python-runtime.json": {Data: []byte(receipt)},
	}); err != nil {
		t.Fatal(err)
	}
	f.r.python, err = python.NewManager(f.r.profile, python.Options{
		RuntimeDirectory: root,
		Run:              func(context.Context, python.Command) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return interpreter
}
