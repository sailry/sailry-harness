//go:build !mygo1

package crychic

import (
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

type Connection = feedback.Connection

const (
	Online       = feedback.Online
	Reconnecting = feedback.Reconnecting
	Offline      = feedback.Offline
)

func ConnectionStatus(c *ui.Context, state func() Connection) {
	feedback.ConnectionStatus(c, state(), feedback.ConnectionStatusOptions{
		Online: i18n.T(c, "live_connected"), Reconnecting: i18n.T(c, "connection_connecting"), Offline: i18n.T(c, "connections_offline"),
	}).Shrink(0).AlignSelf(ui.Center)
}

func KeyCap(c *ui.Context, label string, pressed bool) {
	typography.Kbd(c, label, pressed).Shrink(0)
}
