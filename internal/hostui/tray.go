package hostui

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/ja"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/locales/zh-Hant"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit/crychic"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Options configures the standalone Host desktop tray and companion windows.
type Options struct {
	Identity        identity.Desktop
	Profile         string
	ExplicitProfile bool
	Node            *node.Node
	PairingOrigin   string
}

// Available reports whether the current OS and environment have a desktop GUI
// session where a system tray can be presented.
func Available(goos string, getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}
	switch strings.ToLower(strings.TrimSpace(getenv("SAILRY_HOST_HEADLESS"))) {
	case "1", "true", "yes", "on":
		return false
	}
	switch goos {
	case "darwin":
		return strings.TrimSpace(getenv("SSH_CONNECTION")) == ""
	case "windows":
		return true
	case "linux":
		return strings.TrimSpace(getenv("DISPLAY")) != "" || strings.TrimSpace(getenv("WAYLAND_DISPLAY")) != ""
	default:
		return false
	}
}

// Supported reports whether an explicit --tray launch is supported in this environment.
func Supported(goos string, getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}
	switch goos {
	case "darwin", "windows":
		return true
	case "linux":
		return strings.TrimSpace(getenv("DISPLAY")) != "" || strings.TrimSpace(getenv("WAYLAND_DISPLAY")) != ""
	default:
		return false
	}
}

// Run starts the standalone Host system tray, Share Window, and automatic
// Permission Guide Window on the main goroutine, blocking until ctx cancels or
// the user chooses Quit from the tray menu.
func Run(ctx context.Context, cfg Options) error {
	appName := DisplayName(cfg.Identity)
	mygo.App.SetName(appName)
	if cfg.Identity.Version != "" {
		mygo.App.SetVersion(cfg.Identity.Version)
	}
	mygo.App.SetLanguages(i18n.Languages...)
	crychic.Setup()

	var endpoint *link.Link
	var localController *client.Client
	if cfg.Node != nil {
		endpoint = cfg.Node.Link()
		localTransport := link.NewLocal(cfg.Node.ID(), cfg.Node.ID(), cfg.Node)
		localController = client.New(localTransport)
		defer localController.Close()
	}

	autostart := NewAutostart(AutostartConfig{
		Profile:         cfg.Profile,
		ExplicitProfile: cfg.ExplicitProfile,
		Product:         cfg.Identity,
	})

	var (
		mu          sync.Mutex
		tray        *mygo.Tray
		quitting    bool
		permReady   int
		permTotal   int
		peers       *PeerMonitor
		permissions *PermissionController
		share       *ShareController
	)

	currentLang := func() string {
		if preferred := mygo.App.PreferredLanguages(); len(preferred) > 0 {
			return i18n.MatchPreferred(preferred...)
		}
		return i18n.Match(mygo.App.Locale())
	}

	syncActivationPolicy := func() {
		if runtime.GOOS != "darwin" {
			return
		}
		visible := (permissions != nil && permissions.IsVisible()) || (share != nil && share.IsVisible())
		if visible {
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
			mygo.App.Focus()
		} else {
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		}
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		mu.Lock()
		quitting = true
		mu.Unlock()
		cancelRun()
	})

	var refreshMenu func()
	refreshMenu = func() {
		mygo.App.WhenReady(func() {
			mu.Lock()
			activeTray := tray
			stopping := quitting
			ready, total := permReady, permTotal
			mu.Unlock()
			if activeTray == nil || stopping {
				return
			}
			lang := currentLang()
			var snapshot []PeerStatus
			if peers != nil {
				snapshot = peers.Snapshot()
			}
			menu := BuildMenu(MenuState{
				Language:           lang,
				AppName:            appName,
				Peers:              snapshot,
				AutostartEnabled:   autostart.Enabled(),
				ShowPermissions:    permissions != nil && permissions.Supported(),
				PermissionsReady:   ready,
				PermissionsTotal:   total,
				IncludeStatusIcons: true,
				OnShare: func() {
					if share != nil {
						share.Show(currentLang())
					}
				},
				OnPermissions: func() {
					if permissions != nil {
						permissions.Show(currentLang())
					}
				},
				OnToggleAutostart: func(next bool) {
					_ = autostart.SetEnabled(next)
					refreshMenu()
				},
				OnRemovePeer: func(id protocol.NodeID) {
					if peers != nil {
						peers.RemovePeer(id, func(error) { refreshMenu() })
					}
				},
				OnQuit: func() {
					mu.Lock()
					quitting = true
					mu.Unlock()
					cancelRun()
					mygo.App.Quit()
				},
			})
			activeTray.SetMenu(menu)
		})
	}

	peers = NewPeerMonitor(runCtx, endpoint, localController, refreshMenu)
	defer peers.Close()

	permissions = NewPermissionController(
		runCtx,
		appName,
		SystemPermissionProbe(),
		func(ready, total int) {
			mu.Lock()
			permReady, permTotal = ready, total
			mu.Unlock()
			refreshMenu()
		},
		func() { mygo.App.WhenReady(syncActivationPolicy) },
	)
	defer permissions.Destroy()

	share = NewShareController(
		runCtx,
		appName,
		endpoint,
		localController,
		cfg.PairingOrigin,
		func() {
			if peers != nil {
				peers.Refresh()
			}
			refreshMenu()
		},
		func() { mygo.App.WhenReady(syncActivationPolicy) },
	)
	defer share.Destroy()

	// Keep the background Host running when companion windows close.
	mygo.App.OnWindowAllClosed(func() {
		syncActivationPolicy()
	})

	stopCancel := context.AfterFunc(ctx, func() {
		mygo.App.WhenReady(func() {
			mu.Lock()
			quitting = true
			mu.Unlock()
			cancelRun()
			mygo.App.Quit()
		})
	})
	defer stopCancel()

	var startErr error
	mygo.App.WhenReady(func() {
		mygo.App.SetLocale(currentLang())
		if runtime.GOOS == "darwin" {
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		}
		if cfg.Node != nil {
			mygo.Power.OnResume(cfg.Node.CheckSchedules)
		}

		trayID := hostSlug(cfg.Identity) + ".host.tray"
		created, err := mygo.NewTray(mygo.TrayOptions{
			ID:      trayID,
			ToolTip: appName,
		})
		if err != nil {
			startErr = err
			mygo.App.Quit()
			return
		}
		if iconBytes, template, iconErr := TrayIconPNG(cfg.Identity, runtime.GOOS); iconErr == nil {
			_ = created.SetIcon(iconBytes, template)
		}
		if runtime.GOOS != "darwin" {
			created.OnClick(func() {
				created.PopUpMenu()
			})
		}
		created.OnAppearanceChange(func() {
			refreshMenu()
		})
		created.Bounds()

		mu.Lock()
		tray = created
		mu.Unlock()
		refreshMenu()

		mygo.App.OnLocaleChanged(func(string) {
			refreshMenu()
		})
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
			mu.Lock()
			quitting = true
			activeTray := tray
			tray = nil
			mu.Unlock()
			share.Destroy()
			permissions.Destroy()
			if activeTray != nil {
				activeTray.Destroy()
			}
		})

		// Automatically check desktop permissions on startup and pop open the
		// Permission Guide Window when any required Host permission is missing.
		if permissions.Supported() {
			go func() {
				ready, total := permissions.Refresh()
				if total > 0 && ready < total && ctx.Err() == nil {
					mygo.App.WhenReady(func() {
						if ctx.Err() == nil {
							permissions.Show(currentLang())
						}
					})
				}
			}()
		}
	})

	if err := mygo.App.Run(); err != nil {
		return err
	}
	return startErr
}
