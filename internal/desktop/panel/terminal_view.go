//go:build !sailry_no_terminal && !mygo1

package panel

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

const terminalEnabled = true

// TerminalView builds the shared terminal screen, with MyGo's find bar at its
// top right, ⌘F opening it while the focus is inside. The panel's tab
// strip closes the terminal and opens another. The preview starts no shell and shows the
// screen's placeholder: there is nothing to match. A live tab shows its Node
// terminal through TerminalActions.
func (s *State) TerminalView(c *ui.Context, id string) {
	p := theme.Of(c)
	x := s.termOf(id)
	col := ui.Column(c.Key("terminal")).Grow(1).MinHeight(0)
	if col.Shortcut(ui.Cmd, ui.KeyF) && !c.ShortcutRepeated() {
		x.find = true
	}
	if s.TerminalActions != nil && s.TerminalActions.Folder != nil {
		if folder, known := s.TerminalActions.Folder(id); known {
			x.cwd = folder
		}
	}
	col.Children(func() {
		ui.Column(c.Key("screen")).Grow(1).MinHeight(0).Children(func() {
			if s.TerminalActions != nil && s.TerminalActions.View != nil {
				s.TerminalActions.View(c, id)
			} else if s.Live {
				empty(c, icons.Terminal, "unavailable")
			} else if s.Data != nil && len(s.Data.Screen) > 0 {
				screen(c, s.Data.Screen)
			} else {
				placeholder(c, icons.Terminal, i18n.T(c, "workspace_terminal_preview"), p.Muted)
			}
			count := 0
			if s.TerminalActions != nil && s.TerminalActions.Search != nil {
				count, x.match = s.TerminalActions.Search(id, x.query, x.find, x.match)
			}
			w, _ := c.Size()
			bar := kit.Floating(c, ui.FindBar(c.Key("find-bar"), &x.find, &x.query, count, &x.match)).
				Absolute().Top(4).Right(8).Width(min(420, w-32)).Radius(p.Radius)
			if bar.OverlayShortcut(0, ui.KeyEscape) {
				x.find = false
			}
		})
	})
}

// screen draws a dataset's terminal screen: its lines in the terminal's
// face and the theme's semantic colors, the cursor after the last, which is
// the prompt. No shell runs behind it, so it takes no input.
func screen(c *ui.Context, lines viewmodel.Screen) {
	p := theme.Of(c)
	tones := map[viewmodel.ScreenTone]ui.Color{
		viewmodel.TonePlain: p.Foreground, viewmodel.ToneMuted: p.MutedForeground, viewmodel.ToneAccent: p.Info,
		viewmodel.ToneGood: p.Success, viewmodel.ToneBad: p.Danger, viewmodel.ToneNote: p.Warning,
	}
	ui.Scroll(c.Key("sample")).Grow(1).MinHeight(0).Background(p.Background).Children(func() {
		ui.Column(c).Padding(10, 12).Gap(2).FillWidth().Children(func() {
			for i, line := range lines {
				spans := make([]ui.Span, len(line))
				for j, span := range line {
					spans[j] = ui.Span{Text: span.Text, Font: "monospace", Size: kit.RowFont, Color: tones[span.Tone]}
				}
				if i < len(lines)-1 {
					ui.RichText(c, spans...)
					continue
				}
				ui.Row(c).Children(func() {
					ui.RichText(c, spans...)
					ui.Box(c).Width(8).Height(16).Background(p.Foreground)
				})
			}
		})
	})
}
