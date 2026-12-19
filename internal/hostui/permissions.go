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

// PermissionController manages live permission checks, polling, and the native guide window.
type PermissionController struct {
	ctx          context.Context
	probe        PermissionProbe
	appName      string
	onChange     func(ready, total int)
	onVisibility func()

	updates  windowUpdates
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
	pc.mu.Unlock()
	pc.invalidate()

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
	pc.mu.Unlock()

	if pc.onChange != nil {
		pc.onChange(ready, total)
	}
	pc.invalidate()
	return ready, total
}

func (pc *PermissionController) snapshot() PermissionGuideModel {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	m := pc.model
	m.Items = append([]PermissionItem(nil), m.Items...)
	return m
}

func (pc *PermissionController) invalidate() {
	pc.mu.Lock()
	win := pc.win
	pc.mu.Unlock()
	pc.updates.notify(win)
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
		pc.invalidate()
		pc.startPolling()
		if pc.onVisibility != nil {
			pc.onVisibility()
		}
		return
	}

	created := mygo.NewWindow(mygo.WindowOptions{
		Title:          title,
		Width:          720,
		Height:         740,
		MinWidth:       640,
		MinHeight:      560,
		UseContentSize: true,
		Content:        pc.view(),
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
	pc.mu.Unlock()
	pc.invalidate()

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
