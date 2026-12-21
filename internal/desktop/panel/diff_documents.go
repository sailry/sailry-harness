package panel

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// GitDocumentFile retains source flags beside the existing native diff model.
type GitDocumentFile struct {
	viewmodel.FileChange
	Binary, Truncated bool
	// Size is the length in bytes of a binary file.
	Size uint64
}

type gitDocument struct {
	title, message, text string
	textOnly, combined   bool
	truncated            bool
	files                []GitDocumentFile
	expanded             map[string]bool
}

func cloneGitDocumentFiles(files []GitDocumentFile) []GitDocumentFile {
	files = slices.Clone(files)
	for i := range files {
		files[i].Hunks = slices.Clone(files[i].Hunks)
		for h := range files[i].Hunks {
			files[i].Hunks[h].Lines = slices.Clone(files[i].Hunks[h].Lines)
		}
	}
	return files
}

// SetGitCommit stores a captured commit in the Git component, independently of
// mutable worktree changes. The returned ID belongs to the existing Git tabs.
func (pr *Project) SetGitCommit(id, title, message string, files []GitDocumentFile, truncated bool) string {
	key := ":commit/" + id
	document := &gitDocument{title: title, message: message, combined: true, files: cloneGitDocumentFiles(files), truncated: truncated}
	pr.setGitDocument(key, document)
	return key
}

// SetGitDiff stores the captured stash patch without mutable hunk actions.
func (pr *Project) SetGitDiff(id, title string, file GitDocumentFile) string {
	key := ":stash/" + id
	pr.setGitDocument(key, &gitDocument{title: title, files: cloneGitDocumentFiles([]GitDocumentFile{file})})
	return key
}

// SetGitText keeps command output literal in a read-only native code view.
func (pr *Project) SetGitText(id, title, text string) string {
	key := ":git/" + id
	pr.setGitDocument(key, &gitDocument{title: title, text: text, textOnly: true})
	return key
}

func (pr *Project) setGitDocument(id string, document *gitDocument) {
	defer pr.Refresh()
	if pr.Git.documents == nil {
		pr.Git.documents = map[string]*gitDocument{}
	}
	document.expanded = map[string]bool{}
	if previous := pr.Git.documents[id]; previous != nil {
		document.expanded = previous.expanded
	}
	pr.Git.documents[id] = document
	// A document made here cannot be read again: its tab is kept, not
	// passing for the next diff to replace.
	pr.Git.Show(id)
	pr.keep(Changes, id)
}

func (pr *Project) gitDocumentKnown(id string) bool { return pr.Git.documents[id] != nil }

func (pr *Project) gitDocumentLabel(id, fallback string) string {
	if document := pr.Git.documents[id]; document != nil {
		return document.title
	}
	return fallback
}

func gitDocumentFile(c *ui.Context, box ui.Element, file GitDocumentFile, fit, narrow bool) {
	if file.Binary {
		box.Children(func() {
			ui.Text(binaryDiff(c, file.Size)).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
		})
		return
	}
	old, next := gitDiffTexts(box, file.FileChange)
	kit.Diff(c, box, old, next, kit.DiffOptions{Language: editor.LanguageFor(file.Path), Fit: fit, SplitWhen: func() bool { return diffSplit(c, narrow) }})
}

// Projections replace hunks as a unit. Keep their joined editor input with the
// mounted diff, not with the project or a path that may never be opened again.
func gitDiffTexts(_ ui.Element, file viewmodel.FileChange) (string, string) {
	return file.Texts()
}

// GitFileList aligns working changes and committed files with the footer.
// In a stacked preview, size to the file rows until the half-height cap.
func GitFileList(c *ui.Context, id string) ui.Element {
	layout := documentLayoutOf(c)
	files := ui.ScrollView().Key(id).Style(style.Shrink(1), style.MinHeight(0), style.Padding(8, layout.inset), style.Gap(8))
	if layout.preview {
		layout.fitFiles = true
		return files
	}
	return files.Style(style.Grow(1))
}

func (pr *Project) gitDocument(c *ui.Context, id string, narrow bool) bool {
	document := pr.Git.documents[id]
	if document == nil {
		return false
	}
	if document.textOnly {
		ui.ScrollView().Key(id).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			kit.Code(c, ui.Column().Key("output").Style(style.Width(style.Fill)), document.text, kit.CodeOptions{})
		})
		return true
	}
	muted := func() style.Color { return theme.Of(c).MutedForeground }
	border := func() style.Color { return theme.Of(c).WorkspaceBorder() }
	added, removed := 0, 0
	for _, file := range document.files {
		added, removed = added+file.Added, removed+file.Removed
	}
	columns := kit.MeasureChangeColumns(c, added, removed)
	// The footer's layout choice goes with a diff: a document without
	// files, or of one binary file, shows none.
	diffs := false
	for _, file := range document.files {
		diffs = diffs || !file.Binary
	}
	if len(document.files) == 0 {
		kit.Result(c, kit.ResultProps{Icon: icons.Network, Title: i18n.T(c, "git_diff_empty")}).Style(style.Grow(1), style.Justify(style.Center))
	} else if !document.combined {
		gitDocumentFile(c, ui.Column().Key(id).Style(style.Grow(1), style.MinHeight(0)), document.files[0], false, narrow)
		if document.files[0].Truncated && !document.files[0].Binary {
			ui.Text(i18n.T(c, "git_diff_partial")).Style(style.FontSize(kit.RowFont), style.Padding(8, 12), style.TextColor(muted))
		}
	} else {
		GitFileList(c, id).Children(func() {
			for _, file := range document.files {
				open := ui.NewSignal(document.expanded[file.Path])
				ui.Column().Key(file.Path).Style(style.Shrink(0), style.Radius(func() float32 { return theme.Of(c).Radius }), style.BorderWidth(1), style.BorderColor(border)).Style(style.Overflow(style.Clip)).Children(func() {
					head := ui.ButtonBase().Key("heading").Label(file.Path).Style(style.Height(32), style.PaddingX(8), style.Gap(8), style.Cursor(style.CursorPointer)).Expanded(open)
					head.Style(style.Dynamic(func() style.Attr { return style.Hover(style.Background(theme.Of(c).Hover)) }))
					head.Children(func() {
						ui.DynamicOn(open.Get, func(shown bool) {
							arrow := icons.ChevronRight
							if shown {
								arrow = icons.ChevronDown
							}
							ui.Icon(arrow).Style(style.FontSize(12), style.Shrink(0), style.TextColor(muted))
						})
						ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
							ui.Text(baseName(file.Path)).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
							if directory := parentDir(file.Path); directory != "" {
								ui.Text(directory).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(muted))
							}
						})
						columns.Draw(c, file.Added, file.Removed)
					}).OnClick(func() { document.expanded[file.Path] = !open.Peek(); open.Set(document.expanded[file.Path]) })
					ui.Show(open, func() {
						gitDocumentFile(c, ui.Column().Key("diff").Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(border)), file, true, narrow)
						if file.Truncated && !file.Binary {
							ui.Text(i18n.T(c, "git_diff_partial")).Style(style.FontSize(kit.RowFont), style.Padding(8, 12), style.TextColor(muted))
						}
					})
				})
			}
			if document.truncated {
				ui.Text(i18n.T(c, "git_diff_partial")).Style(style.FontSize(kit.RowFont), style.Padding(8, 12), style.TextColor(muted))
			}
		})
	}
	if diffs {
		diffStatus(c, document.title, narrow, func() { columns.Draw(c, added, removed) })
	} else {
		status(c, document.title, func() { columns.Draw(c, added, removed) })
	}
	return true
}

const allChanges = ":changes"
