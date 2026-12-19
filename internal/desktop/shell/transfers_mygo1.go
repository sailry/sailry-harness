//go:build mygo1

package shell

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/transfers"
)

// startDownload opens the Save as dialog for a file. The reference first asks
// where in the system's save panel; the preview names a folder and writes
// nothing.
func (a *App) startDownload(name string) {
	a.download = transfers.Download{Open: true, Name: name, Destination: "~/Downloads/" + name, Size: 4 << 20}
	a.downloaded = time.Time{} // starts as the dialog first shows
	a.Notify()
}

// downloadDialog plays the transfer and shows its dialog; as it finishes, a
// toast tells the outcome: canceled, or that the preview saved nothing.
func (a *App) downloadDialog(c *ui.Context) {
	ui.Show(func() bool {
		a.Observe()
		return a.ProviderUI != nil && (a.Page != SettingsPage || a.Settings.Section != settings.Providers)
	}, func() { a.ProviderUI.LoginDialog(c) })
	if !a.Preview {
		if a.Hooks.DownloadDialog != nil {
			a.Hooks.DownloadDialog(c)
		}
		if a.Hooks.PackageDialogs != nil {
			a.Hooks.PackageDialogs(c)
		}
		if a.Hooks.FilePreview != nil {
			a.Hooks.FilePreview(c)
		}
		return
	}
	d := &a.download
	state := ui.NewSignal(d)
	var cancel func()
	var tick func()
	tick = func() {
		was := d.Status
		if preview.PlayDownload(d, a.downloaded, c.Now()) {
			cancel = c.After(preview.Tick, tick)
		}
		state.Notify()
		if was != transfers.Finished && d.Status == transfers.Finished {
			if d.Error == "files_download_cancelled" {
				kit.Notify(c, "", i18n.T(c, d.Error))
			} else {
				kit.PreviewNotice(c)
			}
		}
	}
	ui.Effect(func() {
		a.Observe()
		if d.Name == "" || d.Status == transfers.Finished || !a.downloaded.IsZero() {
			return
		}
		if cancel != nil {
			cancel()
		}
		a.downloaded = c.Now()
		tick()
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	transfers.DownloadDialog(c, state, func() {})
}
