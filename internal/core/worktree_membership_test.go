package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func createGitWorktreeFixture(t *testing.T, configBody string) (mainRoot, linkedRoot string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mainRoot = filepath.Join(base, "repo")
	gitDir := filepath.Join(mainRoot, ".git")
	wtAdmin := filepath.Join(gitDir, "worktrees", "linked")
	linkedRoot = filepath.Join(base, "linked")

	for _, dir := range []string{gitDir, wtAdmin, linkedRoot} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "config"), []byte(configBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtAdmin, "HEAD"), []byte("ref: refs/heads/feature\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtAdmin, "commondir"), []byte("../..\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linkedRoot, ".git"), []byte("gitdir: "+wtAdmin+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return mainRoot, linkedRoot
}

func TestVerifyWorktreeMembership(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		config string
	}{
		{
			name:   "standard_v0",
			config: "[core]\n\trepositoryformatversion = 0\n\tbare = false\n",
		},
		{
			name:   "v0_with_worktreeConfig",
			config: "[core]\n\trepositoryformatversion = 0\n[extensions]\n\tworktreeConfig = true\n",
		},
		{
			name:   "v1_with_worktreeConfig",
			config: "[core]\n\trepositoryformatversion = 1\n[extensions]\n\tworktreeConfig = true\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mainRoot, linkedRoot := createGitWorktreeFixture(t, tc.config)
			if err := VerifyWorktreeMembership(context.Background(), mainRoot, linkedRoot); err != nil {
				t.Fatalf("VerifyWorktreeMembership failed for %s: %v", tc.name, err)
			}
		})
	}

	t.Run("different_repositories", func(t *testing.T) {
		t.Parallel()
		first, _ := createGitWorktreeFixture(t, "[core]\n\trepositoryformatversion = 0\n")
		second, _ := createGitWorktreeFixture(t, "[core]\n\trepositoryformatversion = 0\n")
		err := VerifyWorktreeMembership(context.Background(), first, second)
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeConflict {
			t.Fatalf("expected conflict fault for different repos, got %v", err)
		}
	})

	t.Run("non_git_directory", func(t *testing.T) {
		t.Parallel()
		first, _ := createGitWorktreeFixture(t, "[core]\n\trepositoryformatversion = 0\n")
		nonGit, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		err = VerifyWorktreeMembership(context.Background(), first, nonGit)
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeNotFound {
			t.Fatalf("expected not_found fault for non-git dir, got %v", err)
		}
	})
}
