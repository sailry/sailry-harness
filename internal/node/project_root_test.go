package node

import (
	"context"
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

	t.Run("browse manage worktree and media paths obey projectRoot", func(t *testing.T) {
		n := &Node{projectRoot: root}
		if _, err := n.inspectWorkspaceFiles(context.Background(), protocol.Request{
			Command: protocol.Command{Kind: "browse_files", Data: &protocol.CommandBrowseFilesPayload{}},
		}, "", 0, nil); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			t.Fatalf("empty browse_files = %v, want permission_denied", err)
		}
		if _, err := n.inspectWorkspaceFiles(context.Background(), protocol.Request{
			Command: protocol.Command{Kind: "browse_files", Data: &protocol.CommandBrowseFilesPayload{Directory: &external}},
		}, "", 0, nil); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			t.Fatalf("external browse_files = %v, want permission_denied", err)
		}
		extDir := filepath.Join(external, "created")
		if err := n.protectWorkspaceMutation("", "", protocol.Command{
			Kind: "manage_files",
			Data: &protocol.FileBrowserAction{Kind: "create_directory", Data: &protocol.FileBrowserActionCreateDirectoryPayload{Path: extDir}},
		}, nil, externalFileScope{}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			t.Fatalf("external manage_files = %v, want permission_denied", err)
		}
		if err := n.protectWorkspaceMutation("", "", protocol.Command{
			Kind: "manage_files",
			Data: &protocol.FileBrowserAction{Kind: "create_directory", Data: &protocol.FileBrowserActionCreateDirectoryPayload{Path: root}},
		}, nil, externalFileScope{}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			t.Fatalf("projectRoot self manage_files = %v, want permission_denied", err)
		}
		scope := moduleWorkspaceScope{node: n, ctx: context.Background(), effect: &workspaceCompletion{}}
		if _, err := scope.RegisterWorktree(protocol.Worktree{ID: protocol.NewWorktreeID(), Path: external}, false); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			t.Fatalf("external RegisterWorktree = %v, want permission_denied", err)
		}
		extImg := filepath.Join(external, "img.png")
		if err := os.WriteFile(extImg, []byte("not-an-image"), 0o600); err != nil {
			t.Fatal(err)
		}
		inRootFile := filepath.Join(root, "in-root.png")
		if err := os.WriteFile(inRootFile, []byte("not-an-image"), 0o600); err != nil {
			t.Fatal(err)
		}
		gotInRoot, err := n.boundedProjectFile(inRootFile)
		if err != nil || gotInRoot != inRootFile {
			t.Fatalf("in-root boundedProjectFile = (%q, %v), want (%q, nil)", gotInRoot, err, inRootFile)
		}
		escapedSymlink := filepath.Join(root, "escape.png")
		if err := os.Symlink(extImg, escapedSymlink); err == nil {
			if _, err := n.boundedProjectFile(escapedSymlink); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
				t.Fatalf("symlink escape boundedProjectFile = %v, want permission_denied", err)
			}
			if err := n.protectWorkspaceMutation("", "", protocol.Command{
				Kind: "manage_files",
				Data: &protocol.FileBrowserAction{Kind: "trash", Data: &protocol.FileBrowserActionTrashPayload{Paths: []string{escapedSymlink}}},
			}, nil, externalFileScope{}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
				t.Fatalf("symlink escape manage_files = %v, want permission_denied", err)
			}
		}
		h := nodeModuleHost{node: n, moduleID: "mod/media"}
		if _, err := h.CreateImageWithInputs(context.Background(), "ref", "image.edit", "prompt", "", map[string]string{"source": extImg}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			t.Fatalf("external CreateImageWithInputs = %v, want permission_denied", err)
		}
		if _, err := h.SubmitVideoWithFrames(context.Background(), "ref", "prompt", "k1", "16:9", 1000, extImg, ""); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
			t.Fatalf("external SubmitVideoWithFrames = %v, want permission_denied", err)
		}
	})
}
