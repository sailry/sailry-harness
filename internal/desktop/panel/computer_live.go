package panel

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// ComputerWindow describes one selectable desktop window for live mirroring.
type ComputerWindow struct {
	ID        string
	App       string
	Title     string
	Width     int
	Height    int
	Minimized bool
}

// ComputerSnapshot is the current UI snapshot rendered by the Computer right-sidebar tab.
type ComputerSnapshot struct {
	Generation            uint64
	Available             bool
	Enabled               bool
	Local                 bool
	NeedsScreenPermission bool
	Windows               []ComputerWindow
	SelectedWindowID      string
	SelectedApp           string
	Frame                 *ui.Bitmap
	FrameWidth            int
	FrameHeight           int
	FrameError            string
	WindowGone            bool
	Listing               bool
	AIActive              bool
	AIPaused              bool
	ActionPulseAt         time.Time
	HighlightX            float32
	HighlightY            float32
	HighlightUntil        time.Time
	HighlightUser         bool
}

// ComputerCanvasView holds per-panel zoom and pan state for the Computer mirror canvas.
type ComputerCanvasView struct {
	Zoom     float32
	PanX     float32
	PanY     float32
	WindowID string
	DragDist float32
}

// ComputerActions connects the Computer right-sidebar tab to the live desktop mirror.
type ComputerActions struct {
	Current        func(generation uint64) bool
	State          func() ComputerSnapshot
	RefreshWindows func()
	SelectWindow   func(windowID string)
	ClickAt        func(normX, normY float64)
	FocusWindow    func()
	TogglePause    func()
	OpenSettings   func()
	SetVisible     func(visible bool)
}
