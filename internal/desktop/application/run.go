package application

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/ja"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/locales/zh-Hant"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/kit/crychic"
	"github.com/sailry/sailry-harness/internal/desktop/live"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/picker"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/reader"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/computerlaunch"
	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
)

type Options struct {
	// WelcomeCards replaces the built-in shortcuts by position. Omitted slots
	// keep their localized defaults. The product defaults are never persisted.
	WelcomeCards []preferences.WelcomeCard
	// ComposerPlaceholder optionally overrides the default composer input
	// placeholder across conversations (empty return falls back to Harness default).
	ComposerPlaceholder func(*ui.Context) string
	// LongTasks enables the long task toggle in supported composers.
	LongTasks bool
	Identity  identity.Desktop
	Assembly  shell.Assembly
	// AssemblyForProfile optionally builds the live Desktop assembly from the
	// actual opened profile directory (including isolated --demo profiles).
	// When omitted or outside a live Node profile, Assembly is used instead.
	AssemblyForProfile func(profileDir string) shell.Assembly
	Host               moduleapi.Assembly
	// DemoSeed is optional and is never called outside an explicit demo launch.
	DemoSeed DemoSeed
	// MyGo uses NativeName for preferences and its instance lock. An empty
	// value keeps the name MyGo derives from the bundle or executable.
	NativeName string
	// PluginInstallScheme opts the packaged desktop into catalog and custom
	// archive links. The product must also declare it in MyGo urlSchemes.
	PluginInstallScheme string
}

type desktopWindow struct {
	window *mygo.Window
	app    *shell.App
	live   *live.Runtime
	save   func()
	// passing is a confirmed close of this window (exitGuard).
	passing     bool
	closeSaving bool
}

// Run starts the Desktop from the main goroutine and returns after shutdown.
func Run(args []string, config Options) (failure error) {
	// Native Messaging must run before single-instance handling or any UI.
	if tabbridge.ValidInvocation(args, runtime.GOOS) {
		return tabbridge.Host(args[0], os.Stdin, os.Stdout)
	}
	if len(config.WelcomeCards) > preferences.WelcomeCardCount {
		return fmt.Errorf("desktop: at most %d welcome cards are supported", preferences.WelcomeCardCount)
	}
	for i, card := range config.WelcomeCards {
		if !card.Valid() {
			return fmt.Errorf("desktop: invalid welcome card in slot %d", i+1)
		}
	}
	computerlaunch.Trampoline()
	if config.Identity.Version != "" {
		link.SetProductVersion(config.Identity.Version)
	}
	options, err := prepareStartup(args, config)
	if err != nil {
		return err
	}
	if options.Demo {
		options.demo.configureMyGo(mygo.App)
	}
	configureMyGo(mygo.App, config)
	product := config.Identity
	name := cmp.Or(product.NameForLocale(""), mygo.App.Name())
	if options.AcceptanceUI {
		return runAcceptanceUI(options, config.Assembly)
	}
	if !options.Demo {
		serveProfiles()
		successor := os.Getenv(successorVariable) != ""
		_ = os.Unsetenv(successorVariable)
		if !options.Preview && options.DataDir == "" && !instanceLock(mygo.App.RequestSingleInstanceLock, successor, successorWait) {
			// The Desktop that owns the default profile was told and raises its window.
			return nil
		}
	}
	if !options.Preview {
		useSystemIcons()
	}
	mygo.App.SetLanguages(i18n.Languages...)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	config.Assembly.DisableRemoteHosts = config.Assembly.DisableRemoteHosts || !link.RemoteAvailable
	config.Assembly.DisableDeviceManagement = config.Assembly.DisableDeviceManagement || !config.Host.DeviceManagementEnabled()
	config.Host.DisableDeviceManagement = config.Assembly.DisableDeviceManagement
	options.disableRemoteHosts = config.Assembly.DisableRemoteHosts
	backend, err := openBackend(ctx, options, product, config.Host)
	if err != nil {
		return reportStartFailure(productCatalog(product, name), err)
	}
	if options.Demo {
		defer func() { failure = errors.Join(failure, backend.Close()) }()
		return runInterface(ctx, cancel, config, options, name, backend)
	}
	// Keep the runtime's crash output installed if the interface panics.
	err = runInterface(ctx, cancel, config, options, name, backend)
	if closeErr := backend.Close(); closeErr != nil {
		log.Printf("Node shutdown: %v", closeErr)
	}
	return err
}

func runInterface(ctx context.Context, cancel context.CancelFunc, config Options, options startupOptions, name string, backend *desktopBackend) error {
	product := config.Identity
	catalog := productCatalog(product, name)
	mygo.App.SetLanguages(i18n.Languages...)
	crychic.Setup()
	if backend.Node != nil {
		// A schedule that became due during sleep fires at the wake.
		defer mygo.Power.OnResume(backend.Node.CheckSchedules)()
	}
	var notifier *live.Notifier
	if backend.Client != nil && !options.Demo {
		notifier = live.NewNotifier(backend.Client, backend.Preferences)
		// Remote hosts' notices take the same channels as the local Node's.
		notifier.SetNetwork(backend.Network)
		defer notifier.Close()
	}

	var windows []*desktopWindow
	windowPrefs := windowPreferences{write: shell.SavePrefs}
	defer windowPrefs.flush()
	var active *desktopWindow
	var speech *reader.Service
	system := systemShortcuts{register: mygo.GlobalShortcut.Register, unregister: mygo.GlobalShortcut.Unregister}
	guard := &exitGuard{
		windows: func() []*desktopWindow { return windows },
		active:  func() *desktopWindow { return active },
		documents: func(entry *desktopWindow) []shell.CloseDocument {
			if entry.live == nil {
				return nil
			}
			return entry.live.UnsavedDocuments()
		},
		save:   func(entry *desktopWindow) { entry.live.SaveDocuments() },
		saving: func(entry *desktopWindow) bool { return entry.live != nil && entry.live.SavingDocuments() },
		flush: func(entry *desktopWindow, done func(bool)) bool {
			return entry.live != nil && !backend.stopped.Load() && entry.live.FlushEdits(done)
		},
		work: func(entry *desktopWindow) bool { return entry.live != nil && entry.live.LocalWork() },
		raise: func(entry *desktopWindow) {
			entry.window.Show()
			entry.window.Focus()
			entry.window.Invalidate()
		},
		// The prompt answers inside the window's frame, which must end
		// before the window goes.
		shut: func(entry *desktopWindow) { go entry.window.Close() },
		quit: mygo.App.Quit,
	}
	// Installation retains pending native input and waits for every
	// window's read-only frame before stopping the Node. Its successful
	// handoff therefore needs no further exit prompt.
	var updates *live.Updates
	if !options.Demo {
		updates = backend.updates(product, func() { mygo.RunOnMain(guard.pass) })
	}
	if updates != nil && updates.Service != nil {
		defer updates.Service.Close()
	}
	var restart *profileRestart
	if backend.Client != nil && !options.Demo {
		restart = newProfileRestart(backend, catalog, func() {
			guard.passing = true
			mygo.App.Relaunch()
		})
	}
	var refreshCommands func()
	refreshCommands = func() {
		if active == nil {
			system.apply(nil, nil, nil)
			return
		}
		entry := active
		lang := i18n.Match(mygo.App.Locale())
		mygo.App.SetMenu(mygo.NewMenu(entry.app.Menu(lang, func(id string) {
			if current := active; current != nil {
				current.app.Do(id)
				current.window.Invalidate()
			}
		})))
		if options.Demo {
			return // do not take global shortcuts away from the regular desktop
		}
		system.apply(entry.app.SystemShortcuts(), func(command string) {
			if active == nil {
				return
			}
			current := active
			if command == "system.selection" && current.live != nil {
				// The selection belongs to the app in front, so it is
				// read before this window takes its place.
				current.live.CaptureSelection(func() { current.window.Show(); current.window.Focus() })
				return
			}
			current.window.Show()
			current.window.Focus()
			current.app.Do(command)
			current.window.Invalidate()
		}, func() {
			if entry.live != nil {
				entry.live.ReportShortcutConflict()
			}
		})
	}
	var noticeTray *windowsNoticeTray
	applyPreferences := func() {
		if backend.Preferences != nil {
			mygo.App.SetLocale(preferenceLocale(backend.Preferences.Data.Language))
			locTitle := catalog.In(mygo.App.Locale(), "app")
			for _, candidate := range windows {
				if candidate.window != nil {
					candidate.window.SetTitle(locTitle)
				}
			}
			if noticeTray != nil && ctx.Err() == nil {
				if err := noticeTray.configure(backend.Preferences.Data.Notifications[0], i18n.Match(mygo.App.Locale())); err != nil {
					log.Printf("notification tray: %v", err)
				}
			}
		}
		refreshCommands()
	}
	liveAssembly := config.Assembly
	if !options.Preview && config.AssemblyForProfile != nil && backend.Path != "" {
		liveAssembly = config.AssemblyForProfile(backend.Path)
		// The network policy is fixed before the profile is opened.
		liveAssembly.DisableRemoteHosts = config.Assembly.DisableRemoteHosts
		liveAssembly.DisableDeviceManagement = liveAssembly.DisableDeviceManagement || config.Assembly.DisableDeviceManagement
	}
	var openWindow func(string) error
	openWindow = func(sessionID string) error {
		entry := &desktopWindow{}
		if options.Preview {
			entry.app = shell.NewWithAssembly(preview.Load(), config.Assembly)
		} else {
			runtime, err := live.NewWithAssembly(ctx, backend.Client, backend.Preferences, liveAssembly)
			if err != nil {
				return err
			}
			entry.live = runtime
			runtime.SetNetwork(backend.Network)
			runtime.SetLogFolder(logging.Directory())
			entry.app = entry.live.App
		}
		app := entry.app
		applyProduct(app, product, name)
		app.Messages.DefaultCards = slices.Clone(config.WelcomeCards)
		app.ComposerPlaceholder = config.ComposerPlaceholder
		app.LongTasks = config.LongTasks
		app.OnMode = func(mode theme.Mode) {
			mygo.Theme.SetSource(map[theme.Mode]mygo.ThemeSource{theme.System: mygo.ThemeSystem, theme.Light: mygo.ThemeLight, theme.Dark: mygo.ThemeDark}[mode])
		}
		freshLaunch := sessionID == "" && len(windows) == 0
		if windowPrefs.directory != "" {
			prefs := windowPrefs.load()
			if freshLaunch {
				// Start relaunched desktop windows cleanly on a fresh New
				// conversation instead of reopening stale historical tabs.
				prefs.Panes = nil
				prefs.Tabs = nil
				prefs.TabOrder = nil
				prefs.WorkspaceTerminals = nil
				prefs.PanelOf = ""
				prefs.PanelTabs = nil
				prefs.PanelTab = panel.Tab{}
				prefs.PanelOpen = false
			}
			app.SetPrefs(prefs)
		}
		if sessionID == "" {
			if home := app.HomePage(); home != shell.ConversationPage {
				app.Navigate(home)
			} else if product.DefaultEntry != "" {
				app.Navigate(shell.Page(product.DefaultEntry))
			}
		}
		entry.save = func() {
			if windowPrefs.directory != "" {
				windowPrefs.save(app.Prefs())
			}
		}
		present := nativeConfirmations(entry, backend.reports.pause)
		windowTitle := catalog.In(mygo.App.Locale(), "app")
		entry.window = mygo.NewWindow(mygo.WindowOptions{
			Title: windowTitle, Width: 1280, Height: 820, MinWidth: 1024, MinHeight: 768,
			StateKey: "main", TitleBarStyle: mygo.TitleBarHidden,
			// Windows' caption buttons fill the header's height and Linux's
			// sit centered in it, as macOS's lights do at (12, 16).
			TitleBarHeight: int(shell.HeaderHeight), TrafficLightPosition: &mygo.Point{X: 12, Y: 16}, Vibrancy: mygo.VibrancySidebar, Content: ui.View(func(c *ui.Context) {
				kit.BindConfirmations(c, present)
				app.View(c)
			}),
		})
		if entry.live != nil {
			runtime := entry.live
			runtime.SetInvalidate(entry.window.Invalidate)
			runtime.SetUpdate(entry.window.Update)
			if speech == nil {
				speech = reader.New(mygo.App.WhenReady, func() {
					for _, candidate := range windows {
						candidate.window.Invalidate()
					}
				})
				speech.SetSynthesizer(backend.Client.SynthesizeSpeech)
			}
			bindConversation(ctx, entry, speech, backend.reports.pause, product)
			bindFiles(entry, backend.Client.Target(), backend.reports.pause)
			runtime.SetWebViewWindow(entry.window)
			runtime.SetOpenService(func(address string) {
				if err := mygo.Shell.OpenExternal(address); err != nil {
					runtime.Report(err)
				}
			})
			runtime.SetOpenWindow(func(id string) {
				if err := openWindow(id); err != nil {
					log.Printf("session window: %v", err)
					runtime.ReportWindowFailure()
				}
			})
			runtime.SetPreferencesChanged(applyPreferences)
			if restart != nil {
				runtime.SetRestartProfile(func(restored string, refused func(error)) {
					restart.run(restored, refused, func(proceed func()) {
						if !guard.ask(entry, restartProfile, proceed) {
							proceed()
						}
					})
				})
			}
			if updates != nil {
				runtime.SetUpdates(updates, func() bool { return active == entry }, func() error {
					// MyGo defers hidden/occluded windows' requested frames.
					// CapturePage is its public way to build that pending frame;
					// installation needs the editor lock applied before shutdown.
					// The image is discarded and never stored or published.
					_, err := entry.window.CapturePage()
					return err
				})
			}
			runtime.SetPickKeyFile(func(selected func(string)) {
				resume := backend.reports.pause()
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: entry.window, Title: i18n.In(i18n.Match(mygo.App.Locale()), "ssh_key_file")})
				resume()
				if err != nil {
					runtime.Report(err)
					return
				}
				if len(paths) > 0 {
					selected(paths[0])
				}
			})
			runtime.SetPickDirectory(func(selected func(string)) {
				resume := backend.reports.pause()
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: entry.window, Title: i18n.In(i18n.Match(mygo.App.Locale()), "directory_title"), Directory: true})
				resume()
				if err != nil {
					runtime.Report(err)
					return
				}
				if len(paths) > 0 {
					selected(paths[0])
				}
			})

			if sessionID != "" {
				runtime.OpenSession(sessionID)
			} else if freshLaunch && (product.DefaultEntry == "" || product.DefaultEntry == string(shell.ConversationPage)) {
				runtime.StartNewConversation()
			}
		}
		windows = append(windows, entry)
		active = entry
		backend.reports.watch(entry.window, app)
		app.OnFeatureMenuChanged = func() {
			if active == entry {
				refreshCommands()
			}
		}
		entry.window.OnFocus(func() {
			active = entry
			refreshCommands()
			if notifier != nil {
				notifier.Returned()
			}
		})
		entry.window.OnBlur(entry.save)
		entry.window.OnClose(func(e *mygo.CloseEvent) {
			entry.save()
			if guard.closing(entry) {
				e.PreventDefault()
			}
		})
		entry.window.OnClosed(func() {
			if entry.live != nil {
				if err := entry.live.Close(); err != nil {
					log.Printf("desktop close: %v", err)
				}
			}
			for index, candidate := range windows {
				if candidate == entry {
					windows = slices.Delete(windows, index, index+1)
					break
				}
			}
			if active == entry {
				active = nil
				if len(windows) > 0 {
					active = windows[len(windows)-1]
				}
			}
			refreshCommands()
		})
		applyPreferences()
		return nil
	}
	raiseWindow := func() *desktopWindow {
		if backend.stopped.Load() || guard.passing {
			return nil
		}
		if active == nil && !options.Preview {
			if err := openWindow(""); err != nil {
				log.Printf("desktop composition: %v", err)
			}
		}
		if active != nil {
			guard.raise(active)
		}
		return active
	}
	if runtime.GOOS == "windows" && notifier != nil {
		noticeTray = &windowsNoticeTray{applicationID: product.Release.Package.ID, catalog: catalog, openWindow: func() {
			if entry := raiseWindow(); entry != nil {
				entry.window.Invalidate()
			}
		}}
	}
	var composition error
	var listeners []func()
	listen := func(off func()) { listeners = append(listeners, off) }
	defer func() {
		for _, off := range listeners {
			off()
		}
		if speech != nil {
			_ = speech.Close()
		}
	}()
	pluginLinks := config.PluginInstallScheme != "" && !options.Preview && !options.Demo && options.DataDir == ""
	if pluginLinks {
		// The macOS bundle declares the handler. Portable desktop builds
		// may have no installer to register the current executable.
		if runtime.GOOS != "darwin" && mygo.App.IsPackaged() && !mygo.App.IsURLSchemeRegistered(config.PluginInstallScheme) {
			if err := mygo.App.RegisterURLScheme(config.PluginInstallScheme); err != nil {
				log.Printf("desktop URL registration: %v", err)
			}
		}
		// MyGo delivers both launch URLs and URLs forwarded by the instance
		// lock. Register before Run for macOS open events during startup.
		listen(mygo.App.OnOpenURL(func(raw string) {
			id := pluginInstallTarget(config.PluginInstallScheme, raw)
			if id == "" {
				return
			}
			// The initial command line is handled explicitly after the window
			// opens. Ignore its OnOpenURL delivery here to avoid enqueueing the
			// same installation twice.
			if id == options.pluginInstall {
				return
			}
			mygo.App.WhenReady(func() {
				if entry := raiseWindow(); entry != nil && entry.live != nil {
					entry.live.OpenPluginInstall(id)
				}
			})
		}))
	}
	mygo.App.WhenReady(func() {
		windowPrefs.directory, _ = mygo.App.Path(mygo.PathUserData)
		if backend.Preferences != nil {
			mygo.App.SetLocale(preferenceLocale(backend.Preferences.Data.Language))
		}
		if err := openWindow(""); err != nil {
			// Without its first window nothing could quit the application.
			composition = fmt.Errorf("desktop composition: %w", err)
			mygo.App.Quit()
			return
		}
		if notifier != nil {
			notifier.SetLocale(mygo.App.Locale)
			notifier.SetCatalog(catalog)
			// A focused window shows the notice itself; the system
			// notification is for an application in the background.
			notifier.SetPresent(func(notice *viewmodel.Notice) bool {
				for _, candidate := range windows {
					if candidate.live != nil && candidate.window.IsFocused() {
						candidate.live.PresentNotice(notice)
						return true
					}
				}
				return false
			})
			show := func(opts mygo.NotificationOptions) error { return mygo.NewNotification(opts).ShowContext(ctx) }
			notifier.SetNotify(func(id, title, body, session string) {
				opts := mygo.NotificationOptions{ID: id, Title: title, Body: body, Group: session}
				result := func(err error) { completeSystemNotification(ctx, id, err, notifier.Undelivered) }
				if noticeTray != nil {
					result(noticeTray.replace(opts, show))
				} else {
					go func() { result(show(opts)) }()
				}
			})
			notifier.SetUpdate(mygo.App.WhenReady)
			if noticeTray != nil {
				listen(mygo.App.OnQuit(func() {
					cancel()
					noticeTray.remove()
				}))
			}
		}
		if updates != nil && updates.Service != nil {
			updates.Service.Startup()
		}
		// Process the initial command-line link after the first window exists.
		// MyGo also reports packaged URLs through OnOpenURL, which the listener
		// above ignores for this same target.
		plain := pluginLinks && !mygo.App.IsPackaged()
		if pluginLinks && options.pluginInstall != "" && active != nil && active.live != nil {
			active.live.OpenPluginInstall(options.pluginInstall)
		}
		listen(mygo.App.OnSecondInstance(func(args []string, _ string) {
			entry := raiseWindow()
			if plain && len(args) == 1 && entry != nil && entry.live != nil {
				if id := pluginInstallTarget(config.PluginInstallScheme, args[0]); id != "" {
					entry.live.OpenPluginInstall(id)
				}
			}
		}))
		listen(mygo.App.OnNotificationClick(func(id string) {
			if noticeTray != nil {
				id = noticeTray.logicalID(id)
				if id == "" {
					return
				}
			}
			if entry := raiseWindow(); entry != nil && entry.live != nil {
				entry.live.OpenNotice(id)
			}
		}))
		listen(mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if guard.beforeQuit(e.SessionEnding) {
				e.PreventDefault()
			}
		}))
		listen(mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
			if speech != nil {
				if err := speech.Close(); err != nil {
					log.Printf("reader shutdown: %v", err)
				}
			}
			if notifier != nil {
				notifier.Close()
			}
			for _, entry := range windows {
				entry.save()
				if entry.live != nil {
					if err := entry.live.Close(); err != nil {
						log.Printf("desktop close: %v", err)
					}
				}
			}
			windowPrefs.flush()
			if err := backend.Close(); err != nil {
				log.Printf("Node shutdown: %v", err)
			}
		}))
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	return composition
}

func configureMyGo(app *mygo.Application, config Options) {
	if config.NativeName != "" {
		app.SetName(config.NativeName)
	}
	app.SetVersion(config.Identity.Version)
}

// Keep display copy separate from the native bundle and single-instance identity.
func productCatalog(product identity.Desktop, fallback string) *i18n.Catalog {
	product.LocalizedNames = maps.Clone(product.LocalizedNames)
	return i18n.New().WithProductName(func(lang string) string { return cmp.Or(product.NameForLocale(lang), fallback) })
}

func applyProduct(app *shell.App, product identity.Desktop, name string) {
	app.Settings.ProductName, app.Settings.Version, app.Settings.Website = name, product.Version, product.Website
	app.Settings.LocalizedProductNames = maps.Clone(product.LocalizedNames)
	app.Website, app.Feedback = product.Website, product.Feedback
	app.HideBranding = product.HideBranding
	app.Messages.Logo, app.WelcomeMark = nil, nil
	if !product.HideBranding {
		app.Messages.Logo = icons.Logo(product.WelcomeLogo)
		if len(product.WelcomeLogo) > 0 {
			app.WelcomeMark = app.Messages.Logo
		}
	}
}

func preferenceLocale(language *string) string {
	if language == nil || *language == "system" {
		return i18n.MatchPreferred(mygo.App.PreferredLanguages()...)
	}
	return map[string]string{"english": "en", "chinese": "zh-CN", "traditional_chinese": "zh-TW", "japanese": "ja", "korean": "ko", "french": "fr", "german": "de", "spanish": "es", "portuguese_brazil": "pt-BR", "russian": "ru"}[*language]
}

// useSystemIcons gives the file picker the file manager's icons. A remote
// folder shows a plain local folder's icon: the temporary directory is one
// on every desktop system.
func useSystemIcons() {
	picker.SystemIcons.File = mygo.Shell.FileIcon
	picker.SystemIcons.Type = mygo.Shell.TypeIcon
	picker.SystemIcons.Folder = func(px int) ([]byte, error) { return mygo.Shell.FileIcon(os.TempDir(), px) }
}
