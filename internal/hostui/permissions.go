package hostui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// PermissionProbe abstracts OS permission checks and settings guidance.
type PermissionProbe struct {
	GOOS       string
	Executable string
	Check      func(permissionflow.Permission) (permissionflow.Status, error)
	Authorize  func(context.Context, permissionflow.Permission) (permissionflow.Status, error)
	Settings   func(permissionflow.Permission) error
	RevealApp  func(path string) error
}

// SystemPermissionProbe returns the live desktop OS permission probe.
func SystemPermissionProbe() PermissionProbe {
	exe, _ := os.Executable()
	return PermissionProbe{
		GOOS:       runtime.GOOS,
		Executable: exe,
		Check:      permissionflow.Check,
		Authorize: func(ctx context.Context, perm permissionflow.Permission) (permissionflow.Status, error) {
			if perm == permissionflow.FullDiskAccess {
				// Checking Full Disk Access first ensures macOS registers the binary/bundle in its Privacy list.
				_, _ = permissionflow.Check(permissionflow.FullDiskAccess)
			}
			status, err := permissionflow.Guide(ctx, perm, permissionflow.GuideOptions{})
			if err != nil && !errors.Is(err, context.Canceled) {
				if settingsErr := permissionflow.OpenSettings(perm); settingsErr == nil {
					return permissionflow.Check(perm)
				}
			}
			return status, err
		},
		Settings: permissionflow.OpenSettings,
		RevealApp: func(path string) error {
			if path == "" {
				return errors.New("application path is unavailable")
			}
			mygo.Shell.ShowItemInFolder(path)
			return nil
		},
	}
}

// Supported reports whether this OS uses desktop privacy grants for Host execution.
func (p PermissionProbe) Supported() bool {
	return p.GOOS == "darwin"
}

// PermissionItem represents one required Host execution permission in the guide UI.
type PermissionItem struct {
	Permission permissionflow.Permission
	TitleKey   string
	DescKey    string
	Graphic    *ui.SVG
	Granted    bool
	Busy       bool
}

// DefaultPermissionItems returns the 3 core macOS permissions required by standalone Host.
func DefaultPermissionItems() []PermissionItem {
	return []PermissionItem{
		{
			Permission: permissionflow.FullDiskAccess,
			TitleKey:   "hostui_perm_full_disk_title",
			DescKey:    "hostui_perm_full_disk_desc",
			Graphic:    permDiskTileSVG,
		},
		{
			Permission: permissionflow.Accessibility,
			TitleKey:   "hostui_perm_accessibility_title",
			DescKey:    "hostui_perm_accessibility_desc",
			Graphic:    permAccessTileSVG,
		},
		{
			Permission: permissionflow.ScreenRecording,
			TitleKey:   "hostui_perm_screen_title",
			DescKey:    "hostui_perm_screen_desc",
			Graphic:    permScreenTileSVG,
		},
	}
}

// PermissionGuideModel holds the renderable state and actions of the Permission Guide Window.
type PermissionGuideModel struct {
	AppName     string
	Items       []PermissionItem
	Checking    bool
	OnAuthorize func(permissionflow.Permission)
	OnRevealApp func()
	OnRecheck   func()
	OnClose     func()
}

// Counts returns how many permissions are granted and the total count.
func (m *PermissionGuideModel) Counts() (ready, total int) {
	total = len(m.Items)
	for _, item := range m.Items {
		if item.Granted {
			ready++
		}
	}
	return ready, total
}

// AllGranted reports whether every required permission is granted.
func (m *PermissionGuideModel) AllGranted() bool {
	ready, total := m.Counts()
	return total > 0 && ready == total
}

// AppRevealTarget returns the enclosing .app bundle on macOS when present, or the executable itself.
func AppRevealTarget(executable string) string {
	for path := executable; path != "" && path != filepath.Dir(path); path = filepath.Dir(path) {
		if filepath.Ext(path) == ".app" {
			return path
		}
	}
	return executable
}

// RenderPermissionGuide draws the Permission Guide Window using >=14px typography,
// multi-tone vector illustrations, solid borders, and semantic theme tokens.
func RenderPermissionGuide(c *ui.Context, m *PermissionGuideModel) {
	theme.Apply(c, theme.BuiltinID, theme.System)
	BindLocale(c)
	p := theme.Of(c)

	appName := m.AppName
	if appName == "" {
		appName = "Sailry Host"
	}
	ready, total := m.Counts()
	allDone := m.AllGranted()

	ui.Column(c).Fill().Background(p.Background).TextColor(p.Foreground).Children(func() {
		ui.Scroll(c.Key("perm-scroll")).Grow(1).FillWidth().Padding(24, 28).Children(func() {
			ui.Column(c).FillWidth().Gap(18).Children(func() {
				renderPermissionHero(c, p, appName, ready, total, allDone)
				renderPermissionStepsBanner(c, p, appName)
				ui.Column(c.Key("perm-cards")).FillWidth().Gap(12).Children(func() {
					for i := range m.Items {
						renderPermissionCard(c, p, &m.Items[i], m.OnAuthorize)
					}
				})
				if !allDone {
					renderFinderHelperCard(c, p, appName, m.OnRevealApp)
				}
			})
		})

		// Solid bottom action bar.
		ui.Box(c).FillWidth().Height(1).Background(p.Border).Shrink(0)
		ui.Row(c.Key("perm-footer")).FillWidth().Padding(16, 28).
			Background(p.Surface).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
			hostSecondaryButton(c, "recheck", icons.Reload, Text(c, "hostui_perm_recheck"), m.Checking, func() {
				if m.OnRecheck != nil {
					m.OnRecheck()
				}
			})

			closeLabel := Text(c, "hostui_perm_later")
			if allDone {
				closeLabel = Text(c, "hostui_perm_finish")
			}
			if allDone {
				hostPrimaryButton(c, "finish", icons.Check, closeLabel, false, func() {
					if m.OnClose != nil {
						m.OnClose()
					}
				})
			} else {
				hostSecondaryButton(c, "later", nil, closeLabel, false, func() {
					if m.OnClose != nil {
						m.OnClose()
					}
				})
			}
		})
		kit.ToastHost(c)
	})
}

func renderPermissionHero(c *ui.Context, p *theme.Palette, appName string, ready, total int, allDone bool) {
	accent := p.Primary
	heroGraphic := permHeroPendingSVG
	titleKey := "hostui_perm_hero_title"
	subKey := "hostui_perm_hero_subtitle"
	if allDone {
		accent = p.Success
		heroGraphic = permHeroReadySVG
		titleKey = "hostui_perm_hero_done_title"
		subKey = "hostui_perm_hero_done_subtitle"
	}

	ui.Row(c.Key("perm-hero")).FillWidth().Padding(20, 22).Radius(p.RadiusLg).
		Background(p.Surface).Border(1, accent.Alpha(0.38)).
		AlignItems(ui.Center).Gap(18).Children(func() {
		ui.Box(c).Size(76, 76).Shrink(0).Center().Children(func() {
			ui.Image(c, heroGraphic.WithDark(p.Dark)).Size(76, 76)
		})

		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
				ui.Text(c, Text(c, titleKey)).FontSize(22).FontWeight(600).TextColor(p.Foreground)
				// Progress pill (>=14px).
				pillBg := accent.Alpha(0.14)
				ui.Row(c.Key("progress-pill")).Shrink(0).Padding(5, 12).Radius(999).
					Background(pillBg).Border(1, accent.Alpha(0.35)).
					AlignItems(ui.Center).Gap(6).Children(func() {
					icon := icons.Shield
					if allDone {
						icon = icons.CircleCheck
					}
					ui.Icon(c, icon).FontSize(16).TextColor(accent)
					ui.Text(c, Text(c, "hostui_perm_progress", "ready", ready, "total", total)).
						FontSize(14).FontWeight(600).FontFeatures("tnum").TextColor(accent).SingleLine()
				})
			})

			ui.Text(c, Text(c, subKey, "app", appName)).
				FontSize(14).TextColor(p.MutedForeground).MaxLines(2)

			// Solid segmented progress bar.
			if total > 0 {
				ui.Row(c.Key("progress-segments")).FillWidth().Gap(6).Padding(2, 0, 0, 0).Children(func() {
					for idx := range total {
						segColor := p.Border
						if idx < ready {
							segColor = p.Success
						}
						ui.Box(c.Key(idx)).Grow(1).Height(6).Radius(999).Background(segColor)
					}
				})
			}
		})
	})
}

func renderPermissionStepsBanner(c *ui.Context, p *theme.Palette, appName string) {
	steps := []struct {
		key     string
		graphic *ui.SVG
		title   string
		desc    string
	}{
		{"step-1", permStepClickSVG, Text(c, "hostui_perm_step1_title"), Text(c, "hostui_perm_step1_desc")},
		{"step-2", permStepToggleSVG, Text(c, "hostui_perm_step2_title"), Text(c, "hostui_perm_step2_desc", "app", appName)},
		{"step-3", permStepLiveSVG, Text(c, "hostui_perm_step3_title"), Text(c, "hostui_perm_step3_desc")},
	}

	ui.Row(c.Key("perm-steps")).FillWidth().Padding(14, 16).Radius(p.RadiusLg).
		Background(p.Muted.Alpha(0.55)).Border(1, p.Border).
		AlignItems(ui.Center).Gap(10).Children(func() {
		for i, step := range steps {
			if i > 0 {
				ui.Icon(c.Key("arrow-"+step.key), icons.ArrowRight).FontSize(16).TextColor(p.MutedForeground).Shrink(0)
			}
			ui.Row(c.Key(step.key)).Grow(1).Basis(0).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(40, 40).Shrink(0).Center().Children(func() {
					ui.Image(c, step.graphic.WithDark(p.Dark)).Size(40, 40)
				})
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, step.title).FontSize(16).FontWeight(600).TextColor(p.Foreground).SingleLine()
					ui.Text(c, step.desc).FontSize(14).TextColor(p.MutedForeground).MaxLines(2)
				})
			})
		}
	})
}

func renderPermissionCard(c *ui.Context, p *theme.Palette, item *PermissionItem, onAuthorize func(permissionflow.Permission)) {
	borderColor := p.Border
	tileBg := p.Muted
	if item.Granted {
		borderColor = p.Success.Alpha(0.45)
		tileBg = p.Success.Alpha(0.12)
	}

	ui.Row(c.Key(string(item.Permission))).FillWidth().Padding(16, 18).Radius(p.RadiusLg).
		Background(p.Surface).Border(1, borderColor).
		AlignItems(ui.Center).Gap(16).Children(func() {
		// Graphic emblem tile.
		ui.Box(c.Key("tile")).Size(52, 52).Shrink(0).Radius(p.RadiusLg).
			Background(tileBg).Border(1, borderColor).Center().Children(func() {
			if item.Graphic != nil {
				ui.Image(c, item.Graphic.WithDark(p.Dark)).Size(36, 36)
			} else {
				ui.Icon(c, icons.Shield).FontSize(24).TextColor(p.Primary)
			}
		})

		// Title + live status badge + 14px explanation.
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, Text(c, item.TitleKey)).FontSize(16).FontWeight(600).TextColor(p.SurfaceForeground).SingleLine()
				renderPermissionStatusPill(c, p, item.Granted)
			})
			ui.Text(c, Text(c, item.DescKey)).FontSize(14).TextColor(p.MutedForeground).MaxLines(2)
		})

		// Action button (>=16px text).
		perm := item.Permission
		if item.Granted {
			ui.Row(c.Key("granted-btn")).Shrink(0).Height(38).PaddingX(14).Radius(p.Radius).
				Background(p.Success.Alpha(0.12)).Border(1, p.Success.Alpha(0.35)).
				AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Icon(c, icons.Check).FontSize(16).TextColor(p.Success)
				ui.Text(c, Text(c, "hostui_perm_action_granted")).FontSize(16).FontWeight(500).TextColor(p.Success).SingleLine()
			})
		} else {
			hostPrimaryButton(c, "auth-"+string(perm), icons.ExternalLink, Text(c, "hostui_perm_action_authorize"), item.Busy, func() {
				if onAuthorize != nil {
					onAuthorize(perm)
				}
			})
		}
	})
}

func renderPermissionStatusPill(c *ui.Context, p *theme.Palette, granted bool) {
	color := p.Warning
	icon := icons.CircleDot
	label := Text(c, "hostui_perm_badge_pending")
	if granted {
		color = p.Success
		icon = icons.CircleCheck
		label = Text(c, "hostui_perm_badge_granted")
	}
	ui.Row(c.Key("badge")).Shrink(0).Padding(3, 10).Radius(999).
		Background(color.Alpha(0.14)).Border(1, color.Alpha(0.35)).
		AlignItems(ui.Center).Gap(5).Children(func() {
		ui.Icon(c, icon).FontSize(14).TextColor(color)
		ui.Text(c, label).FontSize(14).FontWeight(500).TextColor(color).SingleLine()
	})
}

func renderFinderHelperCard(c *ui.Context, p *theme.Palette, appName string, onReveal func()) {
	ui.Row(c.Key("finder-helper")).FillWidth().Padding(14, 18).Radius(p.RadiusLg).
		Background(p.Surface).Border(1, p.Border).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(14).Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Icon(c, icons.FolderOpen).FontSize(20).TextColor(p.Primary).Shrink(0)
			ui.Text(c, Text(c, "hostui_perm_finder_hint", "app", appName)).
				FontSize(14).TextColor(p.MutedForeground).MaxLines(2)
		})
		hostSecondaryButton(c, "reveal-finder", icons.FolderOpen, Text(c, "hostui_perm_reveal_finder"), false, func() {
			if onReveal != nil {
				onReveal()
			}
		})
	})
}

func hostPrimaryButton(c *ui.Context, key string, icon *ui.SVG, label string, disabled bool, onClick func()) ui.Element {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key(key)).Label(label).Disabled(disabled).DimDisabled(false).
		Shrink(0).Height(38).PaddingX(16).Radius(p.Radius).
		Center().Gap(8).Background(p.ButtonPrimary).TextColor(p.OnPrimary).Cursor(ui.CursorPointer)
	switch {
	case disabled && !p.Dark:
		b.Background(p.Active).TextColor(p.MutedForeground.Alpha(0.6)).Cursor(ui.CursorDefault)
	case disabled:
		b.Background(p.ButtonPrimary.Alpha(0.2)).TextColor(p.MutedForeground.Alpha(0.6)).Cursor(ui.CursorDefault)
	case b.Pressed():
		b.Background(p.ButtonPrimaryActive)
	case b.Hovered():
		b.Background(p.ButtonPrimaryHi)
	}
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(16).PassThrough()
		}
		ui.Text(c, label).FontSize(16).FontWeight(500).SingleLine()
	})
}

func hostSecondaryButton(c *ui.Context, key string, icon *ui.SVG, label string, disabled bool, onClick func()) ui.Element {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key(key)).Label(label).Disabled(disabled).
		Shrink(0).Height(38).PaddingX(14).Radius(p.Radius).
		Center().Gap(8).Border(1, p.Border).
		Background(p.ButtonSecondary).TextColor(p.ButtonSecondaryForeground).Cursor(ui.CursorPointer)
	switch {
	case disabled:
		b.Cursor(ui.CursorDefault)
	case b.Pressed():
		b.Background(p.ButtonSecondaryActive)
	case b.Hovered():
		b.Background(p.ButtonSecondaryHover)
	}
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(16).PassThrough()
		}
		ui.Text(c, label).FontSize(16).FontWeight(500).SingleLine()
	})
}

// PermissionController manages live permission checks, polling, and the native guide window.
type PermissionController struct {
	ctx          context.Context
	probe        PermissionProbe
	appName      string
	onChange     func(ready, total int)
	onVisibility func()

	mu       sync.Mutex
	model    PermissionGuideModel
	win      *mygo.Window
	pollStop context.CancelFunc
}

// NewPermissionController constructs a PermissionController for standalone Host.
func NewPermissionController(ctx context.Context, appName string, probe PermissionProbe, onChange func(ready, total int), onVisibility func()) *PermissionController {
	pc := &PermissionController{
		ctx:          ctx,
		probe:        probe,
		appName:      appName,
		onChange:     onChange,
		onVisibility: onVisibility,
		model: PermissionGuideModel{
			AppName: appName,
			Items:   DefaultPermissionItems(),
		},
	}
	pc.model.OnAuthorize = pc.authorize
	pc.model.OnRevealApp = pc.revealApp
	pc.model.OnRecheck = func() { go pc.Refresh() }
	pc.model.OnClose = pc.Hide
	return pc
}

// Supported reports whether permission checks apply on the current platform.
func (pc *PermissionController) Supported() bool {
	return pc != nil && pc.probe.Supported()
}

// Counts returns the latest (ready, total) permission counts.
func (pc *PermissionController) Counts() (int, int) {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	return pc.model.Counts()
}

// Refresh checks all permissions off the UI thread and returns (ready, total).
func (pc *PermissionController) Refresh() (int, int) {
	if !pc.Supported() || pc.probe.Check == nil {
		return 0, 0
	}
	pc.mu.Lock()
	perms := make([]permissionflow.Permission, len(pc.model.Items))
	for i, item := range pc.model.Items {
		perms[i] = item.Permission
	}
	pc.model.Checking = true
	win := pc.win
	pc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Invalidate()
	}

	granted := make([]bool, len(perms))
	for i, perm := range perms {
		status, err := pc.probe.Check(perm)
		granted[i] = err == nil && status == permissionflow.Granted
	}

	pc.mu.Lock()
	for i := range pc.model.Items {
		pc.model.Items[i].Granted = granted[i]
	}
	pc.model.Checking = false
	ready, total := pc.model.Counts()
	win = pc.win
	pc.mu.Unlock()

	if pc.onChange != nil {
		pc.onChange(ready, total)
	}
	if win != nil && !win.IsDestroyed() {
		win.Invalidate()
	}
	return ready, total
}

// IsVisible reports whether the Permission Guide Window is currently open and visible.
func (pc *PermissionController) IsVisible() bool {
	pc.mu.Lock()
	win := pc.win
	pc.mu.Unlock()
	return win != nil && !win.IsDestroyed() && win.IsVisible()
}

// Show opens or raises the Permission Guide Window on the main UI thread.
func (pc *PermissionController) Show(lang string) {
	if !pc.Supported() {
		return
	}
	pc.mu.Lock()
	win := pc.win
	pc.mu.Unlock()

	title := TextIn(lang, "hostui_perm_window_title", "app", pc.appName)
	if win != nil && !win.IsDestroyed() {
		win.SetTitle(title)
		win.Show()
		win.Focus()
		win.Invalidate()
		pc.startPolling()
		if pc.onVisibility != nil {
			pc.onVisibility()
		}
		return
	}

	created := mygo.NewWindow(mygo.WindowOptions{
		Title:          title,
		Width:          720,
		Height:         660,
		MinWidth:       640,
		MinHeight:      560,
		UseContentSize: true,
		Content: ui.View(func(c *ui.Context) {
			pc.mu.Lock()
			snapshot := pc.model
			snapshot.Items = append([]PermissionItem(nil), pc.model.Items...)
			pc.mu.Unlock()
			RenderPermissionGuide(c, &snapshot)
		}),
	})
	created.OnClose(func(e *mygo.CloseEvent) {
		if pc.ctx.Err() == nil {
			e.PreventDefault()
			pc.Hide()
		}
	})
	created.OnClosed(func() {
		pc.stopPolling()
		pc.mu.Lock()
		if pc.win == created {
			pc.win = nil
		}
		pc.mu.Unlock()
		if pc.onVisibility != nil {
			pc.onVisibility()
		}
	})

	pc.mu.Lock()
	pc.win = created
	pc.mu.Unlock()
	created.Show()
	created.Focus()
	pc.startPolling()
	if pc.onVisibility != nil {
		pc.onVisibility()
	}
	go pc.Refresh()
}

// Hide hides the Permission Guide Window and pauses background polling.
func (pc *PermissionController) Hide() {
	pc.stopPolling()
	pc.mu.Lock()
	win := pc.win
	pc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Hide()
	}
	if pc.onVisibility != nil {
		pc.onVisibility()
	}
}

// Destroy closes the Permission Guide Window during Host shutdown.
func (pc *PermissionController) Destroy() {
	pc.stopPolling()
	pc.mu.Lock()
	win := pc.win
	pc.win = nil
	pc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Destroy()
	}
}

func (pc *PermissionController) startPolling() {
	pc.mu.Lock()
	if pc.pollStop != nil {
		pc.mu.Unlock()
		return
	}
	pollCtx, cancel := context.WithCancel(pc.ctx)
	pc.pollStop = cancel
	pc.mu.Unlock()

	go func() {
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				pc.Refresh()
			}
		}
	}()
}

func (pc *PermissionController) stopPolling() {
	pc.mu.Lock()
	cancel := pc.pollStop
	pc.pollStop = nil
	pc.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (pc *PermissionController) authorize(perm permissionflow.Permission) {
	if pc.probe.Authorize == nil {
		return
	}
	pc.mu.Lock()
	for i := range pc.model.Items {
		if pc.model.Items[i].Permission == perm {
			if pc.model.Items[i].Busy {
				pc.mu.Unlock()
				return
			}
			pc.model.Items[i].Busy = true
		}
	}
	win := pc.win
	pc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Invalidate()
	}

	go func() {
		authCtx, cancel := context.WithTimeout(pc.ctx, 2*time.Minute)
		defer cancel()
		_, _ = pc.probe.Authorize(authCtx, perm)
		pc.mu.Lock()
		for i := range pc.model.Items {
			if pc.model.Items[i].Permission == perm {
				pc.model.Items[i].Busy = false
			}
		}
		pc.mu.Unlock()
		pc.Refresh()
	}()
}

func (pc *PermissionController) revealApp() {
	if pc.probe.RevealApp == nil {
		return
	}
	target := AppRevealTarget(pc.probe.Executable)
	go func() {
		_ = pc.probe.RevealApp(target)
	}()
}
