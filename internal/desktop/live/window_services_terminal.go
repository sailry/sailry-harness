//go:build !sailry_no_terminal && !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (h *windowViewHost) mountTerminal(id protocol.TerminalID, allows func(protocol.TerminalInfo) bool) view.Terminal {
	r := h.runtime
	root := r.localRuntime()
	if id == (protocol.TerminalID{}) || allows == nil || !h.open() || r.App.DemoOn() || root.terminalBinding == nil || root.terminalBinding.MountEmbedded == nil {
		return view.Terminal{Render: func(*ui.Context) {}}
	}
	var renderFn func(*ui.Context, bool, *string)
	var cancelFn, releaseFn func()
	var failedFn func() bool
	var seen, connected, closed bool
	var focus string
	release := func() {
		if releaseFn != nil {
			releaseFn()
			renderFn, cancelFn, releaseFn, failedFn = nil, nil, nil, nil
		}
	}
	return view.Terminal{
		Render: func(c *ui.Context) {
			if closed || !h.open() || r.App.DemoOn() {
				return
			}
			seen = true
			now := r.controller.Connected()
			if releaseFn != nil && now != connected {
				if now {
					release()
				} else if cancelFn != nil {
					cancelFn()
				}
			}
			connected = now
			if releaseFn == nil && connected {
				renderFn, cancelFn, releaseFn, failedFn = root.terminalBinding.MountEmbedded(r.ctx, r.controller.Target(), id, r.controller.Do, allows)
			}
			if renderFn == nil || (failedFn != nil && failedFn()) {
				kit.Result(c, kit.ResultProps{Icon: icons.Terminal, Title: i18n.T(c, "unavailable")}).Grow(1).Justify(ui.Center)
				return
			}
			renderFn(c.Key(id), !connected, &focus)
		},
		Focus: func() {
			if !closed && h.open() && !r.App.DemoOn() {
				focus = id.String()
				r.wake()
			}
		},
		Close: h.trackMount(nativeWindowResource{
			afterFrame: func() {
				if !seen || r.App.DemoOn() {
					release()
				}
				seen = false
			},
			close: func() {
				closed = true
				release()
			},
		}),
	}
}

func (h *windowViewHost) installTerminalServices(services *view.Services) {
	binding := h.runtime.localRuntime().terminalBinding
	if binding == nil || binding.MountEmbedded == nil {
		return
	}
	services.TerminalLaunch = func(c *ui.Context) any {
		return protocol.SshTerminalLaunch{Viewport: protocol.TerminalViewport{Columns: 80, Rows: 24}, Appearance: pluginNativeAppearance(theme.Of(c))}
	}
	services.MountTerminal = h.mountTerminal
}
