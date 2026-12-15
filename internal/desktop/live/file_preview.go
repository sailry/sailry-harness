package live

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// filePreview is the window's file or image preview, read by the captured
// source owner. A newer preview replaces it and cancels its pending read.
type filePreview struct {
	owner       *Runtime
	worktree    protocol.WorktreeID
	open        bool
	file        conversation.File
	view        fileview.View
	callbacks   fileview.Callbacks
	cancel      context.CancelFunc
	releaseGIF  func()
	raw         []byte
	digest      string
	doc         fileview.Document
	hasFallback bool
}

func (r *Runtime) beginFilePreview(file conversation.File, callbacks fileview.Callbacks) (*filePreview, context.Context) {
	root := r.localRuntime()
	root.invalidateFilePreview(nil)
	ctx, cancel := context.WithCancel(r.ctx)
	preview := &filePreview{owner: r, open: true, file: file, callbacks: callbacks, cancel: cancel}
	root.filePreview = preview
	return preview, ctx
}

func (r *Runtime) invalidateFilePreview(worktree *protocol.WorktreeID) {
	root := r.localRuntime()
	preview := root.filePreview
	if preview == nil || r.parent != nil && preview.owner != r || worktree != nil && preview.worktree != *worktree {
		return
	}
	if preview.cancel != nil {
		preview.cancel()
	}
	if preview.releaseGIF != nil {
		preview.releaseGIF()
	}
	if preview.file.State == conversation.PreviewReady {
		releasePreviewImage(preview.file.Image)
	}
	*preview = filePreview{}
	root.filePreview = nil
}

func releasePreviewImage(img *conversation.Image) {
	if img != nil {
		bitmap, _ := img.Source.(*ui.Bitmap)
		releaseAttachmentBitmap(bitmap)
	}
}

// errPreviewLarge is a read refused at fileview.Limit.
var errPreviewLarge = errors.New("file is past the preview limit")

// previewBuffer collects a read of at most fileview.Limit bytes.
type previewBuffer struct{ bytes.Buffer }

func (*previewBuffer) Close() error { return nil }

// openFilePreview shows path in the preview dialog, read by read, which
// reports its progress as it goes. A file no preview can draw is not read:
// the dialog names it.
func (r *Runtime) openFilePreview(path string, read func(context.Context, func(copied, size uint64)) ([]byte, error)) {
	r.openFilePreviewWithCallbacks(path, fileview.Callbacks{}, read)
}

func (r *Runtime) openFilePreviewWithCallbacks(path string, callbacks fileview.Callbacks, read func(context.Context, func(copied, size uint64)) ([]byte, error)) {
	root := r.localRuntime()
	file := conversation.File{ID: "file-preview", Path: path, Kind: attachmentFileKind(path, "")}
	preview, ctx := r.beginFilePreview(file, callbacks)
	if file.Kind == conversation.OtherFile {
		return
	}
	file.State = conversation.PreviewLoading
	preview.file = file
	if !root.async(func() {
		// A fast stream may report every chunk while the window is hidden.
		// Keep only the latest progress until the next frame consumes it.
		var mu sync.Mutex
		var latest float64
		var queued bool
		data, err := read(ctx, func(copied, size uint64) {
			if size == 0 || ctx.Err() != nil {
				return
			}
			mu.Lock()
			latest = float64(copied) / float64(size)
			if queued {
				mu.Unlock()
				return
			}
			queued = true
			mu.Unlock()
			root.enqueue(func(*ui.Context) {
				mu.Lock()
				share := latest
				queued = false
				mu.Unlock()
				if root.filePreview == preview && preview.open && ctx.Err() == nil {
					preview.view.Progress = share
				}
			})
		})
		if ctx.Err() != nil {
			return
		}
		loaded := file
		loaded.State = conversation.PreviewReady
		var raw []byte
		var digest string
		var doc fileview.Document
		var hasFallback bool
		switch {
		case errors.Is(err, errPreviewLarge):
			loaded.State, err = conversation.PreviewLarge, nil
		case faultCode(err) == protocol.ErrorCodeRevisionConflict:
			loaded.State = conversation.PreviewChanged
		case err != nil:
			loaded.State = conversation.PreviewFailed
		case loaded.Kind == conversation.ImageFile:
			bitmap, decodeErr := decodeAttachmentBitmap(data)
			if decodeErr != nil {
				loaded.State, err = conversation.PreviewFailed, decodeErr
				break
			}
			width, height := bitmap.Size()
			loaded.Image = &conversation.Image{ID: loaded.ID, Name: loaded.Name(), Width: width, Height: height, Source: bitmap}
		case loaded.Kind == conversation.DocumentFile:
			raw = data
			digest = richDocumentDigest(raw)
			if !root.richDocumentAvailable() {
				if parsed, readErr := fileview.ReadDocument(ctx, path, raw); readErr == nil {
					doc, hasFallback = parsed, true
				}
			}
		case !utf8.Valid(data):
			// Named as text or code and holding something else: there is
			// no text to show.
			loaded.Kind = conversation.OtherFile
		default:
			loaded.Text = string(data)
		}
		if loaded.State == conversation.PreviewReady && len(data) > 0 && len(raw) == 0 {
			raw = data
		}
		root.enqueue(func(c *ui.Context) {
			if root.filePreview != preview || !preview.open || ctx.Err() != nil {
				releasePreviewImage(loaded.Image)
				return
			}
			if err != nil {
				root.downloadOutcome(c, err)
			}
			preview.file = loaded
			preview.raw, preview.digest = raw, digest
			preview.doc, preview.hasFallback = doc, hasFallback
			if loaded.State == conversation.PreviewReady && len(preview.raw) > 0 {
				if preview.callbacks.OpenExternal == nil && root.canOpenLocalBytes() {
					preview.callbacks.OpenExternal = func() { root.openLocalBytes(path, preview.raw) }
				}
				if preview.callbacks.Download == nil && root.canSaveLocalBytes() {
					preview.callbacks.Download = func() { root.saveLocalBytes(path, preview.raw) }
				}
			}
			if loaded.Kind == conversation.DocumentFile {
				preview.callbacks.Render = func(c *ui.Context, f conversation.File) bool {
					if root.richDocumentView(c, richDocumentSource{id: "dialog-preview/" + f.Path, name: f.Name(), digest: preview.digest, data: preview.raw}) {
						return true
					}
					if preview.hasFallback {
						preview.doc.Draw(c, f.ID)
						return true
					}
					return false
				}
			}
		})
	}) {
		preview.cancel()
		preview.file.State = conversation.PreviewFailed
	}
}

// renderFilePreview draws the preview dialog while it is open; closing it
// stops a read still running.
func (r *Runtime) renderFilePreview(c *ui.Context) {
	preview := r.localRuntime().filePreview
	if preview == nil {
		return
	}
	if preview.open {
		fileview.Dialog(c, "file-preview", &preview.view, preview.file, &preview.open, preview.callbacks)
	}
	if !preview.open {
		r.localRuntime().invalidateFilePreview(nil)
	}
}
