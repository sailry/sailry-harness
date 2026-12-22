package panel

import (
	"fmt"
	"github.com/egoist/mygo/style"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type editorFormat struct {
	block                            string
	bold, italic, strike, code, link bool
}
type editorControl struct {
	action, label            string
	icon                     *ui.SVG
	selected, disabled, menu bool
}

func currentEditorFormat(item *fileItem) editorFormat {
	state := item.documentState()
	format := editorFormat{block: "paragraph"}
	if item.source == 0 && state.richSafe && state.rich != nil {
		value := state.rich.Formatting()
		format.bold, format.italic, format.strike, format.code, format.link = value.Bold == richtext.FormatOn, value.Italic == richtext.FormatOn, value.Strikethrough == richtext.FormatOn, value.Code == richtext.FormatOn, value.Link != ""
		paragraph := value.Paragraph
		switch {
		case value.ParagraphsMixed:
			format.block = ""
		case paragraph.CodeBlock:
			format.block = "code"
		case paragraph.Heading > 0:
			format.block = fmt.Sprintf("heading%d", paragraph.Heading)
		case paragraph.List == richtext.Bullets:
			format.block = "bullet"
		case paragraph.List == richtext.Numbers:
			format.block = "ordered"
		case paragraph.List == richtext.Tasks:
			format.block = "task"
		case paragraph.Quote:
			format.block = "quote"
		}
		return format
	}
	if item.editor == nil {
		return format
	}
	source := item.editor.Buffer.String()
	selection := item.editor.Selection()
	start, end := selection.Start(), selection.End()
	selected := source[start:end]
	marked := func(mark string) bool {
		return len(selected) >= 2*len(mark) && strings.HasPrefix(selected, mark) && strings.HasSuffix(selected, mark) || start >= len(mark) && end+len(mark) <= len(source) && source[start-len(mark):start] == mark && source[end:end+len(mark)] == mark
	}
	format.bold = marked("**") || marked("__")
	format.italic = marked("*") && !marked("**") || marked("***") || marked("_") && !marked("__") || marked("___")
	format.strike, format.code = marked("~~"), marked("`")
	line := source[strings.LastIndexByte(source[:start], '\n')+1:]
	line = strings.SplitN(line, "\n", 2)[0]
	for level := 1; level <= 6; level++ {
		if strings.HasPrefix(line, strings.Repeat("#", level)+" ") {
			format.block = fmt.Sprintf("heading%d", level)
			return format
		}
	}
	switch {
	case strings.HasPrefix(line, "- [ ") || strings.HasPrefix(line, "- [x") || strings.HasPrefix(line, "- [X"):
		format.block = "task"
	case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ "):
		format.block = "bullet"
	case strings.HasPrefix(line, "> [!"):
		format.block = "callout"
	case strings.HasPrefix(line, "> "):
		format.block = "quote"
	case strings.HasPrefix(line, "1. "):
		format.block = "ordered"
	}
	return format
}
func editorBlockLabel(c *ui.Context, block string) string {
	if block == "" {
		return i18n.T(c, "files_block")
	}
	if level, ok := strings.CutPrefix(block, "heading"); ok {
		return i18n.T(c, "files_block_heading", "level", level)
	}
	return i18n.T(c, "files_block_"+block)
}

// fitEditorControls mirrors the source's whole-control overflow calculation.
func fitEditorControls(groups [][]editorControl, room float32) ([][]editorControl, [][]editorControl) {
	type entry struct {
		control editorControl
		group   int
		width   float32
	}
	entries := []entry{}
	var used float32
	for group, controls := range groups {
		for index, control := range controls {
			width := float32(32)
			if index == 0 {
				width += 10
			}
			entries = append(entries, entry{control, group, width})
			used += width
		}
	}
	count := len(entries)
	if room >= 0 && used > room {
		used += 32
		for count > 0 && used > room {
			count--
			used -= entries[count].width
		}
	}
	split := func(items []entry) [][]editorControl {
		result := [][]editorControl{}
		previous := -1
		for _, item := range items {
			if item.group != previous {
				result = append(result, nil)
				previous = item.group
			}
			last := len(result) - 1
			result[last] = append(result[last], item.control)
		}
		return result
	}
	return split(entries[:count]), split(entries[count:])
}
func (pr *Project) editorToolbar(c *ui.Context, path string, markdown, notebook, stacked bool) func() bool {
	item := pr.Files.item(path)
	state := item.documentState()
	bar := ui.Row().Key("toolbar").Style(style.Height(barHeight), style.Shrink(0), style.Margin(0, 8), style.Gap(4))
	if stacked {
		bar.Style(style.Height(44), style.MarginEnd(40))
	} else {
		bar.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(func() style.Color { return theme.Of(c).WorkspaceBorder() }))
	}
	size := bar.Size()
	type controls struct {
		room                                   float32
		format                                 editorFormat
		mode                                   int
		locale                                 string
		modes                                  [2]string
		compact, hideHistory, titled           bool
		undo, redo, dirty, saving, wrap, write bool
	}
	// The toolbar and footer share one decision about where to show the path.
	projected := ui.NewMemo(func() controls {
		pr.updates.read()
		info := controls{mode: item.source, locale: c.Locale(), dirty: item.dirty, saving: state.saving, wrap: state.wrap, write: pr.fileWritable(item)}
		if markdown {
			info.format = currentEditorFormat(item)
		}
		if markdown && item.source == 0 && state.richSafe && state.rich != nil {
			info.undo, info.redo = state.rich.CanUndo(), state.rich.CanRedo()
		} else if item.editor != nil {
			item.editor.Version()
			info.undo, info.redo = item.editor.Buffer.CanUndo(), item.editor.Buffer.CanRedo()
		}
		width := size.Get().Width
		preview := notebook && info.mode == 0
		const historyWidth, formatWidth, titleWidth = 10 + 2*32, 10 + 132 + 32, 94
		reserved := float32(8 + 32)
		if !preview {
			reserved += historyWidth
		}
		if markdown {
			reserved += formatWidth
		}
		if markdown || notebook {
			label := "content_document"
			if notebook {
				label = "content_preview"
			}
			info.modes = [2]string{i18n.T(c, label), i18n.T(c, "content_source")}
			reserved += 16 + kit.SegmentedWidth(c, info.modes[:], kit.SegmentedProps{})
		}
		room := width - reserved
		info.compact = markdown && room < 32 && (stacked || width > 0)
		if info.compact {
			room += formatWidth
		}
		info.hideHistory = (stacked || info.compact) && room < 32 && !preview
		if info.hideHistory {
			room += historyWidth
		}
		if stacked || info.compact {
			room = max(0, room)
		} else if width <= 0 {
			room = -1
		}
		// Keep space for overflow. On tighter toolbars the path stays in the footer.
		info.titled = stacked && room >= titleWidth+32
		if info.titled {
			room -= titleWidth
		}
		info.room = room
		return info
	})
	// Width changes matter only when they move commands into overflow.
	// The current paragraph name has its own binding on the block menu.
	type toolbar struct {
		info            controls
		history         []editorControl
		visible, hidden [][]editorControl
	}
	layout := ui.NewMemoFunc(func() toolbar {
		info := projected.Get()
		// Only a Markdown file's controls show the format at the caret; reading it
		// from a source editor copies the whole buffer.
		format := info.format
		preview := notebook && info.mode == 0
		control := func(action, label string, icon *ui.SVG, selected bool) editorControl {
			return editorControl{action: action, label: label, icon: icon, selected: selected, disabled: !info.write}
		}
		find := control("find", "files_find", icons.Search, false)
		find.disabled = false
		wrap := control("wrap", "files_wrap", icons.EditorWrap, info.wrap)
		wrap.disabled = false
		groups := [][]editorControl{{find, control("replace", "files_replace", icons.Replace, false)}, {wrap}}
		if preview {
			groups = [][]editorControl{{find}}
		} else if markdown {
			insert := control("insert", "files_insert", icons.Plus, false)
			insert.menu = true
			groups = [][]editorControl{
				{control("italic", "files_italic", icons.EditorItalic, format.italic), control("strike", "files_strike", icons.EditorStrike, format.strike), control("inline_code", "files_inline_code", icons.Code, format.code), control("link", "files_link", icons.EditorLink, format.link)},
				{control("block:bullet", "files_block_bullet", icons.EditorBullet, format.block == "bullet"), control("block:ordered", "files_block_ordered", icons.EditorOrdered, format.block == "ordered"), control("block:task", "files_block_task", icons.EditorTask, format.block == "task"), control("block:quote", "files_block_quote", icons.Quote, format.block == "quote"), control("insert:table", "files_insert_table", icons.EditorTable, false), insert},
				{find},
			}
			// Find and soft wrap are one group at the bar's end.
			if info.mode == 1 {
				groups[2] = append(groups[2], wrap)
			}
		}

		var history []editorControl
		if !preview {
			undo, redo := info.undo, info.redo
			history = []editorControl{control("undo", "files_undo", icons.Undo, false), control("redo", "files_redo", icons.Redo, false)}
			history[0].disabled = history[0].disabled || !undo
			history[1].disabled = history[1].disabled || !redo
		}
		if info.compact {
			// Keep the view switch and close button reachable on narrow cards.
			groups[0] = append([]editorControl{control("bold", "files_bold", icons.EditorBold, format.bold)}, groups[0]...)
		}
		if info.hideHistory {
			groups = append([][]editorControl{history}, groups...)
			history = nil
		}
		visible, hidden := fitEditorControls(groups, info.room)
		info.room, info.format.block = 0, ""
		return toolbar{info, history, visible, hidden}
	}, func(a, b toolbar) bool {
		equal := slices.Equal[[]editorControl]
		return a.info == b.info && equal(a.history, b.history) && slices.EqualFunc(a.visible, b.visible, equal) && slices.EqualFunc(a.hidden, b.hidden, equal)
	})
	bar.Children(func() {
		ui.Dynamic(func() {
			current := layout.Get()
			info, history, visible, hidden := current.info, current.history, current.visible, current.hidden
			compact, titled := info.compact, info.titled

			blockMenu := func(menu *kit.Menu) {
				for _, block := range []string{"paragraph", "heading1", "heading2", "heading3", "heading4", "heading5", "heading6", "code", "callout"} {
					if block == "code" {
						menu.Separator()
					}
					choice := menu.Item(editorBlockLabel(c, block)).Shortcut(editorShortcut("block:" + block)).Checked(projected.Peek().format.block == block).Disabled(!pr.fileWritable(item))
					if choice.Chosen() {
						pr.runEditorAction(c, path, "block:"+block)
					}
				}
			}
			if titled {
				title := ui.Row().Key("filename").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.PaddingStart(6), style.Gap(7), style.Align(style.Center)).ContextMenu(pr.editorPathMenu(c, path))
				kit.Tooltip(c, title, path)
				title.Children(func() {
					ui.Icon(icons.File).Style(style.FontSize(kit.IconFont), style.TextColor(func() style.Color { return theme.Of(c).Primary }), style.Shrink(0))
					ui.Text(filepath.Base(path)).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
				})
			}
			kit.IconButtonHint(c, icons.Save, i18n.T(c, "files_save"), editorShortcut("save"), 28, false).KeepFocus().Disabled(!info.write || !info.dirty || info.saving).OnClick(func() { pr.saveEditor(c, path) })
			if len(history) > 0 {
				separator(c)
				for _, cmd := range history {
					pr.editorControl(c, path, cmd)
				}
			}
			if markdown && !compact {
				separator(c)
				kit.MenuButton(c, "file-block-menu", func(button ui.Element) {
					kit.GhostLook(c, button, false).Style(style.Direction(style.Horizontal), style.Height(28), style.MinWidth(100), style.Gap(4), style.PaddingX(8)).Disabled(!info.write).Children(func() {
						ui.Text(func() string { return editorBlockLabel(c, projected.Get().format.block) }).Style(style.FontSize(kit.CaptionFont))
						ui.Icon(icons.ChevronDown).Style(style.FontSize(12))
					})
				}, blockMenu)
				pr.editorControl(c, path, editorControl{action: "bold", label: "files_bold", icon: icons.EditorBold, selected: info.format.bold, disabled: !info.write})
			}
			// A Markdown file's find group stands at the bar's end, after the one
			// spacer, with no divider before it.
			spaced := titled
			for gi, group := range visible {
				switch {
				case markdown && gi == 2 && !spaced:
					ui.Spacer()
					spaced = true
				case !markdown || gi > 0:
					separator(c)
				}
				for _, item := range group {
					pr.editorControl(c, path, item)
				}
			}
			if !spaced {
				ui.Spacer()
			}
			if compact || len(hidden) > 0 {
				kit.MenuButton(c, "file-more-menu", func(button ui.Element) {
					kit.IconLook(c, button, icons.EllipsisVertical, i18n.T(c, "files_more"), "", 28, false)
				}, func(menu *kit.Menu) {
					if compact {
						menu.Submenu(editorBlockLabel(c, projected.Peek().format.block), blockMenu).Disabled(!pr.fileWritable(item))
					}
					for gi, group := range hidden {
						if gi > 0 {
							menu.Separator()
						}
						for _, item := range group {
							if item.menu {
								menu.Submenu(i18n.T(c, item.label), func(sub *kit.Menu) { pr.editorInsertMenu(c, path, sub, item.disabled) }).Disabled(item.disabled)
							} else if menu.Item(i18n.T(c, item.label)).Icon(item.icon).Shortcut(editorShortcut(item.action)).Checked(item.selected).Disabled(item.disabled).Chosen() {
								pr.runEditorAction(c, path, item.action)
							}
						}
					}
				})
			}
			if markdown || notebook {
				separator(c)
				mode := ui.NewSignal(info.mode)
				kit.Segmented(c, "view", mode, info.modes[:], kit.SegmentedProps{})
				ui.Watch(mode.Get, func(v, _ int) {
					if item.source != v {
						pr.syncDocument(path, item)
						item.source = v
						pr.Refresh()
					}
				})
			}
		})
	})
	return func() bool { return projected.Get().titled }
}
func (pr *Project) editorControl(c *ui.Context, path string, item editorControl) {
	if item.menu {
		kit.MenuButton(c, "file-insert-menu", func(button ui.Element) {
			kit.IconLook(c, button, item.icon, i18n.T(c, item.label), "", 28, false)
			button.Disabled(item.disabled)
		}, func(menu *kit.Menu) { pr.editorInsertMenu(c, path, menu, item.disabled) })
		return
	}
	kit.IconButtonHint(c, item.icon, i18n.T(c, item.label), editorShortcut(item.action), 28, item.selected).KeepFocus().Disabled(item.disabled).OnClick(func() { pr.runEditorAction(c, path, item.action) })
}
func editorShortcut(action string) string {
	primary, shift, alt := "Ctrl+", "Shift+", "Alt+"
	if runtime.GOOS == "darwin" {
		primary, shift, alt = "⌘", "⇧", "⌥"
	}
	key := map[string]string{"save": "S", "undo": "Z", "redo": shift + "Z", "bold": "B", "italic": "I", "strike": shift + "X", "inline_code": "E", "link": "K", "find": "F", "block:paragraph": alt + "0"}[action]
	if level, ok := strings.CutPrefix(action, "block:heading"); ok {
		key = alt + level
	}
	if key == "" {
		return ""
	}
	return primary + key
}
func (pr *Project) editorInsertMenu(c *ui.Context, path string, menu *kit.Menu, disabled bool) {
	for _, kind := range []struct {
		name string
		icon *ui.SVG
	}{{"image", icons.Image}, {"rule", icons.EditorRule}, {"code", icons.EditorCode}, {"mermaid", icons.EditorMermaid}, {"math", icons.EditorMath}, {"chart", icons.EditorChart}, {"html", icons.FileCode}} {
		if kind.name == "mermaid" || kind.name == "html" {
			menu.Separator()
		}
		if menu.Item(i18n.T(c, "files_insert_"+kind.name)).Icon(kind.icon).Disabled(disabled).Chosen() {
			pr.runEditorAction(c, path, "insert:"+kind.name)
		}
	}
}
