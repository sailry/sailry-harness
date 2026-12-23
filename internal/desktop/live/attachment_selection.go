package live

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The in-app picker and file drops accept both kinds in one selection.
const pickEntries = view.PickDirectory + 1

var errPickedChanged = sourceAttachmentFault("files_upload_source", "changed", protocol.ErrorCodeRevisionConflict, "selected attachment changed; select it again")

type pickedBatch struct {
	view.AttachmentSelection
	cards   []*composer.Attachment
	folders []string
}

// A folder identifies a location. Inspect only the selected entry, never
// enumerate its children or charge them to the file upload budget.
func collectEntries(ctx context.Context, paths []string, capacity int) (pickedBatch, error) {
	return collectPicked(ctx, pickEntries, paths, capacity)
}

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
	if mode != pickEntries && (mode > view.PickDirectory || mode != view.PickMultipleFiles && len(paths) > 1) {
		return pickedBatch{}, sourceAttachmentFault("chat_attachment_limit", "too_many", protocol.ErrorCodeInvalidRequest, "invalid number of selected attachments")
	}
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return pickedBatch{}, err
		}
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			return pickedBatch{}, sourceAttachmentFault("files_upload_source", "not_absolute", protocol.ErrorCodeInvalidRequest, "invalid attachment selection")
		}
		if mode == pickEntries || mode == view.PickDirectory {
			info, err := os.Lstat(p)
			if err != nil {
				return pickedBatch{}, err
			}
			if info.IsDir() {
				if !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) {
					return pickedBatch{}, sourceAttachmentFault("files_upload_source", "invalid_path", protocol.ErrorCodeInvalidRequest, "invalid directory reference")
				}
				batch.folders = append(batch.folders, p)
				batch.Directories++
				continue
			}
			if mode == view.PickDirectory {
				return pickedBatch{}, sourceAttachmentFault("files_upload_source", "not_directory", protocol.ErrorCodeInvalidRequest, "expected a directory")
			}
		}
		if err := batch.collectFile(filepath.Dir(p), filepath.Base(p), capacity); err != nil {
			return pickedBatch{}, err
		}
	}
	return batch, nil
}

func (b *pickedBatch) collectFile(dir, name string, capacity int) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	identity, err := root.Stat(".")
	if err != nil {
		return err
	}
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		if info.IsDir() {
			return sourceAttachmentFault("files_upload_directory", "directory", protocol.ErrorCodeInvalidRequest, "directories cannot be attached")
		}
		return sourceAttachmentFault("files_upload_special_source", "special_source", protocol.ErrorCodeInvalidRequest, "select regular files or directory references")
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
