//go:build mygo1

package transfers

import (
	"path"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// EntryTransferDialog keeps the owner's draft live. Notify after external
// changes; actions may edit the transfer in place, including closing it.
func EntryTransferDialog(c *ui.Context, state *ui.Signal[*EntryTransfer], actions EntryTransferActions) {
	open := ui.NewSignal(state.Peek().Open)
	ui.Watch(func() bool { return state.Get().Open }, func(on, _ bool) { open.Set(on) })
	ui.Watch(open.Get, func(on, was bool) {
		d := state.Peek()
		if !on && was && d.Open {
			d.Open = false
			if actions.Close != nil {
				actions.Close()
			}
			state.Notify()
		}
	})
	size := c.Size()
	kit.Dialog(c, open, func(panel ui.Element) {
		title := ui.NewMemo(func() string { return i18n.T(c, state.Get().titleKey()) })
		panel.Key("entry-transfer").Style(s.Width(func() float32 { return min(508, size.Get().Width-48) })).Label(title)
		ui.Dynamic(func() { kit.DialogHeader(c, title.Get()) })
		ui.Column().Key("body").Style(s.Gap(12)).Children(func() {
			text := s.FontSize(kit.RowFont)
			muted := s.Of(text, s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
			local := func() bool { return !state.Get().Upload }
			ui.Show(local, func() {
				ui.Column().Key("source").Style(s.Gap(4)).Children(func() {
					ui.Text(func() string { return i18n.T(c, "files_paste_source") }).Style(muted)
					ui.Text(func() string { return state.Get().SourceLabel }).Style(text)
				})
			}, func() {
				ui.Text(func() string { return state.Get().Destination }).Style(text, s.SingleLine(true))
			})
			ui.Text(func() string { return state.Get().SourcePath }).Style(muted)
			ui.Show(func() bool { return len(state.Get().Remaining) != 0 }, func() {
				ui.ScrollView().Key("remaining").Style(s.MaxHeight(128), s.Gap(4)).Children(func() {
					// Uploads from different directories can share a basename.
					remaining := ui.NewMemoFunc(func() []string { return slices.Clone(state.Get().Remaining) }, slices.Equal[[]string])
					ui.Dynamic(func() {
						for index, name := range remaining.Get() {
							ui.Text(name).Key(index).Style(muted)
						}
					})
				})
			})
			ui.Show(local, func() {
				label := func() string { return i18n.T(c, "files_paste_directory") }
				destination := ui.NewSignal(state.Peek().Destination)
				ui.Watch(func() string { return state.Get().Destination }, func(next, _ string) { destination.Set(next) })
				ui.Column().Key("destination").Style(s.Gap(4)).Children(func() {
					ui.Text(label).Style(muted)
					ui.Text(func() string {
						directory := path.Dir(destination.Get())
						if directory == "." {
							return i18n.T(c, "files_worktree_root")
						}
						return directory
					}).Style(text)
				})
				ui.TextInput(destination).OnChange(func() {
					state.Peek().Destination = destination.Peek()
					state.Notify()
				}).Element.Key("path").Label(label).Style(s.Width(s.Fill)).Disabled(func() bool {
					status := state.Get().Status
					return status != EntryReady && status != EntryFailed
				})
			})
			ui.Show(func() bool { d := state.Get(); return d.Move && d.Status == EntryReady }, func() {
				ui.Text(func() string { return i18n.T(c, "files_move_recycle") }).Style(muted)
			})
			ui.Show(func() bool {
				d := state.Get()
				return d.Status == EntryRunning || d.Upload && d.Status == EntryDone
			}, func() {
				ui.ProgressBar(func() float64 { _, v := state.Get().progress(); return v }).Key("progress").Style(s.Width(s.Fill), s.Height(4)).Label(title)
				ui.Show(func() bool { return state.Get().Status == EntryRunning }, func() {
					ui.Text(func() string { key, _ := state.Get().progress(); return i18n.T(c, key) }).Style(muted)
				})
			})
		})
		kit.DialogFooter(c, func() {
			closeLabel := ui.NewMemo(func() string { key, _ := state.Get().closeKey(); return i18n.T(c, key) })
			ui.Dynamic(func() {
				kit.Secondary(c, closeLabel.Get()).Key("close").Disabled(func() bool { return state.Get().Canceling }).OnClick(func() {
					if _, cancel := state.Peek().closeKey(); cancel {
						if actions.Cancel != nil {
							actions.Cancel()
							state.Notify()
						}
					} else {
						open.Set(false)
					}
				})
			})
			actionLabel := ui.NewMemo(func() string {
				d := state.Get()
				if !d.Actionable() {
					return ""
				}
				return i18n.T(c, d.actionKey())
			})
			ui.Dynamic(func() {
				if label := actionLabel.Get(); label != "" {
					kit.PrimaryBusy(c, label, false, false).Key("start").OnClick(func() {
						state.Peek().activate(actions)
						state.Notify()
					})
				}
			})
		})
	})
}
