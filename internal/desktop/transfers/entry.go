//go:build !mygo1

package transfers

import (
	"path"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// EntryTransferDialog uses the existing transfer form's destination draft,
// remaining entries and outcome-check action. Effects stay with its owner.
func EntryTransferDialog(c *ui.Context, d *EntryTransfer, actions EntryTransferActions) {
	if !d.Open {
		return
	}
	p := theme.Of(c)
	w, _ := c.Size()
	title := i18n.T(c, d.titleKey())
	open := d.Open
	kit.Dialog(c.Key("entry-transfer"), &d.Open, func() {
		kit.DialogHeader(c, title)
		ui.Column(c.Key("body")).Gap(12).Children(func() {
			if !d.Upload {
				ui.Column(c.Key("source")).Gap(4).Children(func() {
					ui.Text(c, i18n.T(c, "files_paste_source")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					ui.Text(c, d.SourceLabel).FontSize(kit.RowFont)
				})
			}
			if d.Upload {
				ui.Text(c, d.Destination).FontSize(kit.RowFont).SingleLine()
			}
			ui.Text(c, d.SourcePath).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			if len(d.Remaining) > 0 {
				ui.Scroll(c.Key("remaining")).MaxHeight(128).Gap(4).Children(func() {
					for index, relative := range d.Remaining {
						ui.Text(c.Key(index), relative).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					}
				})
			}
			if !d.Upload {
				ui.Column(c.Key("destination")).Gap(4).Children(func() {
					ui.Text(c, i18n.T(c, "files_paste_directory")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					directory := path.Dir(d.Destination)
					if directory == "." {
						directory = i18n.T(c, "files_worktree_root")
					}
					ui.Text(c, directory).FontSize(kit.RowFont)
				})
			}
			if !d.Upload {
				ui.TextInput(c.Key("path"), &d.Destination).Label(i18n.T(c, "files_paste_directory")).FillWidth().Disabled(d.Status != EntryReady && d.Status != EntryFailed)
			}
			if d.Move && d.Status == EntryReady {
				ui.Text(c, i18n.T(c, "files_move_recycle")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			}
			if d.Status == EntryRunning || d.Upload && d.Status == EntryDone {
				key, progress := d.progress()
				ui.Progress(c.Key("progress"), progress).FillWidth().Height(4).Label(title)
				if d.Status == EntryRunning {
					ui.Text(c, i18n.T(c, key)).FontSize(kit.RowFont).TextColor(p.MutedForeground)
				}
			}
		})
		kit.DialogFooter(c, func() {
			key, cancel := d.closeKey()
			label := i18n.T(c, key)
			kit.Secondary(c.Key("close"), label).Disabled(d.Canceling).OnClick(func() {
				if cancel {
					if actions.Cancel != nil {
						actions.Cancel()
					}
				} else {
					d.Open = false
				}
			})
			if d.Actionable() {
				label := i18n.T(c, d.actionKey())
				kit.Primary(c.Key("start"), label, false).Children(func() { ui.Text(c, label).FontSize(kit.RowFont) }).OnClick(func() { d.activate(actions) })
			}
		})
	}).Width(min(508, w-48)).Label(title)
	if open && !d.Open {
		if actions.Close != nil {
			actions.Close()
		}
	}
}
