package hostui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// MenuState describes the data and callbacks used to build the Host tray context menu.
type MenuState struct {
	Language           string
	AppName            string
	Peers              []PeerStatus
	AutostartEnabled   bool
	ShowPermissions    bool
	PermissionsReady   int
	PermissionsTotal   int
	OnShare            func()
	OnPermissions      func()
	OnToggleAutostart  func(next bool)
	OnRemovePeer       func(id protocol.NodeID)
	OnQuit             func()
	IncludeStatusIcons bool
}

// BuildMenuItems constructs the right-click context menu items for the standalone Host tray.
func BuildMenuItems(state MenuState) []*mygo.MenuItem {
	lang := state.Language
	if lang == "" {
		lang = "en"
	}
	appName := state.AppName
	if appName == "" {
		appName = "Sailry Host"
	}

	var items []*mygo.MenuItem
	if len(state.Peers) == 0 {
		items = append(items,
			&mygo.MenuItem{
				ID:       "hosts-header",
				Label:    TextIn(lang, "hostui_hosts_header"),
				Disabled: true,
			},
			&mygo.MenuItem{
				ID:       "hosts-empty",
				Label:    TextIn(lang, "hostui_no_hosts"),
				Disabled: true,
			},
		)
	} else {
		items = append(items, &mygo.MenuItem{
			ID:       "hosts-header",
			Label:    TextIn(lang, "hostui_hosts_count", "count", len(state.Peers)),
			Disabled: true,
		})
		for _, peer := range state.Peers {
			peerID := peer.ID
			shortID := peerID.String()
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			label := strings.TrimSpace(peer.Name)
			if label == "" {
				label = TextIn(lang, "hostui_unnamed_host", "id", shortID)
			}
			protocolText := FormatPeerProtocol(lang, peer.Online, peer.Route)
			latencyText := FormatPeerLatency(lang, peer.Online, peer.RTTMS)

			badge := TextIn(lang, "hostui_status_offline")
			if peer.Online {
				if peer.RTTMS != nil {
					badge = TextIn(lang, "hostui_latency_value", "ms", *peer.RTTMS)
				} else {
					badge = protocolText
				}
			}

			var icon *mygo.MenuIcon
			if state.IncludeStatusIcons {
				icon = statusMenuIcon(peer.Online)
			}

			items = append(items, &mygo.MenuItem{
				ID:    "peer-" + peerID.String(),
				Label: label,
				Badge: badge,
				Icon:  icon,
				Submenu: []*mygo.MenuItem{
					{
						ID:       "peer-protocol-" + peerID.String(),
						Label:    TextIn(lang, "hostui_protocol_label", "value", protocolText),
						Disabled: true,
					},
					{
						ID:       "peer-latency-" + peerID.String(),
						Label:    TextIn(lang, "hostui_latency_label", "value", latencyText),
						Disabled: true,
					},
					mygo.Separator(),
					{
						ID:    "peer-remove-" + peerID.String(),
						Label: TextIn(lang, "hostui_remove_host"),
						Click: func(*mygo.MenuItem, *mygo.Window) {
							if state.OnRemovePeer != nil {
								state.OnRemovePeer(peerID)
							}
						},
					},
				},
			})
		}
	}

	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{
			ID:    "share",
			Label: TextIn(lang, "hostui_menu_share"),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if state.OnShare != nil {
					state.OnShare()
				}
			},
		},
	)

	if state.ShowPermissions {
		permLabel := TextIn(lang, "hostui_menu_permissions")
		if state.PermissionsTotal > 0 && state.PermissionsReady < state.PermissionsTotal {
			permLabel = TextIn(lang, "hostui_menu_permissions_pending", "ready", state.PermissionsReady, "total", state.PermissionsTotal)
		}
		items = append(items, &mygo.MenuItem{
			ID:    "permissions",
			Label: permLabel,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if state.OnPermissions != nil {
					state.OnPermissions()
				}
			},
		})
	}

	autostartChecked := state.AutostartEnabled
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{
			ID:      "autostart",
			Label:   TextIn(lang, "hostui_menu_autostart"),
			Type:    mygo.MenuItemCheckbox,
			Checked: autostartChecked,
			Click: func(item *mygo.MenuItem, _ *mygo.Window) {
				if state.OnToggleAutostart != nil {
					next := !autostartChecked
					if item != nil {
						next = item.IsChecked()
					}
					state.OnToggleAutostart(next)
				}
			},
		},
		mygo.Separator(),
		&mygo.MenuItem{
			ID:    "quit",
			Label: TextIn(lang, "hostui_menu_quit", "app", appName),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if state.OnQuit != nil {
					state.OnQuit()
				}
			},
		},
	)
	return items
}

// BuildMenu wraps BuildMenuItems into a native *mygo.Menu.
func BuildMenu(state MenuState) *mygo.Menu {
	return mygo.NewMenu(BuildMenuItems(state))
}

// FormatPeerProtocol formats a peer's live route for display.
func FormatPeerProtocol(lang string, online bool, route string) string {
	if !online {
		return TextIn(lang, "hostui_route_offline")
	}
	switch strings.ToLower(strings.TrimSpace(route)) {
	case "lan", "local":
		return TextIn(lang, "hostui_route_lan")
	case "p2p":
		return TextIn(lang, "hostui_route_p2p")
	case "relay":
		return TextIn(lang, "hostui_route_relay")
	case "":
		return TextIn(lang, "hostui_route_offline")
	default:
		return strings.ToUpper(route)
	}
}

// FormatPeerLatency formats a peer's live RTT in milliseconds or an em-dash placeholder.
func FormatPeerLatency(lang string, online bool, rttMS *uint64) string {
	if !online || rttMS == nil {
		return TextIn(lang, "hostui_latency_unavailable")
	}
	return fmt.Sprintf("%d ms", *rttMS)
}
