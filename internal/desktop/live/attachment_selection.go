package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const maxPickedDirectories = 64

var errPickedChanged = sourceAttachmentFault("files_upload_source", "changed", protocol.ErrorCodeRevisionConflict, "selected attachment changed; select it again")

type pickedBatch struct {
	view.AttachmentSelection
	cards []*composer.Attachment
}

// Bound enumeration itself: a very large directory must not be materialized or
// sorted before the limit is enforced. No upload starts until admission succeeds.
func collectPicked(ctx context.Context, mode view.AttachmentPickMode, paths []string, capacity int) (batch pickedBatch, err error) {
	defer func() {
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			var sourceError *attachmentSourceError
			if !errors.As(err, &sourceError) {
				err = &attachmentSourceError{key: "files_upload_source", reason: "read_failed", err: err}
			}
		}
	}()
	if err := ctx.Err(); err != nil {
		return pickedBatch{}, err
	}
	if mode > view.PickDirectory || (mode != view.PickMultipleFiles && len(paths) > 1) || (mode != view.PickDirectory && len(paths) > capacity) {
		return pickedBatch{}, sourceAttachmentFault("chat_attachment_limit", "too_many", protocol.ErrorCodeInvalidRequest, "invalid number of selected attachments")
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			return pickedBatch{}, sourceAttachmentFault("files_upload_source", "not_absolute", protocol.ErrorCodeInvalidRequest, "invalid attachment selection")
		}
		dir, rel := filepath.Dir(p), filepath.Base(p)
		if mode == view.PickDirectory {
			dir, rel = p, "."
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			return pickedBatch{}, err
		}
		err = batch.collectRoot(ctx, root, dir, rel, mode == view.PickDirectory, capacity)
		root.Close()
		if err != nil {
			return pickedBatch{}, err
		}
	}
	if mode == view.PickDirectory && len(paths) > 0 && batch.Files == 0 {
		return pickedBatch{}, sourceAttachmentFault("files_upload_source", "empty_directory", protocol.ErrorCodeInvalidRequest, "selected folder has no regular files")
	}
	if mode == view.PickDirectory {
		slices.SortFunc(batch.cards, func(a, b *composer.Attachment) int { return strings.Compare(a.PickedName, b.PickedName) })
	}
	return batch, nil
}

func (b *pickedBatch) collectRoot(ctx context.Context, root *os.Root, dir, rel string, folder bool, capacity int) error {
	identity, err := root.Stat(".")
	if err != nil {
		return err
	}
	if folder {
		st, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !st.IsDir() || !os.SameFile(st, identity) {
			return errPickedChanged
		}
	}
	var visit func(string) error
	visit = func(name string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if info.IsDir() && folder {
			b.Directories++
			if b.Directories > maxPickedDirectories {
				return sourceAttachmentFault("files_upload_too_large", "too_large", protocol.ErrorCodeInvalidRequest, fmt.Sprintf("selection exceeds %d directories", maxPickedDirectories))
			}
			d, err := openPickedAt(root, name)
			if err != nil {
				return err
			}
			defer d.Close()
			st, err := d.Stat()
			if err != nil || !os.SameFile(st, info) {
				return errPickedChanged
			}
			for {
				entries, err := d.ReadDir(1)
				if len(entries) > 0 {
					if err := visit(filepath.Join(name, entries[0].Name())); err != nil {
						return err
					}
				}
				if err == io.EOF {
					return nil
				}
				if err != nil {
					return err
				}
			}
		}
		if !info.Mode().IsRegular() {
			if info.IsDir() {
				return sourceAttachmentFault("files_upload_directory", "directory", protocol.ErrorCodeInvalidRequest, "directories cannot be attached")
			}
			return sourceAttachmentFault("files_upload_special_source", "special_source", protocol.ErrorCodeInvalidRequest, "select regular files or a folder containing only regular files and directories")
		}
		if b.Files >= capacity {
			return sourceAttachmentFault("chat_attachment_limit", "too_many", protocol.ErrorCodeInvalidRequest, fmt.Sprintf("a message supports up to %d attachments", composer.MaxAttachments))
		}
		size := uint64(info.Size())
		if size > attachmentMaximum-b.Bytes {
			return sourceAttachmentFault("files_upload_too_large", "too_large", protocol.ErrorCodeInvalidRequest, fmt.Sprintf("selection exceeds %d MiB", attachmentMaximum>>20))
		}
		// Recheck both the root and the opened file on every upload or retry.
		// Moving a parent, changing a link or swapping the file cannot broaden the grant.
		open := func() (*os.File, error) {
			current, err := os.OpenRoot(dir)
			if err != nil {
				return nil, err
			}
			defer current.Close()
			st, err := current.Stat(".")
			if err != nil || !os.SameFile(st, identity) {
				return nil, errPickedChanged
			}
			selected, err := current.Lstat(name)
			if err != nil || !os.SameFile(selected, info) {
				return nil, errPickedChanged
			}
			file, err := openPickedAt(current, name)
			if err != nil {
				return nil, err
			}
			st, err = file.Stat()
			if err != nil || !st.Mode().IsRegular() || !os.SameFile(st, info) || st.Size() != info.Size() || !st.ModTime().Equal(info.ModTime()) {
				file.Close()
				return nil, errPickedChanged
			}
			return file, nil
		}
		media := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		if t, _, e := mime.ParseMediaType(media); e == nil {
			media = t
		} else {
			media = "application/octet-stream"
		}
		b.Files++
		b.Bytes += size
		b.cards = append(b.cards, &composer.Attachment{Name: filepath.Base(name), PickedName: filepath.ToSlash(name), Size: info.Size(), Mime: media, OpenPicked: open})
		return nil
	}
	return visit(rel)
}
