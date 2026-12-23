package panel

import (
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func (pr *Project) liveFileEditor(c *ui.Context, path string, own bool) {
	pr.renderFileEditor(c, path, own, false, nil, nil)
}

func (pr *Project) renderFileEditor(c *ui.Context, path string, own, stacked bool, allowWrite func() bool, save func()) {
	// Loading, replacing or closing a file changes the mounted document. Edits,
	// focus changes, background updates and toolbar resizing must not do so.
	active := ui.NewMemo(func() *fileItem {
		pr.updates.read()
		item := pr.Files.items[path]
		if path == "" || item == nil || !item.dirty && (!item.loaded || item.documentState().unavailable) {
			return nil
		}
		return item
	})
	if own {
		// Reconcile pending native input on attachment, before building the view.
		ui.Watch(active.Get, func(item, _ *fileItem) {
			if item != nil {
				pr.syncDocument(path, item)
			}
		})
	}
	ui.DynamicOn(active.Get, func(item *fileItem) {
		if item == nil {
			empty(c, icons.File, "file_empty")
			return
		}
		state := item.documentState()
		writable := func() bool {
			pr.updates.read()
			return own && pr.fileWritable(item) && (allowWrite == nil || allowWrite())
		}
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
		var titled func() bool
		if allowWrite == nil {
			titled = pr.editorToolbar(c, path, markdown, notebook, stacked)
		}
		ui.DynamicOn(func() bool { pr.updates.read(); return (markdown || notebook) && item.source == 0 }, func(document bool) {
			target := state.focusFor(own)
			if !document {
				box := ui.ScrollView().Key("text").Disabled(func() bool { pr.updates.read(); return !own || pr.documentsLocked() }).TrackScroll(scroll(&item.text, own)).Style(style.Grow(1), style.MinHeight(0), style.Padding(12, 0))
				box.Children(func() { pr.mountSource(c, path, item, own, writable, key) })
				return
			}
			if notebook {
				// Starting a read can immediately publish a loading page. Keep that
				// write out of the preview builder and share the request across hosts.
				type request struct {
					draft     string
					requested bool
				}
				ui.Watch(func() request {
					pr.updates.read()
					return request{item.draftText(), state.notebookRequested}
				}, func(next, _ request) {
					if pr.Files.items[path] != item || pr.Actions == nil || pr.Actions.ReadNotebook == nil {
						return
					}
					if !state.notebookRequested || state.notebookDraft != next.draft {
						state.notebookRequested, state.notebookDraft = true, next.draft
						pr.Actions.ReadNotebook(path, 0)
					}
				})
				type page struct {
					draft           string
					data            *viewmodel.EditorNotebook
					cells           int
					loading, failed bool
				}
				ui.DynamicOn(func() page {
					pr.updates.read()
					p := page{draft: item.draft, data: state.notebook}
					if p.data != nil {
						p.cells = len(p.data.Cells)
						p.loading, p.failed = p.data.Loading, p.data.Failed
					}
					return p
				}, func(page) { pr.notebookEditorPreview(c, path, own) })
				return
			}
			// A replacement from disk is different from an echo of an edit made
			// here. Preserve the rich document (including its history) for echoes.
			ui.Watch(func() string { pr.updates.read(); return item.draft }, func(text, _ string) {
				if state.rich != nil && state.richSource == text {
					return
				}
				state.richSafe = richMarkdownSafe(text)
				state.rich = richtext.NewDocument(richtext.ParseMarkdown(text))
				state.richSource = text
				state.richOriginal, state.richCanonical = text, state.rich.Text().Markdown()
				state.richVersion = state.rich.Version()
				pr.Refresh()
			})
			type richView struct {
				doc      *richtext.Document
				readOnly bool
			}
			ui.DynamicOn(func() richView { return richView{state.rich, !writable()} }, func(view richView) {
				if view.doc == nil {
					return
				}
				if !state.richSafe {
					props := kit.MarkdownProps{Variant: kit.MarkdownFile}
					if pr.Actions != nil && pr.Actions.DocumentMarkdown != nil {
						props.Options = pr.Actions.DocumentMarkdown(path)
					}
					*target = ui.ScrollView().Key("document").TrackScroll(scroll(&item.text, own)).Style(style.Grow(1), style.MinHeight(0), style.Padding(12, 16)).Children(func() {
						ui.Column().Style(style.Width(style.Fill), style.MaxWidth(880), style.AlignSelf(style.Center)).Children(func() { kit.Markdown(c, item.draftText(), props) })
					})
					return
				}
				ui.Column().Key("document").Disabled(!own || pr.documentsLocked()).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.MaxWidth(912), style.AlignSelf(style.Center), style.Padding(12, 16)).Children(func() {
					typography := richtext.Theme{ParagraphSpacing: .55}
					for i := range typography.Headings {
						typography.Headings[i] = richtext.HeadingStyle{LineHeight: 1.35, Top: .8, Bottom: .4}
					}
					options := richtext.EditorOptions{FontSize: kit.MarkdownBodyFont, LineHeight: 1.75, Theme: &typography, ReadOnly: view.readOnly, OnKey: key,
						OnChange: func() {
							if writable() {
								pr.syncRichDraft(path)
							}
						},
						OnLinkCommand: func() {
							if writable() {
								pr.runEditorAction(c, path, "link")
							}
						},
					}
					*target = richtext.EditorBase(view.doc, options).Key(path).Style(style.Grow(1), style.MinHeight(0))
				})
			})
		})
		if titled != nil {
			ui.DynamicOn(func() [4]bool {
				pr.updates.read()
				return [4]bool{titled(), state.saving, state.partial, state.changed}
			}, func(info [4]bool) { pr.editorFooter(c, path, markdown, stacked, info[0]) })
		}
	})
}

// The file, not its current tab, owns the native editor. Reuse the State
// across language changes, page transfers, responsive layouts and tab switches.
// A closing copy never attaches the State in use by the accepting page.
func (pr *Project) mountSource(c *ui.Context, path string, item *fileItem, own bool, writable func() bool, key func(ui.Key, ui.Modifiers) bool) {
	state := item.documentState()
	native := item.editor
	if !own || native == nil {
		native = &editor.State{Buffer: editor.NewBuffer(item.draft), SoftWrap: state.wrap, FitContent: true, NoScrollbars: true, NoActiveLine: true, NoFolding: true, NoIndentGuides: true, Font: editor.Font{Family: "monospace", Size: kit.RowFont}, LineHeight: 1.6}
		native.Buffer.SetLanguage(editor.LanguageFor(path))
	} else if native.Buffer.String() != item.draft {
		native.Buffer.Set(item.draft)
	}
	native.ReadOnly = !ui.Untrack(writable)
	native.OnInput = func(ev editor.InputEvent) bool { return ev.Kind == editor.InputKeyDown && key(ev.Key, ev.Mods) }
	if own {
		pr.bindEditor(path, native)
	}
	type options struct {
		readOnly, wrap bool
		palette        *theme.Palette
	}
	ui.Watch(func() options { return options{!writable(), state.wrap, theme.Of(c)} }, func(o, previous options) {
		palette := *kit.CodeTheme(c, false)
		if !o.readOnly {
			palette.Cursor = o.palette.Caret
		}
		native.Theme = &palette
		native.ReadOnly, native.SoftWrap = o.readOnly, o.wrap
		if previous.palette != nil {
			native.Refresh()
		}
	})
	target := state.focusFor(own)
	element := editor.View(native).Key(path).Style(style.Width(style.Fill))
	kit.BindCodeFocus(c, element)
	*target = element
	ui.OnCleanup(func() {
		if *target == element {
			*target = ui.Element{}
			native.OnInput = nil
		}
	})
	// Do not feed edits back into Buffer.Set: that clears its undo stack.
	shown := item.draft
	ui.Watch(func() string { pr.updates.read(); return item.draft }, func(text, _ string) {
		if shown != text {
			shown = text
			if native.Buffer.String() != text {
				native.Buffer.Set(text)
			}
			if own {
				item.editorVersion = native.Buffer.Version()
			}
		}
	})
	if !own {
		return
	}
	ui.Watch(native.Version, func(version, _ uint64) {
		if version == item.editorVersion || !writable() {
			return
		}
		shown = native.Buffer.String()
		pr.FileChanged(path, shown)
	})
	type command struct {
		edit, pending, writable bool
		line                    int
	}
	ui.Watch(func() command { return command{state.pendingEdit, state.pending != nil, writable(), item.pendingLine} }, func(cmd, _ command) {
		if item.editor != native {
			return
		}
		if item.pendingLine > 0 {
			pr.bindEditor(path, native)
		}
		if pending := state.pending; pending != nil && (!cmd.edit || cmd.writable) {
			state.pending = nil
			state.pendingEdit = false
			pending(native)
			pr.Refresh()
		}
	})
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
	positionText := func() string {
		pr.updates.read()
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
		return i18n.T(c, "files_cursor_position", "line", line, "column", column)
	}
	language := ""
	if value := editor.LanguageFor(path); value != nil {
		language = value.Name
	}
	fileFooter(c, !stacked).Children(func() {
		if titled {
			ui.Spacer()
		} else {
			ui.Text(path).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true), style.Grow(1), style.Shrink(1)).ContextMenu(pr.editorPathMenu(c, path))
		}
		if state.saving {
			ui.Text(func() string { return i18n.T(c, "files_saving") }).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
		} else if state.changed {
			ui.Text(func() string { return i18n.T(c, "files_changed_on_disk") }).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
		} else if state.partial {
			ui.Text(func() string { return i18n.T(c, "files_content_partial") }).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
		}
		ui.Text(positionText).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
		ui.Text("UTF-8").Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
		if language != "" {
			ui.Text(language).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
		}
	})
}

func (pr *Project) editorPathMenu(c *ui.Context, path string) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		menu.Item(i18n.T(c, "files_copy_path")).OnClick(func() { c.WriteClipboard(path) })
		menu.Item(i18n.T(c, "files_open_system")).OnClick(func() { pr.ApplyFileAction(c, FileAction{Kind: "files_open_system", Paths: []string{path}}) })
	}
}
