package live

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"path"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type documentTabPreview struct {
	mu          sync.Mutex
	title       string
	file        conversation.File
	raw         []byte
	digest      string
	doc         fileview.Document
	hasFallback bool
	view        fileview.View
	cancel      context.CancelFunc
	closed      bool
}

func (p *documentTabPreview) close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	cancel := p.cancel
	p.cancel = nil
	img := p.file.Image
	p.file = conversation.File{}
	p.view = fileview.View{}
	p.raw = nil
	p.doc = fileview.Document{}
	p.hasFallback = false
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	releasePreviewImage(img)
}

// openDocumentTab opens a read-only file or rich document preview in the active
// page's right panel, falling back to the modal preview dialog when the active
// page cannot host dynamic panel tabs (e.g. pages owning WorkspaceSlots.Details).
func (h *windowViewHost) openDocumentTab(spec view.DocumentTabSpec) bool {
	if !h.open() {
		return false
	}
	key := strings.TrimSpace(spec.Key)
	name := strings.TrimSpace(spec.Name)
	if key == "" || name == "" || (spec.Read == nil && spec.Data == nil) {
		return false
	}
	root := h.runtime.localRuntime()
	if root == nil || root.App == nil {
		return false
	}
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	title := cmp.Or(strings.TrimSpace(spec.Title), base)
	tabID := "doc-tab/" + key
	limit := uint64(fileview.Limit)
	if fileview.IsRichDocument(name) {
		limit = uint64(fileview.DocumentLimit)
	}
	// Keep source buffers and reader closures out of the long-lived renderer.
	read, openExternal, icon := spec.Read, spec.OpenExternal, spec.Icon
	inline := read == nil
	oversized := inline && uint64(len(spec.Data)) > limit
	var inlineData []byte
	if inline && !oversized {
		inlineData = bytes.Clone(spec.Data)
	}
	readBytes := func(ctx context.Context, progress func(copied, total uint64)) ([]byte, error) {
		if read != nil {
			data, err := read(ctx, limit, progress)
			if err == nil && uint64(len(data)) > limit {
				return nil, errPreviewLarge
			}
			return data, err
		}
		if oversized {
			return nil, errPreviewLarge
		}
		return inlineData, nil
	}

	return h.post(func(*ui.Context) {
		if !h.open() || root.App == nil {
			return
		}
		if !root.App.CanHostModulePanel() {
			root.openFilePreviewWithCallbacks(name, fileview.Callbacks{OpenExternal: openExternal}, readBytes)
			return
		}

		ctx, cancel := context.WithCancel(root.ctx)
		kind := attachmentFileKind(name, "")
		isHTML := htmlFile(name)
		if isHTML {
			kind = conversation.CodeFile
		}
		var showSource bool
		initialState := conversation.PreviewLoading
		if kind == conversation.OtherFile {
			initialState = conversation.PreviewReady
		}
		file := conversation.File{
			ID:    tabID,
			Path:  name,
			Kind:  kind,
			State: initialState,
		}
		state := &documentTabPreview{
			title:  title,
			file:   file,
			cancel: cancel,
		}

		h.mu.Lock()
		if h.docTabs == nil {
			h.docTabs = map[string]*documentTabPreview{}
		}
		prev := h.docTabs[key]
		h.docTabs[key] = state
		h.mu.Unlock()
		if prev != nil {
			prev.close()
		}

		h.openPanelTabOnUI(view.PanelTabSpec{
			OwnsInset: true,
			Kind:      "document",
			Key:       key,
			Title:     title,
			Icon:      cmp.Or(icon, icons.FileText),
			BusyFunc: func() bool {
				state.mu.Lock()
				busy := !state.closed && state.file.State == conversation.PreviewLoading
				state.mu.Unlock()
				return busy
			},
			Render: func(c *ui.Context) {
				state.mu.Lock()
				curFile := state.file
				raw := state.raw
				digest := state.digest
				doc := state.doc
				hasFallback := state.hasFallback
				state.mu.Unlock()

				callbacks := fileview.Callbacks{
					OpenExternal: openExternal,
				}
				if curFile.State == conversation.PreviewReady && len(raw) > 0 {
					if callbacks.OpenExternal == nil && root.canOpenLocalBytes() {
						callbacks.OpenExternal = func() { root.openLocalBytes(base, raw) }
					}
					if root.canSaveLocalBytes() {
						callbacks.Download = func() { root.saveLocalBytes(base, raw) }
					}
				}
				// Keep HTML inside the same read-only sandbox used for worktree pages.
				// Source remains available when the platform cannot create a WebView.
				htmlPreview := isHTML && curFile.State == conversation.PreviewReady && curFile.Kind == conversation.CodeFile &&
					root.browser != nil && root.browser.available
				if htmlPreview && !showSource {
					callbacks.Render = func(c *ui.Context, f conversation.File) bool {
						return root.documentView(c, documentSource{edges: previewBottom, content: protocol.ArtifactContent{Html: f.Text}, page: tabID})
					}
				}
				if curFile.Kind == conversation.DocumentFile && curFile.State == conversation.PreviewReady {
					callbacks.Render = func(c *ui.Context, f conversation.File) bool {
						if root.richDocumentView(c, richDocumentSource{edges: previewBottom, id: tabID, name: f.Name(), digest: digest, data: raw, immutable: inline}) {
							return true
						}
						if hasFallback {
							doc.DrawPanel(c, f.ID)
							return true
						}
						return false
					}
				}
				pal := theme.Of(c)
				ui.Column(c.Key(tabID)).Fill().MinWidth(0).MinHeight(0).Children(func() {
					ui.Row(c.Key("toolbar")).Height(36).PaddingX(8).AlignItems(ui.Center).
						BorderWidth(0, 0, 1, 0).BorderColor(pal.Border).
						Label(i18n.T(c, "content_preview")).Children(func() {
						fileview.Title(c, curFile)
						if htmlPreview {
							icon, label := icons.FileCode, "content_source"
							if showSource {
								icon, label = icons.Eye, "content_preview"
							}
							kit.IconButton(c.Key("html-mode"), icon, i18n.T(c, label), 32, false).OnClick(func() { showSource = !showSource })
						}
						fileview.Tools(c, curFile, callbacks)
					})
					fileview.Content(c, &state.view, tabID, curFile, callbacks)
				})
			},
			OnClose: func() {
				h.mu.Lock()
				if h.docTabs[key] == state {
					delete(h.docTabs, key)
				}
				h.mu.Unlock()
				state.close()
			},
		})

		if kind == conversation.OtherFile {
			return
		}
		if !root.async(func() {
			data, err := readBytes(ctx, func(copied, size uint64) {
				if size == 0 {
					return
				}
				share := float64(copied) / float64(size)
				root.enqueue(func(*ui.Context) {
					state.mu.Lock()
					active := !state.closed && ctx.Err() == nil
					state.mu.Unlock()
					if active {
						state.view.Progress = share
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
					if parsed, readErr := fileview.ReadDocument(ctx, name, raw); readErr == nil {
						doc, hasFallback = parsed, true
					}
				}
			case !utf8.Valid(data):
				loaded.Kind = conversation.OtherFile
			default:
				loaded.Text = string(data)
			}
			if loaded.State == conversation.PreviewReady && len(data) > 0 && len(raw) == 0 {
				raw = data
			}
			root.enqueue(func(c *ui.Context) {
				state.mu.Lock()
				if state.closed || ctx.Err() != nil {
					state.mu.Unlock()
					releasePreviewImage(loaded.Image)
					return
				}
				state.file = loaded
				state.raw, state.digest = raw, digest
				state.doc, state.hasFallback = doc, hasFallback
				state.mu.Unlock()
				if err != nil {
					root.downloadOutcome(c, err)
				}
				c.Invalidate()
			})
		}) {
			cancel()
			state.mu.Lock()
			if !state.closed {
				state.file.State = conversation.PreviewFailed
			}
			state.mu.Unlock()
		}
	})
}
