package node

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectRootAdmission(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, external := filepath.Join(base, "projects"), filepath.Join(base, "projects-other")
	child := filepath.Join(root, "sample")
	for _, dir := range []string{root, external, child} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	n := &Node{projectRoot: root}
	commands := func(path string) []protocol.Command {
		appearance := protocol.DefaultProjectsAppearance()
		return []protocol.Command{
			{Kind: "create_project", Data: &protocol.ProjectsDraft{Name: "sample", Path: path, Appearance: appearance, Source: protocol.ProjectsSource{Kind: "local"}}},
			{Kind: "register_project", Data: &protocol.CommandRegisterProjectPayload{Name: "sample", Path: path}},
			{Kind: "update_project", Data: &protocol.CommandUpdateProjectPayload{Name: "sample", Path: path, Appearance: appearance}},
		}
	}
	for _, test := range []struct {
		path    string
		allowed bool
	}{{child, true}, {external, false}} {
		for _, cmd := range commands(test.path) {
			if _, err := n.prepare(t.Context(), cmd); (err == nil) != test.allowed {
				t.Errorf("%s %s: %v", cmd.Kind, test.path, err)
			}
			if _, err := (&Node{}).prepare(t.Context(), cmd); err != nil {
				t.Errorf("unrestricted %s: %v", cmd.Kind, err)
			}
		}
	}
	t.Run("replaced directory", func(t *testing.T) {
		if err := os.Remove(child); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(external, child); err != nil {
			t.Skip(err)
		}
		cmd := commands(child)[2]
		cmd.Data.(*protocol.CommandUpdateProjectPayload).Expected.Path = child
		if _, err := n.prepare(t.Context(), cmd); err == nil {
			t.Fatal("unchanged project metadata admitted a symlink outside the workspace")
		}
		if _, err := n.boundedProjectPath(child); err == nil {
			t.Fatal("stored project root resolved outside the workspace")
		}
	})
}
