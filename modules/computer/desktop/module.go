package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
)

func Register(assembly *shell.Assembly) {
	page := Page()
	page.BindWindow = settings.BindWindow(computerSettingsHost.BindComputerSettings)
	assembly.SettingsPages = append(assembly.SettingsPages, page)
	assembly.Permissions = append(assembly.Permissions, permissionContribution())
	assembly.Locales = append(assembly.Locales, Locales)
	assembly.RegisterPanelResource(panel.Resource{
		Kind:              panel.Computer,
		Icon:              icons.Monitor,
		Label:             "resource_computer",
		Order:             15,
		HiddenFromMenu:    true,
		DefaultWidthRatio: 0.40,
		Open: func(s *panel.State) {
			s.Show(panel.Tab{Kind: panel.Computer})
		},
		Render:  renderComputerPanel,
		Title:   computerPanelTitle,
		Busy:    computerPanelBusy,
		TabMenu: computerPanelTabMenu,
		Release: func(s *panel.State, _ panel.Tab, _ panel.TabRelease) {
			if s != nil && s.ComputerActions != nil && s.ComputerActions.SetVisible != nil {
				s.ComputerActions.SetVisible(false)
			}
		},
	}, func(host shell.PanelResourceHost) {
		if host.BindComputer != nil {
			host.BindComputer()
		}
	})
}

type computerSettingsHost interface{ BindComputerSettings() settings.WindowBinding }
