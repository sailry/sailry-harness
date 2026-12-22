package live

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) downloadOutcome(c *ui.Context, err error) {
	r.reportKeys(c, err, "files_download_failed", downloadConflictKey(err), "workspace_action_unknown")
}
func (r *Runtime) downloadFileCard(x *conversationActions, file conversation.File, external bool) {
	descriptor, ok := r.attachmentDescriptor(x.cv.ID, file.ID)
	if !ok {
		r.report(x.c, fileActionFault(protocol.ErrorCodeNotFound, "file source is unavailable"), "workspace_changed")
		return
	}
	descriptor.name = file.Name()
	if descriptor.artifact != nil {
		if external {
			r.openExternalArtifact(descriptor, documentFileMount(x.c))
		} else {
			r.chooseArtifactDestination(descriptor, documentFileMount(x.c))
		}
		return
	}
	if external {
		r.openExternalAttachment(descriptor, false)
	} else {
		r.chooseAttachmentDestination(descriptor)
	}
}

// revealFileCard shows a card's worktree file in the file manager. A file on
// another host has no local path, so its copy is downloaded and shown.
func (r *Runtime) revealFileCard(x *conversationActions, file conversation.File) {
	descriptor, ok := r.attachmentDescriptor(x.cv.ID, file.ID)
	if !ok {
		r.report(x.c, fileActionFault(protocol.ErrorCodeNotFound, "file source is unavailable"), "workspace_changed")
		return
	}
	descriptor.name = file.Name()
	if descriptor.artifact != nil {
		r.openExternalArtifact(descriptor, documentFileMount(x.c))
		return
	}
	if r.attachments == nil {
		return
	}
	if descriptor.path != "" && descriptor.attachment == nil && descriptor.image == nil && r.attachments.native.LocalNode == r.controller.Target() {
		r.RevealWorkspaceFile(descriptor.worktree, descriptor.path)
		return
	}
	r.openExternalAttachment(descriptor, true)
}
func (r *Runtime) chooseAttachmentDestination(descriptor attachmentDescriptor) {
	if r.attachments == nil {
		return
	}
	native := r.attachments.native
	if native.SaveFile == nil {
		r.Report(fileActionFault(protocol.ErrorCodeUnavailable, "native save panel is unavailable"))
		return
	}
	native.SaveFile(filepath.Base(descriptor.name), func(path string) {
		if path == "" {
			return
		}
		r.enqueue(func(*ui.Context) { r.beginAttachmentDownload(descriptor, path, nil, r.chooseAttachmentDestination) })
	})
}

// A Save As ends with a toast. An external open receives the staged file
// instead. Both transfers belong to the runtime that supplied the attachment.
func (r *Runtime) beginAttachmentDownload(descriptor attachmentDescriptor, path string, finished func(string, error), retry func(attachmentDescriptor)) {
	state := r.attachments
	if state == nil {
		return
	}
	if finished == nil && state.saving {
		r.Report(fileActionFault(protocol.ErrorCodeBusy, "another download is still active"))
		return
	}
	started := r.async(func() {
		err := r.downloadAttachment(state.ctx, descriptor, path)
		r.enqueue(func(c *ui.Context) {
			if finished == nil {
				state.saving = false
			}
			if err != nil {
				if errors.Is(err, context.Canceled) || faultCode(err) == protocol.ErrorCodeCancelled {
					kit.Notify(c, "", i18n.T(c, "files_download_cancelled"))
				} else {
					action := "files_download"
					if finished != nil {
						action = "files_open"
					}
					if !r.offerPublicationRetry(descriptor, err, action, retry) {
						r.downloadOutcome(c, err)
					}
				}
			} else if finished == nil {
				kit.Toast(c, kit.Done, i18n.T(c, "files_download_done"))
			}
			if finished != nil {
				finished(path, err)
			}
		})
	})
	if finished == nil {
		state.saving = started
	}
}

func (r *Runtime) downloadAttachment(ctx context.Context, descriptor attachmentDescriptor, path string) error {
	target, err := prepareDownloadDestination(path)
	if err != nil {
		return err
	}
	defer target.close()
	if descriptor.remoteURL != "" {
		data, _, err := r.readRemoteImage(ctx, descriptor)
		if err != nil {
			return err
		}
		if _, err := target.file.Write(data); err != nil {
			return err
		}
	} else {
		stream, size, revision, err := r.prepareAttachmentDownload(ctx, descriptor)
		if err != nil {
			return err
		}
		if err := r.controller.Download(ctx, stream, size, revision, target.file, nil); err != nil {
			return err
		}
	}
	return target.publish(ctx)
}

func (r *Runtime) ownedDownloadDirectory() (string, func(), error) {
	directory, err := os.MkdirTemp("", "sailry-open-")
	if err != nil {
		return "", nil, err
	}
	identity, err := os.Lstat(directory)
	if err != nil {
		_ = os.Remove(directory)
		return "", nil, err
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			if current, e := os.Lstat(directory); e == nil && os.SameFile(identity, current) {
				_ = os.RemoveAll(directory)
			}
		})
	}
	state := r.attachments
	state.mu.Lock()
	if state.closed {
		state.mu.Unlock()
		release()
		return "", nil, context.Canceled
	}
	if state.temporary == nil {
		state.temporary = map[string]func(){}
	}
	state.temporary[directory] = release
	state.mu.Unlock()
	return directory, func() { state.mu.Lock(); delete(state.temporary, directory); state.mu.Unlock(); release() }, nil
}
func (r *Runtime) openExternalAttachment(descriptor attachmentDescriptor, reveal bool) {
	if r.attachments == nil {
		return
	}
	native := r.attachments.native
	if !reveal && native.OpenLocal == nil || reveal && native.RevealLocal == nil {
		r.Report(fileActionFault(protocol.ErrorCodeUnavailable, "native file action is unavailable"))
		return
	}
	r.async(func() {
		directory, release, err := r.ownedDownloadDirectory()
		if err != nil {
			r.Report(err)
			return
		}
		path := filepath.Join(directory, filepath.Base(descriptor.name))
		r.enqueue(func(*ui.Context) {
			r.beginAttachmentDownload(descriptor, path, func(path string, err error) {
				if err != nil {
					release()
					return
				}
				if reveal {
					native.RevealLocal(path)
				} else {
					native.OpenLocal(path)
				}
			}, func(updated attachmentDescriptor) { r.openExternalAttachment(updated, reveal) })
		})
	})
}
func (r *Runtime) localImageAction(a *composer.Attachment, action kit.ImageAction) {
	native := r.attachments.native
	data := append([]byte(nil), a.Data...)
	write := func(path string, finished func(error)) {
		r.async(func() {
			target, err := prepareDownloadDestination(path)
			if err == nil {
				defer target.close()
				_, err = target.file.Write(data)
				if err == nil {
					err = target.publish(r.attachments.ctx)
				}
			}
			r.enqueue(func(c *ui.Context) {
				if err != nil {
					r.downloadOutcome(c, err)
				}
				if finished != nil {
					finished(err)
				} else if err == nil {
					kit.Toast(c, kit.Done, i18n.T(c, "files_download_done"))
				}
			})
		})
	}
	switch action {
	case kit.ImageSave:
		if native.SaveFile == nil {
			r.Report(fileActionFault(protocol.ErrorCodeUnavailable, "native save panel is unavailable"))
			return
		}
		native.SaveFile(a.Name, func(path string) {
			if path != "" {
				write(path, nil)
			}
		})
	case kit.ImageOpen:
		if native.OpenLocal == nil {
			r.Report(fileActionFault(protocol.ErrorCodeUnavailable, "native file action is unavailable"))
			return
		}
		r.async(func() {
			directory, release, err := r.ownedDownloadDirectory()
			if err != nil {
				r.Report(err)
				return
			}
			r.enqueue(func(*ui.Context) {
				path := filepath.Join(directory, filepath.Base(a.Name))
				write(path, func(err error) {
					if err != nil {
						release()
						return
					}
					native.OpenLocal(path)
				})
			})
		})
	}
}
func (r *Runtime) OpenWorkspaceExternal(worktree protocol.WorktreeID, path string, expected *string) {
	if owner := r.workspaceRuntime(worktree); owner != r {
		owner.OpenWorkspaceExternal(worktree, path, expected)
		return
	}
	expected = cloneAttachmentRevision(expected)
	r.enqueue(func(*ui.Context) {
		r.openExternalAttachment(attachmentDescriptor{worktree: worktree, path: path, name: filepath.Base(path), revision: expected}, false)
	})
}
func (r *Runtime) DownloadWorkspaceFile(worktree protocol.WorktreeID, path string, expected *string) {
	if owner := r.workspaceRuntime(worktree); owner != r {
		owner.DownloadWorkspaceFile(worktree, path, expected)
		return
	}
	expected = cloneAttachmentRevision(expected)
	r.enqueue(func(*ui.Context) {
		r.chooseAttachmentDestination(attachmentDescriptor{worktree: worktree, path: path, name: filepath.Base(path), revision: expected})
	})
}
func (r *Runtime) RevealWorkspaceFile(worktree protocol.WorktreeID, path string) {
	if owner := r.workspaceRuntime(worktree); owner != r {
		owner.RevealWorkspaceFile(worktree, path)
		return
	}
	r.enqueue(func(c *ui.Context) {
		if r.attachments == nil || r.attachments.native.RevealLocal == nil {
			r.downloadOutcome(c, fileActionFault(protocol.ErrorCodeUnavailable, "native reveal is unavailable"))
			return
		}
		if r.attachments.native.LocalNode != r.controller.Target() {
			r.downloadOutcome(c, fileActionFault(protocol.ErrorCodeUnavailable, "the execution host cannot be revealed on this controller"))
			return
		}
		for _, value := range r.snapshot().Worktrees {
			if value.ID == worktree {
				if !validWorkspaceRelative(path) {
					r.downloadOutcome(c, fileActionFault(protocol.ErrorCodeInvalidRequest, "invalid workspace file path"))
					return
				}
				name, _, err := localFileLinkPath(value.Path, path)
				if err != nil {
					r.downloadOutcome(c, err)
					return
				}
				r.attachments.native.RevealLocal(name)
				return
			}
		}
		r.downloadOutcome(c, fileActionFault(protocol.ErrorCodeNotFound, "worktree is unavailable"))
	})
}

func validWorkspaceRelative(path string) bool {
	return fs.ValidPath(path) && path != "." && !strings.ContainsAny(path, "\\:")
}
func (r *Runtime) InsertWorkspaceReferences(worktree protocol.WorktreeID, paths []string) {
	if owner := r.workspaceRuntime(worktree); owner != r {
		owner.InsertWorkspaceReferences(worktree, paths)
		return
	}
	paths = slices.Clone(paths)
	r.enqueue(func(c *ui.Context) {
		selected := r.App.Sidebar.Selected
		session, ok := r.session(selected)
		if !ok || session.Worktree != worktree {
			r.downloadOutcome(c, fileActionFault(protocol.ErrorCodeWrongTarget, "file references belong to another workspace"))
			return
		}
		for _, path := range paths {
			if !validWorkspaceRelative(path) {
				r.downloadOutcome(c, fileActionFault(protocol.ErrorCodeInvalidRequest, "invalid file reference"))
				return
			}
		}
		r.App.Composer(selected).InsertFiles(paths, "")
	})
}

func safePreviewBaseName(name string) string {
	base := path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	base = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '_'
		}
		switch r {
		case '<', '>', ':', '"', '|', '?', '*':
			return '_'
		}
		return r
	}, base)
	base = strings.TrimRight(strings.TrimSpace(base), ". ")
	if base == "" || base == "." || base == ".." || base == "/" {
		return "document"
	}
	return base
}

func (r *Runtime) canOpenLocalBytes() bool {
	root := r.localRuntime()
	return root != nil && root.attachments != nil && root.attachments.native.OpenLocal != nil
}

func (r *Runtime) canSaveLocalBytes() bool {
	root := r.localRuntime()
	return root != nil && root.attachments != nil && root.attachments.native.SaveFile != nil
}

func (r *Runtime) openLocalBytes(name string, data []byte) {
	root := r.localRuntime()
	if root == nil || root.attachments == nil || root.attachments.native.OpenLocal == nil || len(data) == 0 {
		return
	}
	native := root.attachments.native
	payload := bytes.Clone(data)
	base := safePreviewBaseName(name)
	root.async(func() {
		directory, release, err := root.ownedDownloadDirectory()
		if err != nil {
			root.enqueue(func(c *ui.Context) { root.downloadOutcome(c, err) })
			return
		}
		dest := filepath.Join(directory, base)
		target, err := prepareDownloadDestination(dest)
		if err == nil {
			defer target.close()
			_, err = target.file.Write(payload)
			if err == nil {
				err = target.publish(root.attachments.ctx)
			}
		}
		if err != nil {
			release()
			root.enqueue(func(c *ui.Context) { root.downloadOutcome(c, err) })
			return
		}
		root.enqueue(func(*ui.Context) { native.OpenLocal(dest) })
	})
}

func (r *Runtime) saveLocalBytes(name string, data []byte) {
	root := r.localRuntime()
	if root == nil || root.attachments == nil || root.attachments.native.SaveFile == nil || len(data) == 0 {
		return
	}
	native := root.attachments.native
	payload := bytes.Clone(data)
	native.SaveFile(safePreviewBaseName(name), func(dest string) {
		if strings.TrimSpace(dest) == "" {
			return
		}
		root.async(func() {
			target, err := prepareDownloadDestination(dest)
			if err == nil {
				defer target.close()
				_, err = target.file.Write(payload)
				if err == nil {
					err = target.publish(root.attachments.ctx)
				}
			}
			root.enqueue(func(c *ui.Context) {
				if err != nil {
					root.downloadOutcome(c, err)
					return
				}
				kit.Toast(c, kit.Done, i18n.T(c, "files_download_done"))
			})
		})
	})
}
