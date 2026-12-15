package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// OpenPluginInstall routes catalog IDs and custom archives to the local
// window. Neither route installs anything without a user action.
func (r *Runtime) OpenPluginInstall(id string) {
	if plugins.ValidateInstallURL(id) {
		root := r.localRuntime()
		root.enqueue(func(c *ui.Context) { root.beginPluginArchive(id, plugins.DownloadInstallArchive) })
		return
	}
	if !plugins.ValidateName(id) {
		return
	}
	root := r.localRuntime()
	root.enqueue(func(c *ui.Context) {
		app := root.App
		m := app.Settings
		m.LinkedPlugin = ""
		m.ManagedNode = ""
		root.packagesFrame(c)
		// A local development build has the same identity as its official
		// release. Opening its link must not replace the installed package.
		for _, row := range m.Packages {
			if row.ID == id && row.Installed {
				feature := "plugin:" + root.controller.Target().String() + "/" + id
				if root.pluginViews != nil && root.pluginViews.navigation[feature].owner == root {
					app.Do(feature)
					return
				}
				info := root.packages.infos[id]
				if root.pluginViews != nil && hasPluginSettingsContent(info) && info.Extension.SettingsPage.AccountMenu && root.openPluginSettings(root, info) {
					return
				}
				root.openPackageDetails(c, id)
				return
			}
		}
		if !app.NativePageEnabled(shell.MarketPage) {
			return
		}
		m.CloseDetails()
		m.SelectSource(protocol.MarketKindPlugins, string(protocol.PluginCatalogSourceOfficial))
		m.MarketKind, m.MarketQuery, m.LinkedPlugin = 0, id, id
		app.Navigate(shell.MarketPage)
	})
}
