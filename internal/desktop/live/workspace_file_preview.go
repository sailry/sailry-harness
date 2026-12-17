package live

import (
	"fmt"
	"path"
	"unicode/utf8"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (p *workspaceProject) openDocumentPreview(relative string) {
	r := p.runtime
	if r.attachments == nil {
		return
	}
	descriptor := attachmentDescriptor{worktree: p.owner.ID, path: relative, name: path.Base(relative)}
	id := "worktree-file/" + r.controller.Target().String() + "/" + p.owner.ID.String() + "/" + relative
	initialKind := conversation.OtherFile
	if fileview.IsRichDocument(relative) {
		initialKind = conversation.DocumentFile
	}
	var preview *worktreeDocumentPreview
	p.panel.ShowFilePreview(relative, func(c *ui.Context, view *fileview.View, stacked bool) {
		if preview == nil {
			preview = &worktreeDocumentPreview{
				file:   conversation.File{ID: id, Path: relative, Kind: initialKind, State: conversation.PreviewLoading},
				images: newDocumentImages(r.attachments.ctx, r, descriptor, ""),
			}
			r.readWorktreeDocument(descriptor, preview)
		}
		current := preview
		current.draw(c, view, r, stacked, func() {
			file := descriptor
			file.revision = current.revision
			r.openExternalAttachment(file, false)
		})
	}, func() {
		if preview != nil {
			preview.images.cancel()
			preview = nil
		}
	})
	p.showItem(panel.Files, relative)
}

type worktreeDocumentPreview struct {
	file        conversation.File
	revision    *string
	images      *documentImages
	html        protocol.ArtifactContent
	document    fileview.Document
	hasFallback bool
	raw         []byte
	digest      string
}

func (p *worktreeDocumentPreview) draw(c *ui.Context, view *fileview.View, r *Runtime, stacked bool, open func()) {
	file := p.file
	callbacks := fileview.Callbacks{
		OpenExternal: open, Markdown: p.images.options(),
		Render: func(c *ui.Context, _ conversation.File) bool {
			if htmlFile(file.Path) {
				return r.documentView(c, documentSource{edges: previewBottom, content: p.html, page: file.ID})
			}
			if r.richDocumentView(c, richDocumentSource{edges: previewBottom, id: file.ID, name: file.Name(), digest: p.digest, data: p.raw, immutable: true}) {
				return true
			}
			if p.hasFallback {
				p.document.DrawPanel(c, file.ID)
				return true
			}
			return false
		},
	}
	ui.Column(c.Key(file.ID)).Grow(1).MinHeight(0).Children(func() {
		bar := ui.Row(c.Key("toolbar")).Height(36).Shrink(0).PaddingX(8).Gap(4).AlignItems(ui.Center).Label(i18n.T(c, "content_preview"))
		if stacked {
			bar.Height(44).PaddingStart(14).PaddingEnd(40)
		}
		bar.Children(func() {
			if stacked {
				ui.Row(c.Key("filename")).Grow(1).MinWidth(0).Gap(7).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, conversation.FileIcon(file)).FontSize(kit.IconFont).TextColor(theme.Of(c).Primary).Shrink(0)
					ui.Text(c, file.Name()).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).Tooltip(file.Path)
				})
			} else {
				fileview.Title(c, file)
			}
			fileview.Tools(c, file, callbacks)
		})
		content := func() { fileview.Content(c, view, file.ID, file, callbacks) }
		if stacked {
			ui.Column(c.Key("preview")).Grow(1).MinHeight(0).MinWidth(0).Clip().Children(content)
		} else {
			content()
		}
	})
}

func (r *Runtime) readWorktreeDocument(descriptor attachmentDescriptor, preview *worktreeDocumentPreview) {
	ctx := preview.images.ctx
	isHTML := htmlFile(descriptor.path)
	if !r.async(func() {
		stream, size, revision, err := r.prepareAttachmentDownload(ctx, descriptor)
		limit := uint64(fileview.DocumentLimit)
		if isHTML {
			limit = fileview.Limit
		}
		if err == nil && size > limit {
			r.cancelAttachmentStream(stream)
			r.enqueue(func(*ui.Context) {
				if ctx.Err() == nil {
					preview.file.State = conversation.PreviewLarge
				}
			})
			return
		}
		var loaded fileview.Document
		var hasFallback bool
		var raw []byte
		var digest string
		var fragment, text string
		if err == nil {
			sink := &imageDownloadSink{limit: size}
			err = r.controller.Download(ctx, stream, size, revision, sink, nil)
			if err == nil {
				if isHTML {
					if !utf8.Valid(sink.data) {
						err = fmt.Errorf("HTML preview is not UTF-8 text")
					} else {
						html := string(sink.data)
						text, err = htmltomarkdown.ConvertString(html)
						if err == nil && ctx.Err() == nil {
							fragment = preview.images.inlineHTML(html)
						}
					}
				} else {
					raw = sink.data
					digest = richDocumentDigest(raw)
					if !r.richDocumentAvailable() {
						if doc, readErr := fileview.ReadDocument(ctx, descriptor.path, raw); readErr == nil {
							loaded, hasFallback = doc, true
						}
					}
				}
			}
		}
		r.enqueue(func(c *ui.Context) {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				preview.file.State = conversation.PreviewFailed
				r.reportKeys(c, err, "files_open_failed", "workspace_changed", "workspace_action_unknown")
				return
			}
			preview.file.State, preview.file.Size = conversation.PreviewReady, int64(size)
			preview.revision = &revision
			if isHTML {
				preview.file.Kind, preview.file.Text = conversation.MarkdownFile, text
				preview.html.Html = fragment
			} else {
				preview.file.Kind = conversation.DocumentFile
				preview.raw, preview.digest = raw, digest
				preview.document, preview.hasFallback = loaded, hasFallback
			}
		})
	}) {
		preview.file.State = conversation.PreviewFailed
	}
}
