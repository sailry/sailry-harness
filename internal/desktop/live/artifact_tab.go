package live

import (
	"cmp"
	"strings"
	"sync"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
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

type crossArtifactPreview struct {
	mu      sync.Mutex
	title   string
	loading bool
	errMsg  string
	content *protocol.ArtifactContent
	file    conversation.File
	images  *documentImages
	view    fileview.View
	closed  bool
}

// openArtifact opens a session-owned HTML artifact read-only in the active
// page's right panel (works on Bot, Tasks, and Conversation pages).
func (h *windowViewHost) openArtifact(node protocol.NodeID, session protocol.SessionID, artifact protocol.ArtifactID, title string) bool {
	if !h.open() || session == (protocol.SessionID{}) || artifact == (protocol.ArtifactID{}) {
		return false
	}
	root := h.runtime.localRuntime()
	if root == nil || root.controller == nil || root.App == nil {
		return false
	}
	if node == (protocol.NodeID{}) {
		node = root.controller.Target()
	}
	owner := root.runtimeFor(node.String())
	if owner == nil || owner.controller == nil {
		return false
	}
	key := node.String() + "/" + session.String() + "/" + artifact.String()
	tab := modulePanelTabKey("artifact", key)
	seq := h.trackPanelTab(tab)
	ok := h.post(func(*ui.Context) {
		h.mu.Lock()
		current := h.panelTabs[tab] == seq
		h.mu.Unlock()
		if !current {
			return
		}
		if root.runtimeFor(node.String()) != owner || owner.ctx.Err() != nil {
			h.untrackPanelTab(tab, seq)
			return
		}
		// Replacing a module tab updates its callbacks in place. Retire
		// the previous document first without moving its tab in the strip.
		if root.App.Panel.IsModuleTab(tab) {
			root.App.Panel.DiscardTabChrome(tab)
		}
		h.mountModulePanelTab(tab, seq, owner.artifactPanel(key, session, artifact, title))
	})
	if !ok {
		h.untrackPanelTab(tab, seq)
	}
	return ok
}

func (owner *Runtime) artifactPanel(key string, session protocol.SessionID, artifact protocol.ArtifactID, title string) view.PanelTabSpec {
	pageID := "cross-artifact/" + key
	initialTitle := cmp.Or(strings.TrimSpace(title), "Document")
	state := &crossArtifactPreview{
		title:   initialTitle,
		loading: true,
	}
	baseCtx := owner.ctx
	if owner.attachments != nil && owner.attachments.ctx != nil {
		baseCtx = owner.attachments.ctx
	}
	descriptor := attachmentDescriptor{session: session, name: initialTitle}
	images := newDocumentImages(baseCtx, owner, descriptor, "")
	state.images = images

	owner.async(func() {
		output, err := owner.controller.Do(images.ctx, protocol.Command{
			Kind: "read_artifact",
			Data: &protocol.CommandReadArtifactPayload{ID: artifact, Session: &session},
		})
		var loaded *protocol.ArtifactContent
		var mdText string
		if images.ctx.Err() != nil {
			return
		}
		if err == nil {
			if c, ok := detail[protocol.ArtifactContent](output.Data); ok && output.Kind == "artifact" && c.Artifact.ID == artifact {
				c.Html = images.inlineHTML(c.Html)
				loaded = &c
				mdText, _ = htmltomarkdown.ConvertString(c.Html)
			} else {
				err = fileActionFault(protocol.ErrorCodeNotFound, "artifact is unavailable")
			}
		}
		owner.enqueue(func(c *ui.Context) {
			state.mu.Lock()
			closed := state.closed
			if !closed {
				state.loading = false
				if err != nil {
					state.errMsg = err.Error()
				} else if loaded != nil {
					docTitle := cmp.Or(strings.TrimSpace(loaded.Artifact.Title), initialTitle)
					state.title = docTitle
					state.content = loaded
					state.file = conversation.File{
						ID:       pageID,
						Path:     docTitle,
						Kind:     conversation.MarkdownFile,
						Document: true,
						Text:     mdText,
						State:    conversation.PreviewReady,
					}
				}
			}
			state.mu.Unlock()
			if !closed {
				c.Invalidate()
			}
		})
	})

	titleFor := func() string {
		state.mu.Lock()
		defer state.mu.Unlock()
		return state.title
	}
	return view.PanelTabSpec{
		OwnsInset: true,
		Kind:      "artifact",
		Key:       key,
		Title:     initialTitle,
		TitleFunc: titleFor,
		Icon:      icons.FileText,
		Render: func(c *ui.Context) {
			state.mu.Lock()
			loading := state.loading
			errMsg := state.errMsg
			content := state.content
			file := state.file
			state.mu.Unlock()
			if loading {
				ui.Column(c.Key("artifact-loading")).Fill().Center().Children(func() {
					kit.Loader(c, 18)
				})
				return
			}
			if errMsg != "" || content == nil {
				ui.Box(c.Key("artifact-error")).Fill().Padding(16).Children(func() {
					kit.EmptyBox(c, "empty", cmp.Or(errMsg, i18n.T(c, "unavailable")))
				})
				return
			}
			art := content.Artifact
			desc := attachmentDescriptor{session: session, name: file.Path, artifact: &art}
			// Zero conversation keeps the preview strictly read-only across sessions.
			source := documentSource{edges: previewBottom, content: *content, owner: owner, page: pageID, viewID: pageID}
			callbacks := fileview.Callbacks{
				OpenExternal: func() {
					owner.openExternalArtifact(desc, owner.documentMount(c, source))
				},
				Markdown: images.options(),
				Render: func(c *ui.Context, _ conversation.File) bool {
					return owner.documentView(c, source)
				},
			}
			pal := theme.Of(c)
			ui.Column(c.Key(pageID)).Fill().MinWidth(0).MinHeight(0).Children(func() {
				ui.Row(c.Key("toolbar")).Height(36).PaddingX(8).AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(pal.Border).
					Label(i18n.T(c, "content_preview")).Children(func() {
					fileview.Title(c, file)
					fileview.Tools(c, file, callbacks)
				})
				fileview.Content(c, &state.view, pageID, file, callbacks)
			})
		},
		OnClose: func() {
			state.mu.Lock()
			state.closed = true
			state.content = nil
			state.file = conversation.File{}
			state.view = fileview.View{}
			state.mu.Unlock()
			images.cancel()
		},
	}
}
