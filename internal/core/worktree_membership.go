package core

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// VerifyWorktreeMembership compares the common Git directories of retained roots.
func VerifyWorktreeMembership(ctx context.Context, root, destination string) error {
	if len(destination) > 4096 || strings.ContainsFunc(destination, unicode.IsControl) || !filepath.IsAbs(destination) {
		return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "expected an absolute worktree directory"}
	}
	retained, err := OpenFiles(root, ManualFiles)
	if err != nil {
		return err
	}
	defer retained.Close()
	member, err := OpenFiles(destination, ManualFiles)
	if err != nil {
		return err
	}
	defer member.Close()
	rootBefore, err := os.Stat(root)
	if err != nil {
		return err
	}
	memberBefore, err := os.Stat(destination)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	common, err := gitCommon(root)
	if err != nil {
		return err
	}
	other, err := gitCommon(destination)
	if err != nil {
		return err
	}
	if common != other {
		return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "worktree belongs to a different Git repository"}
	}
	for _, entry := range []struct {
		path   string
		before os.FileInfo
	}{{root, rootBefore}, {destination, memberBefore}} {
		current, err := OpenFiles(entry.path, ManualFiles)
		if err != nil {
			return err
		}
		_ = current.Close()
		after, err := os.Stat(entry.path)
		if err != nil {
			return err
		}
		if !os.SameFile(entry.before, after) {
			return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "worktree directory changed during inspection"}
		}
	}
	return nil
}

const maxGitMetadataFileBytes = 8192

func readBoundedGitFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxGitMetadataFileBytes+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return "", err
	}
	if len(data) > maxGitMetadataFileBytes {
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	text := strings.TrimRight(string(data), "\r\n")
	if strings.ContainsFunc(text, unicode.IsControl) {
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	return strings.TrimSpace(text), nil
}

func resolveGitDir(root string) (string, error) {
	dotGit := filepath.Join(root, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	var gitDir string
	switch {
	case info.IsDir():
		gitDir = dotGit
	case info.Mode().IsRegular():
		line, err := readBoundedGitFile(dotGit)
		if err != nil {
			return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
		}
		rest, ok := strings.CutPrefix(line, "gitdir:")
		if !ok {
			return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
		}
		target := strings.TrimSpace(rest)
		if target == "" {
			return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(root, target)
		}
		gitDir = filepath.Clean(target)
	default:
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	headInfo, err := os.Stat(filepath.Join(gitDir, "HEAD"))
	if err != nil || headInfo.IsDir() {
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	return gitDir, nil
}

func gitCommon(root string) (string, error) {
	gitDir, err := resolveGitDir(root)
	if err != nil {
		return "", err
	}
	resolvedGitDir, err := filepath.EvalSymlinks(gitDir)
	if err != nil {
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	common := resolvedGitDir
	commonFile := filepath.Join(resolvedGitDir, "commondir")
	if _, err := os.Lstat(commonFile); err == nil {
		target, err := readBoundedGitFile(commonFile)
		if err != nil || target == "" {
			return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
		}
		if filepath.IsAbs(target) {
			common = filepath.Clean(target)
		} else {
			common = filepath.Clean(filepath.Join(resolvedGitDir, target))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	resolved, err := filepath.EvalSymlinks(common)
	if err != nil {
		return "", &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "Git repository is unavailable"}
	}
	return resolved, nil
}
