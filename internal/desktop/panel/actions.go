package panel

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Actions connects existing workspace controls to the live controller. Preview
// leaves it nil and retains its isolated notice behavior.
type Actions struct {
	PasteReady       func() bool
	ReadFile         func(string)
	OpenFile         func(string) bool
	OpenManagedFile  func(string, int)
	ReadNotebook     func(string, uint64)
	SaveFile         func(*ui.Context, string, string)
	File             func(*ui.Context, FileAction)
	Git              func(*ui.Context, GitAction)
	ReadDiff         func(string, string)
	ReadCommit       func(string)
	GitHistory       func() // reads the commits after the ones listed
	ReadDocument     func(string)
	DocumentMarkdown func(path string) *markdown.Options
	Hunk             func(*ui.Context, string, int, string)
	Restore          func(*ui.Context, string)
	Refresh          func()
	Search           func(SearchQuery, func(SearchResult))
	CancelSearch     func()
	OpenFileAt       func(string, int)
	Upload           func(string)
	Pending          func() []PendingOperation
	PendingGit       func() []PendingOperation
	// Loading reports whether the session's checkpoints (History) or
	// documents (Documents) are being read.
	Loading func(Kind) bool
	GitBusy func() bool // a Git action is under way
}
type SearchQuery struct {
	Query, Filter        string
	CaseSensitive, Regex bool
}
type SearchMatch struct {
	Path, Text string
	Line       int
}
type SearchResult struct {
	Matches         []SearchMatch
	Partial, Failed bool
}
type PendingOperation struct {
	Label string
	Run   func(*ui.Context)
}

// FileDrag carries a workspace-relative entry, not a local OS path. A drop
// target must match the source Node and worktree before using the path.
type FileDrag struct {
	Source    *Project
	Path      string
	Directory bool
}

type FileAction struct {
	Kind                               string
	Paths                              []string
	Directory, Destination, Name, Text string
}
type GitAction struct {
	Kind, Target, Secondary, Message, Remote, Scope string
	Paths                                           []string
	Amend, Signoff, SkipHooks, Rebase, Force        bool
	After                                           string
}
type Choice struct {
	Label, Detail string
	Run           func(*ui.Context)
}

func NewLiveProject(id string, data *viewmodel.Workspace, actions *Actions) *Project {
	return &Project{ID: id, Data: data, Actions: actions, Files: FileView{items: map[string]*fileItem{}, side: sideWidth}, Git: GitView{side: sideWidth, scope: "all"}}
}
func (pr *Project) ApplyFileAction(c *ui.Context, action FileAction) {
	if pr.Actions != nil && pr.Actions.File != nil {
		action.Paths = append([]string(nil), action.Paths...)
		pr.Actions.File(c, action)
	}
}
func (pr *Project) readFile(path string) {
	if pr.Actions != nil && pr.Actions.ReadFile != nil {
		pr.Actions.ReadFile(path)
	}
}
func (pr *Project) readDiff(path, scope string) {
	if pr.Actions != nil && pr.Actions.ReadDiff != nil {
		pr.Actions.ReadDiff(path, scope)
	}
}

// Reuse the loaded or saved bytes. Only join an edited draft when a caller
// needs the trailing line endings, not on every preview frame or keystroke.
func (item *fileItem) draftText() string {
	if item.suffix == "" {
		return item.draft
	}
	if item.joinedDraft == "" {
		item.joinedDraft = item.draft + item.suffix
	}
	return item.joinedDraft
}

func (item *fileItem) draftMatches(text string) bool {
	n := len(item.draft)
	return len(text) == n+len(item.suffix) && text[:n] == item.draft && text[n:] == item.suffix
}

func (pr *Project) SetFile(path, text string) {
	defer pr.updates.notify()
	item := pr.Files.item(path)
	if !item.loaded || !item.dirty {
		item.base, item.joinedDraft = text, text
		item.draft = strings.TrimRight(text, "\r\n")
		item.suffix = text[len(item.draft):]
		item.loaded = true
		item.dirty = false
	}
	if file := findFile(pr.Data.Files, path); file != nil {
		file.Text = text
	}
}
func (pr *Project) SavedFile(path, text string) {
	defer pr.updates.notify()
	item := pr.Files.item(path)
	if !item.draftMatches(text) {
		item.base = text
		item.dirty = true
		return
	}
	item.dirty = false
	item.base, item.joinedDraft = text, text
	// Keep the editor's split, but stop pinning the previous file via its suffix.
	item.draft, item.suffix = text[:len(item.draft)], text[len(item.draft):]
	item.loaded = true
	if file := findFile(pr.Data.Files, path); file != nil {
		file.Text = text
	}
	if item.editor != nil {
		item.editor.Buffer.MarkSaved()
	}
}
func (pr *Project) SetFileWritable(path string, writable bool) {
	defer pr.updates.notify()
	pr.Files.item(path).writable = writable
}

// FileLoaded tells that the file's view holds content: a view made again
// after its tab closed does not yet.
func (pr *Project) FileLoaded(path string) bool { return pr.Files.item(path).loaded }
func (pr *Project) FileDraft(path string) (string, bool) {
	item := pr.Files.items[path]
	if item == nil {
		return "", false
	}
	pr.syncDocument(path, item)
	return item.draftText(), item.dirty
}
func (pr *Project) FileOpen(path string) { pr.Files.Show(path); pr.readFile(path) }
func (pr *Project) DiffOpen(path, scope string) {
	pr.Git.Show(path)
	pr.Git.scope = scope
	pr.readDiff(path, scope)
}
func (pr *Project) FileChanged(path, text string) {
	defer pr.updates.notify()
	if pr.documentsLocked() {
		return
	}
	item := pr.Files.item(path)
	item.draft = text
	item.joinedDraft = ""
	item.dirty = !item.draftMatches(item.base)
	if !item.dirty {
		item.joinedDraft = item.base
	}
	if item.editor != nil {
		item.editorVersion = item.editor.Buffer.Version()
	}
}
func (pr *Project) FileOpenAt(path string, line int) {
	defer pr.updates.notify()
	pr.FileOpen(path)
	item := pr.Files.item(path)
	item.pendingLine = max(1, line)
	item.source = 1
}
func (pr *Project) bindEditor(path string, state *editor.State) {
	item := pr.Files.item(path)
	item.editor = state
	item.editorVersion = state.Buffer.Version()
	if item.loaded && item.pendingLine > 0 {
		line := item.pendingLine - 1
		state.GoTo(editor.Pos{Line: line})
		revealLine(&item.text, float32(state.LineTop(line)))
		item.pendingLine = 0
	}
}
