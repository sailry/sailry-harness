package sidebar

import (
	"cmp"
	"regexp"
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

// Terminal is a running terminal in one of a project's worktrees. Status is
// what its program reports about itself (progress and command marks): Running
// while it works, Waiting while it asks for input, Idle otherwise.
type Terminal struct {
	ID, Title, Path string
	Created         uint64
	Updated         time.Time
	Status          preview.Status
}

type projectRow struct {
	conversation *preview.Conversation
	terminal     *Terminal
	title        string
}

func (row projectRow) entry() Entry {
	if cv := row.conversation; cv != nil {
		return Entry{Name: cv.Title, Updated: cv.Updated}
	}
	return Entry{Name: row.title, Updated: row.terminal.Updated}
}

func (s *State) projectRows(pr *preview.Project) []projectRow {
	var terminals []Terminal
	if !s.Archived && s.Actions != nil && s.Actions.Terminals != nil {
		terminals = s.Actions.Terminals(pr)
	}
	// The Node can also supply a manual session order. Merge terminals into
	// that sequence without moving one session past another.
	terminals = slices.Clone(terminals)
	slices.SortStableFunc(terminals, func(a, b Terminal) int { return cmp.Compare(b.Created, a.Created) })
	rows := make([]projectRow, 0, len(pr.Conversations)+len(terminals))
	appendTerminal := func(t *Terminal) {
		title := TerminalTitle(t.Title)
		if title == "" {
			title = s.terminalName
		}
		rows = append(rows, projectRow{terminal: t, title: title})
	}
	for _, cv := range pr.Conversations {
		if cv.Archived != s.Archived {
			continue
		}
		for len(terminals) > 0 && terminals[0].Created > uint64(cv.Created) {
			appendTerminal(&terminals[0])
			terminals = terminals[1:]
		}
		rows = append(rows, projectRow{conversation: cv})
	}
	for i := range terminals {
		appendTerminal(&terminals[i])
	}
	sortEntries(rows, s.sort(), projectRow.entry)
	return rows
}

// shellPrompt is the user@host: a shell's default window title leads with.
var shellPrompt = regexp.MustCompile(`^[^\s@:]+@[^\s:]+:\s*`)

// TerminalTitle is a terminal's title without its shell's user@host prefix.
func TerminalTitle(title string) string {
	return shellPrompt.ReplaceAllString(title, "")
}

func (s *State) openTerminal(id string) {
	if s.Actions != nil && s.Actions.OpenTerminal != nil {
		s.Actions.OpenTerminal(id)
	}
}
