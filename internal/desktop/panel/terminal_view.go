//go:build !sailry_no_terminal

package panel

import (
	"github.com/egoist/mygo/style"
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
	x := s.termOf(id)
	col := ui.Column().Key("terminal").Style(style.Grow(1), style.MinHeight(0))
	finding, query, match := ui.NewSignal(x.find), ui.NewSignal(x.query), ui.NewSignal(x.match)
	col.OnShortcut(ui.Cmd, ui.KeyF, func() { finding.Set(true) })
	ui.WatchFunc(func() bool { s.updates.read(); return x.find }, func(open, _ bool) { finding.Set(open) }, nil)
	if s.TerminalActions != nil && s.TerminalActions.Folder != nil {
		if folder, known := s.TerminalActions.Folder(id); known {
			x.cwd = folder
		}
	}
	col.Children(func() {
		ui.Column().Key("screen").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			if s.TerminalActions != nil && s.TerminalActions.View != nil {
				s.TerminalActions.View(c, id)
			} else if s.Live {
				empty(c, icons.Terminal, "unavailable")
			} else if s.Data != nil && len(s.Data.Screen) > 0 {
				ui.Dynamic(func() { screen(c, s.Data.Screen) })
			} else {
				placeholder(c, icons.Terminal, i18n.T(c, "workspace_terminal_preview"), func() style.Color { return theme.Of(c).Muted })
			}
			count := ui.NewSignal(0)
			type search struct {
				open  bool
				query string
				index int
			}
			ui.WatchFunc(func() search {
				s.updates.read()
				return search{finding.Get(), query.Get(), match.Get()}
			}, func(next, _ search) {
				x.find, x.query, x.match = next.open, next.query, next.index
				if a := s.TerminalActions; a != nil && a.Search != nil {
					n, i := a.Search(id, x.query, x.find, x.match)
					count.Set(n)
					match.Set(i)
				}
			}, nil)
			ui.Show(finding, func() {
				kit.Floating(c, ui.Column().Key("find-bar")).Style(style.Position(style.Absolute), style.Top(4), style.Right(8), style.Width(func() float32 { return min(420, c.Size().Get().Width-32) }), style.Radius(func() float32 { return theme.Of(c).Radius })).Children(func() { ui.FindBar(finding, query, count.Get, match) })
			})
		})
	})
}

// screen draws a dataset's terminal screen: its lines in the terminal's
// face and the theme's semantic colors, the cursor after the last, which is
// the prompt. No shell runs behind it, so it takes no input.
func screen(c *ui.Context, lines viewmodel.Screen) {
	p := theme.Of(c)
	tones := map[viewmodel.ScreenTone]style.Color{
		viewmodel.TonePlain: p.Foreground, viewmodel.ToneMuted: p.MutedForeground, viewmodel.ToneAccent: p.Info,
		viewmodel.ToneGood: p.Success, viewmodel.ToneBad: p.Danger, viewmodel.ToneNote: p.Warning,
	}
	ui.ScrollView().Key("sample").Style(style.Grow(1), style.MinHeight(0), style.Background(p.Background)).Children(func() {
		ui.Column().Style(style.Padding(10, 12), style.Gap(2), style.Width(style.Fill)).Children(func() {
			for i, line := range lines {
				spans := make([]ui.Span, len(line))
				for j, span := range line {
					spans[j] = ui.Span{Text: span.Text, Style: style.Of(style.Font("monospace"), style.FontSize(kit.RowFont), style.TextColor(tones[span.Tone]))}
				}
				if i < len(lines)-1 {
					ui.Spans(spans)
					continue
				}
				ui.Row().Children(func() {
					ui.Spans(spans)
					ui.Box().Style(style.Width(8), style.Height(16), style.Background(p.Foreground))
				})
			}
		})
	})
}
