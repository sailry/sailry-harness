//go:build !mygo1

package panel

import (
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (pr *Project) liveFileEditor(c *ui.Context, path string, own bool) {
	pr.renderFileEditor(c, path, own, false, nil, nil)
}

func (pr *Project) renderFileEditor(c *ui.Context, path string, own, stacked bool, allowWrite func() bool, save func()) {
	item := pr.Files.items[path]
	if path == "" || item == nil || !item.loaded && !item.dirty {
		empty(c, icons.File, "file_empty")
		return
	}
	if own {
		// A page can take over a closing panel's editor before its next
		// Changed callback. Retain that native input before rebinding it.
		pr.syncDocument(path, item)
	}
	if item.documentState().unavailable && !item.dirty {
		empty(c, icons.File, "file_empty")
		return
	}
	state := item.documentState()
	writable := func() bool { return own && pr.fileWritable(item) && (allowWrite == nil || allowWrite()) }
	key := func(key ui.Key, mods ui.Modifiers) bool {
		if allowWrite == nil {
			return pr.editorKey(c, path, key, mods)
		}
		if save != nil && key == ui.KeyS && mods == editorPrimaryModifier() {
			if writable() {
				save()
			}
			return true
		}
		return writable() && pr.editorKey(c, path, key, mods)
	}
	markdown, notebook := markdownFile(path), strings.HasSuffix(strings.ToLower(path), ".ipynb")
	if item.pendingLine > 0 {
		item.source = 1
	}
	if markdown && (state.rich == nil || state.richSource != item.draft) {
		state.richSafe = richMarkdownSafe(item.draft)
		state.rich = richtext.NewDocument(richtext.ParseMarkdown(item.draft))
		state.richSource = item.draft
		state.richOriginal, state.richCanonical = item.draft, state.rich.Text().Markdown()
		state.richVersion = state.rich.Version()
	}
	titled := false
	if allowWrite == nil {
		titled = pr.editorToolbar(c, path, markdown, notebook, stacked)
	}
	switch {
	case notebook && item.source == 0:
		pr.notebookEditorPreview(c, path, own)
	case markdown && item.source == 0 && state.richSafe:
		ui.Column(c.Key("document")).Bind(state.focusFor(own)).Disabled(!own || pr.documentsLocked()).
			Grow(1).MinHeight(0).FillWidth().MaxWidth(912).AlignSelf(ui.Center).Padding(12, 16).Children(func() {
			typography := richtext.Theme{ParagraphSpacing: 0.55}
			for i := range typography.Headings {
				typography.Headings[i] = richtext.HeadingStyle{LineHeight: 1.35, Top: 0.8, Bottom: 0.4}
			}
			options := richtext.EditorOptions{
				Font:     ui.Font{Size: kit.MarkdownBodyFont, LineHeight: 1.75},
				Theme:    &typography,
				ReadOnly: !writable(),
				OnKey:    key,
				OnLinkCommand: func() {
					if writable() {
						pr.runEditorAction(c, path, "link")
					}
				},
			}
			if richtext.EditorBase(c.Key(path), state.rich, options).Grow(1).MinHeight(0).Changed() && writable() {
				pr.syncRichDraft(path)
			}
		})
	case markdown && item.source == 0:
		props := kit.MarkdownProps{Variant: kit.MarkdownFile}
		if pr.Actions != nil && pr.Actions.DocumentMarkdown != nil {
			props.Options = pr.Actions.DocumentMarkdown(path)
		}
		ui.Scroll(c.Key("document")).Bind(state.focusFor(own)).TrackScroll(scroll(&item.text, own)).Grow(1).MinHeight(0).Padding(12, 16).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(880).AlignSelf(ui.Center).Children(func() { kit.Markdown(c, item.draftText(), props) })
		})
	default:
		ui.Scroll(c.Key("text")).Bind(state.focusFor(own)).Disabled(!own || pr.documentsLocked()).TrackScroll(scroll(&item.text, own)).Grow(1).MinHeight(0).Padding(12, 0).Children(func() {
			kit.Code(c, ui.Column(c.Key(path)), item.draft, kit.CodeOptions{Language: editor.LanguageFor(path), Numbers: true, Editable: writable(), Changed: func(text string) {
				if writable() {
					pr.FileChanged(path, text)
				}
			}, Bind: func(native *editor.State) {
				if !own || item.editor != native {
					native.SoftWrap = state.wrap
				} else {
					state.wrap = native.SoftWrap
				}
				if own {
					pr.bindEditor(path, native)
				}
				native.ReadOnly = !writable()
				native.OnInput = func(event ui.InputEvent) bool {
					return event.Kind == ui.InputKeyDown && key(event.Key, event.Mods)
				}
				if pending := state.pending; own && pending != nil && (!state.pendingEdit || writable()) {
					state.pending = nil
					state.pendingEdit = false
					pending(native)
				}
			}})
			if own && item.editor != nil {
				state.wrap = item.editor.SoftWrap
			}
		})
	}
	if allowWrite == nil {
		pr.editorFooter(c, path, markdown, stacked, titled)
	}
}
func editorPrimaryModifier() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Super
	}
	return ui.Ctrl
}
func (pr *Project) editorKey(c *ui.Context, path string, key ui.Key, mods ui.Modifiers) bool {
	primary := editorPrimaryModifier()
	if mods == primary && key == ui.KeyS {
		pr.saveEditor(c, path)
		return true
	}
	if !markdownFile(path) || !pr.fileWritable(pr.Files.item(path)) {
		return false
	}
	action := ""
	if mods == primary {
		action = map[ui.Key]string{ui.KeyB: "bold", ui.KeyI: "italic", ui.KeyE: "inline_code", ui.KeyK: "link"}[key]
	} else if mods == primary|ui.Shift && key == ui.KeyX {
		action = "strike"
	} else if mods == primary|ui.Alt && key >= ui.Key0 && key <= ui.Key6 {
		action = "block:paragraph"
		if key != ui.Key0 {
			action = "block:heading" + string(rune('0'+key-ui.Key0))
		}
	}
	if action == "" {
		return false
	}
	pr.runEditorAction(c, path, action)
	return true
}
func (pr *Project) saveEditor(c *ui.Context, path string) {
	item := pr.Files.item(path)
	if pr.fileWritable(item) && item.loaded && item.dirty && !item.documentState().saving && !item.documentState().partial && pr.Actions != nil && pr.Actions.SaveFile != nil {
		pr.Actions.SaveFile(c, path, item.draftText())
	}
}
func (pr *Project) syncRichDraft(path string) {
	item := pr.Files.item(path)
	state := item.documentState()
	if state.rich != nil && state.rich.Version() != state.richVersion {
		state.richVersion = state.rich.Version()
		text := state.rich.Text().Markdown()
		if text == state.richCanonical {
			text = state.richOriginal
		}
		state.richSource = text
		pr.FileChanged(path, text)
	}
}
func (pr *Project) editorFooter(c *ui.Context, path string, markdown, stacked, titled bool) {
	item := pr.Files.item(path)
	state := item.documentState()
	line, column := 1, 1
	if markdown && item.source == 0 && state.richSafe && state.rich != nil {
		_, caret := state.rich.Selection()
		text := []rune(state.rich.Text().String())
		prefix := string(text[:min(caret, len(text))])
		line = strings.Count(prefix, "\n") + 1
		column = utf8.RuneCountInString(prefix[strings.LastIndexByte(prefix, '\n')+1:]) + 1
	} else if item.editor != nil {
		position := item.editor.CursorPos()
		line, column = position.Line+1, position.Col+1
	}
	language := ""
	if value := editor.LanguageFor(path); value != nil {
		language = value.Name
	}
	fileFooter(c, !stacked).Children(func() {
		if titled {
			ui.Spacer(c)
		} else {
			ui.Text(c, path).FontSize(kit.BadgeFont).SingleLine().Grow(1).Shrink(1).ContextMenu(pr.editorPathMenu(c, path))
		}
		if state.saving {
			ui.Text(c, i18n.T(c, "files_saving")).FontSize(kit.BadgeFont).SingleLine()
		} else if state.changed {
			ui.Text(c, i18n.T(c, "files_changed_on_disk")).FontSize(kit.BadgeFont).SingleLine()
		} else if state.partial {
			ui.Text(c, i18n.T(c, "files_content_partial")).FontSize(kit.BadgeFont).SingleLine()
		}
		ui.Text(c, i18n.T(c, "files_cursor_position", "line", line, "column", column)).FontSize(kit.BadgeFont).SingleLine()
		ui.Text(c, "UTF-8").FontSize(kit.BadgeFont).SingleLine()
		if language != "" {
			ui.Text(c, language).FontSize(kit.BadgeFont).SingleLine()
		}
	})
}

func (pr *Project) editorPathMenu(c *ui.Context, path string) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		if menu.Item(i18n.T(c, "files_copy_path")).Chosen() {
			c.WriteClipboard(path)
		}
		if menu.Item(i18n.T(c, "files_open_system")).Chosen() {
			pr.ApplyFileAction(c, FileAction{Kind: "files_open_system", Paths: []string{path}})
		}
	}
}
