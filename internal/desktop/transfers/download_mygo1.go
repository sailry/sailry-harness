//go:build mygo1

package transfers

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// DownloadDialog follows the owner's download. Notify after in-place updates;
// closing a transfer from the owner is not a request to cancel it.
func DownloadDialog(c *ui.Context, state *ui.Signal[*Download], cancel func()) {
	open := ui.NewSignal(state.Peek().Open)
	ui.Watch(func() bool { return state.Get().Open }, func(on, _ bool) { open.Set(on) })
	blocked := func() bool {
		d := state.Get()
		return d.Status != Finished && (d.Canceled || d.Status == Publishing)
	}
	stop := func() {
		state.Peek().Canceled = true
		state.Notify()
		cancel()
	}
	ui.Watch(open.Get, func(on, was bool) {
		d := state.Peek()
		if on || !was || !d.Open {
			return
		}
		if blocked() {
			open.Set(true)
			return
		}
		d.Open = false
		if d.Status != Finished {
			stop()
		} else {
			state.Notify()
		}
	})
	size := c.Size()
	kit.Dialog(c, open, func(panel ui.Element) {
		title := func() string { return i18n.T(c, "files_download") }
		panel.Key("download").Style(s.Width(func() float32 { return min(460, size.Get().Width-48) })).Label(title)
		ui.Dynamic(func() { kit.DialogHeader(c, title()) })
		muted := s.TextColor(func() s.Color { return theme.Of(c).MutedForeground })
		ui.Text(func() string { return state.Get().Name }).Style(s.FontSize(kit.RowFont))
		ui.Text(func() string { return state.Get().Destination }).Style(s.FontSize(kit.RowFont), muted)
		ui.Show(func() bool { d := state.Get(); return d.Status != Finished || d.Error == "" }, func() {
			ui.ProgressBar(func() float64 { _, v := state.Get().Key(); return v }).Key("progress").Style(s.Width(s.Fill), s.Height(4)).Label(title)
		})
		ui.Show(func() bool { return state.Get().Status != Finished }, func() {
			ui.Text(func() string { key, _ := state.Get().Key(); return i18n.T(c, key) }).Style(s.FontSize(kit.RowFont), muted)
		})
		kit.DialogFooter(c, func() {
			label := ui.NewMemo(func() string {
				if state.Get().Status == Finished {
					return i18n.T(c, "files_download_close")
				}
				return i18n.T(c, "settings_cancel")
			})
			ui.Dynamic(func() {
				kit.Secondary(c, label.Get()).Key("close").Disabled(blocked).DimDisabled(false).Style(s.Disabled(s.Opacity(.5))).OnClick(func() {
					if state.Peek().Status == Finished {
						open.Set(false)
					} else if !blocked() {
						stop()
					}
				})
			})
		})
	}, kit.DialogOptions{Close: func() {
		if !blocked() {
			open.Set(false)
		}
	}})
}
