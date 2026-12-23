package settings

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// NativePage contributes a body to the standard settings page frame.
type NativePage struct {
	Section        Section
	Group          string
	Icon           *ui.SVG
	Order          uint16
	MaxWidth       float32
	HeadingActions func(*ui.Context, *State) // Trailing content in the standard page heading.
	Render         func(*ui.Context, *State)
	OpenEditor     func(*Model, string, string) bool
	// Dialogs renders the editors for this model and reports whether one is open.
	Dialogs func(*ui.Context, *Model) bool
	// EditorOpen observes independently mounted dialogs without rebuilding them.
	EditorOpen func(*Model) bool
	BindWindow func(host any) WindowBinding
}

// HeadingCount pairs a section total with its label in the page actions.
func HeadingCount(c *ui.Context, title string, n int) {
	count := strconv.Itoa(n)
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Label(title + " " + count).Children(func() {
		ui.Text(title).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
		kit.Tag(c, count)
	})
}

type PluginPage struct {
	Section     Section
	Label       string
	Icon        *ui.SVG
	Group       string
	Order       uint16
	ContentOnly bool
	Render      func(*ui.Context)
}

func (m *Model) packageTargetOffline() bool {
	if node := m.managedNodeID(); node != "" {
		return !slices.ContainsFunc(m.managedHosts(), func(host ProviderHost) bool {
			return host.Node == node && host.Connected
		})
	}
	return false
}

func (section Section) navigationOrder() uint16 {
	switch section {
	case General, Permissions:
		return 100
	case Plugins:
		return 160
	case Appearance:
		return 200
	case Backup, Conversation:
		return 300
	case Shortcuts:
		return 400
	case Experimental:
		// After every page of its group but About, which ends the navigation.
		return 65000
	case About:
		return 65535
	default:
		return 10000
	}
}

func settingsGroupNavigation(view *ui.Context, group string, core []Item, pages []PluginPage) []PluginPage {
	entries := make([]PluginPage, 0, len(core)+len(pages))
	for _, item := range core {
		entries = append(entries, PluginPage{
			Section: item.Section, Label: i18n.T(view, string(item.Section)), Icon: item.Icon,
			Order: item.Section.navigationOrder(),
		})
	}
	for _, page := range pages {
		if page.Group == group {
			entries = append(entries, page)
		}
	}
	slices.SortStableFunc(entries, func(first, second PluginPage) int { return cmp.Compare(first.Order, second.Order) })
	return entries
}

// SetNativePages replaces the native settings contributions.
func (state *State) SetNativePages(pages []NativePage) {
	defer state.Refresh()
	previous := state.HasSection(state.Section)
	state.nativePages = slices.Clone(pages)
	if editor := state.Floating; editor != nil && !state.HasNativePage(editor.Section) {
		state.CloseFloatingEditor()
	}
	if previous && !state.HasSection(state.Section) {
		state.Open(General)
	}
}

// NativePageState returns the window's state for a native page, creating it on first use.
func (state *State) NativePageState(section Section, create func() any) any {
	if value, ok := state.nativeState[section]; ok {
		return value
	}
	value := create()
	if state.nativeState == nil {
		state.nativeState = make(map[Section]any)
	}
	state.nativeState[section] = value
	return value
}

func (state *State) SetPluginPages(pages []PluginPage) {
	refs := make([]*PluginPage, len(pages))
	for i, page := range pages {
		refs[i] = &page
	}
	state.SetPluginPageRefs(refs)
}

// SetPluginPageRefs publishes immutable pages. The active page keeps its
// mounted controls while its owner publishes the same reference.
func (state *State) SetPluginPageRefs(pages []*PluginPage) {
	defer state.Refresh()
	previous := state.HasSection(state.Section)
	state.pluginPages = slices.Clone(pages)
	if previous && !state.HasSection(state.Section) {
		state.Open(Plugins)
	}
}

// PluginPages returns the plugin pages available in settings navigation and search.
func (state *State) PluginPages() []PluginPage {
	pages := make([]PluginPage, 0, len(state.pluginPages))
	for _, page := range state.pluginPages {
		if !page.ContentOnly {
			pages = append(pages, *page)
		}
	}
	return pages
}

// HasSection reports whether the section can be opened, including content-only plugin pages.
func (state *State) HasSection(section Section) bool {
	_, _, ok := state.lookupSection(section)
	return ok
}

func (state *State) HasNativePage(section Section) bool {
	page, _, _ := state.lookupSection(section)
	return page != nil
}

func (state *State) lookupSection(section Section) (*NativePage, *PluginPage, bool) {
	if section == "" {
		return nil, nil, false
	}
	if builtInSection(section) {
		return nil, nil, true
	}
	if i := slices.IndexFunc(state.nativePages, func(page NativePage) bool { return page.Section == section }); i >= 0 {
		return &state.nativePages[i], nil, true
	}
	if i := slices.IndexFunc(state.pluginPages, func(page *PluginPage) bool { return page.Section == section }); i >= 0 {
		return nil, state.pluginPages[i], true
	}
	return nil, nil, false
}

func (state *State) activePage() (Section, *NativePage, *PluginPage) {
	native, plugin, ok := state.lookupSection(state.Section)
	if !ok {
		return General, nil, nil
	}
	return state.Section, native, plugin
}

func builtInSection(section Section) bool {
	for _, group := range Groups {
		if slices.ContainsFunc(group.Items, func(item Item) bool { return item.Section == section }) {
			return true
		}
	}
	return false
}

// ContributedPages returns the localized navigation and search entries. Open and Page handle rendering.
func (state *State) ContributedPages(c *ui.Context) []PluginPage {
	pages := make([]PluginPage, 0, len(state.nativePages)+len(state.pluginPages))
	seen := make(map[Section]bool, cap(pages))
	add := func(page PluginPage) {
		if page.Section == "" || seen[page.Section] || builtInSection(page.Section) {
			return
		}
		seen[page.Section] = true
		if page.ContentOnly {
			return
		}
		for _, group := range Groups {
			if group.Title == page.Group {
				pages = append(pages, page)
				return
			}
		}
	}
	for _, page := range state.nativePages {
		add(PluginPage{
			Section: page.Section, Label: i18n.T(c, string(page.Section)), Icon: page.Icon,
			Group: page.Group, Order: page.Order,
		})
	}
	for _, page := range state.pluginPages {
		add(*page)
	}
	return pages
}

func settingsNavigation(view *ui.Context, state *State, page PluginPage, active func() Section) {
	palette := theme.Of(view)
	button := ui.ButtonBase().Key(string(page.Section)).Label(page.Label).Style(style.Height(32), style.PaddingX(8), style.Gap(8), style.Radius(palette.Radius), style.Justify(style.Start), style.Cursor(style.CursorPointer), style.TextColor(palette.SidebarForeground))
	selected := ui.NewMemo(func() bool { return active() == page.Section })
	button.AccessSelected(selected.Get).Style(style.Dynamic(func() style.Attr {
		on := selected.Get()
		return style.Of(style.Background(palette.SidebarItem(on, false)), style.Hover(style.Background(palette.SidebarItem(on, true))), style.When(on, style.TextColor(palette.SidebarAccentForeground)))
	}))
	button.Children(func() {
		ui.Icon(page.Icon).Style(style.FontSize(16))
		ui.Text(page.Label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
		if page.Section == About {
			ui.Show(func() bool { state.observe(); return state.Updater.Attention() }, func() {
				ui.Spacer()
				ui.Box().Key("update").Style(style.Size(6, 6), style.Radius(3), style.Background(palette.Danger), style.Shrink(0))
			})
		}
	}).OnClick(func() { state.Open(page.Section) })
}

// FloatingEditor owns a single dialog's Node projection and its binding.
type FloatingEditor struct {
	Section  Section
	Kind, ID string
	PageTarget
	PageBinding
}

func (s *State) OpenFloatingEditor(editor *FloatingEditor, kind, id string) bool {
	page, _, _ := s.lookupSection(editor.Section)
	if page == nil || page.OpenEditor == nil || page.Dialogs == nil || !page.OpenEditor(editor.Model, kind, id) {
		return false
	}
	editor.Kind, editor.ID = kind, id
	s.floatingEpoch++
	if s.Floating != editor {
		s.CloseFloatingEditor()
		s.Floating = editor
	}
	s.Refresh()
	return true
}

// CloseFloatingEditor retires the binding before disposing its draft.
func (s *State) CloseFloatingEditor() {
	editor := s.Floating
	s.Floating = nil
	if s.floating != nil {
		s.floating.Set(nil)
	}
	if editor != nil && editor.Close != nil {
		editor.Close()
	}
}

// FloatingDialogs draws the editor over the current page, including Settings.
func (s *State) FloatingDialogs(c *ui.Context) {
	if s.floating == nil {
		s.floating = ui.NewSignal(s.Floating)
	}
	type mount struct {
		editor          *FloatingEditor
		page            *NativePage
		epoch, revision uint64
		open            bool
	}
	key := ui.NewMemo(func() mount {
		editor := s.floating.Get()
		if editor == nil {
			return mount{}
		}
		rev := s.observe()
		page, _, _ := s.lookupSection(editor.Section)
		v := mount{editor: editor, page: page, epoch: s.floatingEpoch, open: editor.Current() && page != nil && page.Dialogs != nil}
		if v.open && page.EditorOpen != nil {
			v.open = page.EditorOpen(editor.Model)
		} else {
			v.revision = rev
		}
		return v
	})
	ui.Dynamic(func() {
		v := key.Get()
		if v.editor == nil || v.open && v.page.Dialogs(c, v.editor.Model) {
			return
		}
		c.Post(func() {
			if s.Floating == v.editor && s.floatingEpoch == v.epoch {
				s.CloseFloatingEditor()
			}
		})
	})
}

// OpenNativeEditor opens the registered settings page's editor on its current model.
func (s *State) OpenNativeEditor(section Section, kind, id string) bool {
	page, _, _ := s.lookupSection(section)
	return page != nil && s.Section == section && page.OpenEditor != nil && page.OpenEditor(s.Model, kind, id)
}
