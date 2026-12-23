package settings

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// UpdateState is the app updater's state.
type UpdateState int

const (
	UpdateIdle        UpdateState = iota
	UpdateChecking                // asking the release feed
	UpdateAvailable               // Version can be downloaded
	UpdateDownloading             // Copied of Total, then verifying
	UpdateReady                   // Version is staged; Install restarts
	UpdateInstalling
	UpdateRestarting
	UpdateStopped // installed; Restart is needed
)

// UpdateFailure is the last failure: its message key and the detail Details
// shows.
type UpdateFailure struct{ Key, Detail string }

// Updater is the About page's updater.
type Updater struct {
	Mirrors       []string
	mirrorsOpen   bool
	State         UpdateState
	Version       string // the version available or ready
	Notes         string // Markdown release notes of the selected release
	Copied, Total int64
	Verifying     bool
	Failure       *UpdateFailure
	since         time.Time // when the preview's step began
	deferred      string    // the ready version Later folded
	seen          string    // the found version About has shown
	details       bool      // the failure's details
	shown         UpdateState
	shownFailure  *UpdateFailure
	notesScroll   *ui.ScrollState
}

// UpdateActions are the real updater's actions. Its state arrives in Updater.
type UpdateActions struct {
	Check, Download, Cancel, Install, Restart func()
	MirrorHosts                               []string
}

// Mirror choices are ordered by selection. The signed origin always remains
// available, including when no third-party download is selected.
func (u *Updater) mirrorPicker(c *ui.Context, hosts []string) {
	// Profiles can outlive a mirror or be shared with a different product.
	u.Mirrors = slices.DeleteFunc(u.Mirrors, func(host string) bool { return !slices.Contains(hosts, host) })
	title := i18n.T(c, "updates_mirrors")
	kit.Row(c, "mirrors", title, i18n.T(c, "updates_mirrors_hint"), func() {
		if u.Locked() {
			u.mirrorsOpen = false
		}
		open := bind(&u.mirrorsOpen)
		version := ui.NewSignal(0)
		shown := func() string {
			version.Get()
			if len(u.Mirrors) == 0 {
				return i18n.T(c, "updates_direct")
			}
			if len(u.Mirrors) > 1 {
				return fmt.Sprintf("%s +%d", u.Mirrors[0], len(u.Mirrors)-1)
			}
			return u.Mirrors[0]
		}
		b := ui.ButtonBase().Key("mirror-trigger").Label(title).Disabled(u.Locked()).OnClick(func() { open.Set(!open.Peek()) })
		kit.SelectTrigger(c, b, shown, func() bool { return false }, open.Get).Style(style.Width(192), style.MinWidth(0))
		kit.Popover(c, b, open, func(panel ui.Element) {
			panel.Style(style.Padding(8), style.Gap(12))
			direct := ui.NewSignal(len(u.Mirrors) == 0)
			selected := make([]*ui.Signal[bool], len(hosts))
			ui.Dynamic(func() {
				ui.Checkbox(direct, i18n.T(c, "updates_direct")).Key("direct").OnChange(func() {
					direct.Set(true)
					for _, sel := range selected {
						sel.Set(false)
					}
					u.Mirrors = nil
					version.Set(version.Peek() + 1)
				})
			})
			for i, host := range hosts {
				sel := ui.NewSignal(slices.Contains(u.Mirrors, host))
				selected[i] = sel
				ui.Checkbox(sel, host).Key(host).OnChange(func() {
					if sel.Peek() {
						u.Mirrors = append(u.Mirrors, host)
					} else {
						u.Mirrors = slices.DeleteFunc(u.Mirrors, func(h string) bool { return h == host })
					}
					direct.Set(len(u.Mirrors) == 0)
					version.Set(version.Peek() + 1)
				})
			}
		})
	})
}

// Attention reports a found update About has not shown yet, which the
// rail's Settings and About's entry mark.
func (u *Updater) Attention() bool {
	return (u.State == UpdateAvailable || u.State == UpdateReady) && u.Version != u.seen
}

// Review unfolds the ready row.
func (u *Updater) Review() { u.deferred = "" }

// Locked reports whether the channel cannot change now.
func (u *Updater) Locked() bool {
	switch u.State {
	case UpdateChecking, UpdateDownloading, UpdateInstalling, UpdateRestarting, UpdateStopped:
		return true
	}
	return false
}

// Percent is the download's progress, 100 while verifying.
func (u *Updater) Percent() float64 {
	if u.Verifying || u.Total == 0 {
		if u.Verifying {
			return 100
		}
		return 0
	}
	return float64(u.Copied) / float64(u.Total) * 100
}

// Steps of the preview's updater, on the frame clock.
const (
	checkTime    = 1200 * time.Millisecond
	downloadTime = 3 * time.Second
	verifyTime   = 600 * time.Millisecond
	installTime  = time.Second
)

// advance plays the preview's updater (no feed, download or installer
// runs): a check finds 0.2.0-preview on the stable channel and fails to
// reach the feed on the experience one, so both outcomes show; a download
// copies and verifies, then is ready; installing stops at Restart, which
// would relaunch the app. It reports whether a step is still running.
func (u *Updater) advance(now time.Time, experience bool) bool {
	t := now.Sub(u.since)
	switch u.State {
	case UpdateChecking:
		if t < checkTime {
			return true
		}
		if experience {
			u.State = UpdateIdle
			u.Failure = &UpdateFailure{"updates_network_failed", "The preview does not contact a release feed."}
			return false
		}
		u.State, u.Version = UpdateAvailable, "0.2.0-preview"
	case UpdateDownloading:
		u.Total = 48 << 20
		if t < downloadTime {
			u.Copied = u.Total * int64(t) / int64(downloadTime)
			return true
		}
		u.Copied, u.Verifying = u.Total, true
		if t < downloadTime+verifyTime {
			return true
		}
		u.State, u.Verifying = UpdateReady, false
	case UpdateInstalling:
		if t < installTime {
			return true
		}
		u.State = UpdateStopped
	}
	return false
}

// start begins a step at now.
func (u *Updater) start(s UpdateState, now time.Time) {
	u.State, u.since, u.Failure = s, now, nil
	u.Copied, u.Verifying = 0, false
}

// updates is the About page's Updates group: the channel over one status
// row that carries the state's actions. A download's progress spans the
// row; a ready update states what a restart stops and restarts in place,
// so installing needs no dialog. Later folds the ready row to its action.
func updates(c *ui.Context, m *Model) {
	u := &m.Updater
	// The preview advances on its own timer. Background notifications
	// must neither restart that timer nor replace the controls.
	type step struct {
		state UpdateState
		since time.Time
	}
	ui.DynamicOn(ObserveValue(m, func() step {
		if m.UpdateActions == nil {
			return step{u.State, u.since}
		}
		return step{}
	}), func(s step) {
		if s.state != UpdateChecking && s.state != UpdateDownloading && s.state != UpdateInstalling {
			return
		}
		var tick, cancel func()
		tick = func() {
			if m.UpdateActions != nil || s.state != u.State || s.since != u.since {
				return
			}
			if u.advance(c.Now(), m.Channel == 1) {
				cancel = c.After(50*time.Millisecond, tick)
			}
			m.Refresh()
		}
		cancel = c.After(50*time.Millisecond, tick)
		ui.OnCleanup(func() { cancel() })
	})
	type display struct {
		state                                      UpdateState
		current, version, notes, deferred, product string
		failure                                    UpdateFailure
		failed, verifying, total, live             bool
	}
	visible := ObserveValue(m, func() display {
		d := display{state: u.State, live: m.UpdateActions != nil}
		if u.Failure != nil && (u.State == UpdateIdle || u.State == UpdateAvailable) {
			d.current = m.Version
			d.failure, d.failed, d.product = *u.Failure, true, m.DisplayProductName(c.Locale())
			return d
		}
		switch u.State {
		case UpdateIdle, UpdateChecking:
			d.current = m.Version
		case UpdateAvailable:
			d.current, d.version, d.notes = m.Version, u.Version, u.Notes
		case UpdateDownloading:
			d.version, d.notes = u.Version, u.Notes
			d.verifying, d.total = u.Verifying, !u.Verifying && u.Total > 0
		case UpdateReady:
			d.version = u.Version
			if u.deferred == u.Version {
				d.deferred = u.deferred
			} else {
				d.notes = u.Notes
			}
		default:
			d.version = u.Version
		}
		return d
	})
	hosts := ObserveRows(m, func() []string {
		if actions := m.UpdateActions; actions != nil {
			return actions.MirrorHosts
		}
		return nil
	})
	locked := ObserveValue(m, u.Locked)
	channel := ObserveValue(m, func() int { return m.Channel })
	kit.GroupTitle(c, "updates", func() string { return i18n.T(c, "updates") }, "", nil, func() {
		kit.Card(c, func() {
			ui.Dynamic(func() {
				channel()
				disabled := locked()
				kit.Row(c, "channel", i18n.T(c, "updates_channel"), "", func() {
					Pick(c, "channel", i18n.T(c, "updates_channel"), &m.Channel,
						labels(c, []string{"updates_channel_stable", "updates_channel_experience"}), disabled).OnChange(m.PreferenceChanged).Style(style.Width(192))
				})
			})
			ui.Dynamic(func() {
				if available := hosts(); len(available) > 0 {
					locked()
					u.mirrorPicker(c, available)
				}
			})
			ui.Dynamic(func() {
				visible()
				updateStatus(c, m)
			})
		})
	})
}

func updateStatus(c *ui.Context, m *Model) {
	u := &m.Updater
	p := theme.Of(c)
	name := cmp.Or(m.DisplayProductName(c.Locale()), i18n.T(c, "app"))
	// The real updater reports its own state and toasts in every window.
	live := m.UpdateActions
	if live == nil {
		if u.State != u.shown || u.Failure != u.shownFailure {
			c.Post(func() {
				if m.UpdateActions == nil {
					u.notify(c, name)
				}
			})
		}
	}
	if u.State != UpdateReady || u.Version != u.deferred {
		u.deferred = ""
	}
	if u.Attention() {
		u.seen = u.Version
	}
	// run is an action: the real updater's, or the preview's step.
	run := func(action func(*UpdateActions) func(), preview func()) func() {
		return func() {
			defer m.Refresh()
			if current := m.UpdateActions; current != nil {
				if fn := action(current); live != nil && fn != nil {
					fn()
				}
			} else if live == nil {
				preview()
			}
		}
	}
	check := run(func(a *UpdateActions) func() { return a.Check }, func() { u.start(UpdateChecking, c.Now()) })
	cancel := func() {
		kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").OnClick(run(func(a *UpdateActions) func() { return a.Cancel }, func() { u.start(UpdateIdle, c.Now()) }))
	}
	busy := func(label string) { kit.SecondaryBusy(c, label, true).Key("busy") }
	mark := func(icon *ui.SVG, color style.Color) func() {
		return func() {
			ui.Box().Key("badge").Style(style.Size(32, 32), style.Radius(8), style.Background(color.Alpha(0.12)), style.Align(style.Center), style.Justify(style.Center), style.Shrink(0)).Children(func() {
				ui.Icon(icon).Style(style.FontSize(16), style.TextColor(color))
			})
		}
	}
	releaseNotes := func() {
		notes := strings.TrimSpace(u.Notes)
		if notes == "" {
			return
		}
		ui.Column().Key("release-notes").Style(style.Width(style.Fill), style.Gap(8), style.Padding(12, 14), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Muted.Alpha(0.45))).Children(func() {
			ui.Row().Key("notes-head").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Icon(icons.FileText).Style(style.FontSize(14), style.TextColor(p.HeadingInk()))
				ui.Text(i18n.T(c, "updates_release_notes")).Style(style.FontSize(kit.RowFont), style.TextColor(p.HeadingInk()), style.SingleLine(true))
			})
			if u.notesScroll == nil {
				u.notesScroll = ui.NewScrollState()
			}
			ui.ScrollView().Key("notes-scroll").Style(style.MaxHeight(260), style.Width(style.Fill)).TrackScroll(u.notesScroll).Children(func() {
				kit.Markdown(c, notes, kit.MarkdownProps{}).Key("notes-md")
			})
		})
	}
	// row is the status: an optional mark, a single-line title (with an
	// optional inline version pill or a secondary detail line), the actions,
	// and what spans the row below it.
	row := func(lead func(), title, badge, description string, actions, below func()) {
		ui.Column().Key("status").Style(style.Padding(kit.RowPad, 0), style.Gap(12), style.MinHeight(kit.RowMinHeight)).Children(func() {
			ui.Row().Style(style.Gap(16), style.MinHeight(kit.RowMinHeight-2*kit.RowPad), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
					if lead != nil {
						lead()
					}
					if u.State == UpdateDownloading && u.Total > 0 && !u.Verifying {
						ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
							ui.Text(title).Style(style.FontSize(kit.RowFont))
							ui.Text(ObserveValue(m, func() string {
								return fmt.Sprintf("%s / %s · %.0f%%", megabytes(u.Copied), megabytes(u.Total), u.Percent())
							})).Style(style.FontSize(kit.RowFont), style.TextColor(p.Description()))
						})
					} else if description != "" {
						kit.RowText(c, title, description).Style(style.Grow(1), style.Shrink(1))
					} else {
						ui.Row().Key("headline").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Text(title).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
							if strings.TrimSpace(badge) != "" {
								ui.Row().Key("ver-pill").Style(style.Height(22), style.PaddingX(8), style.Radius(999), style.Background(p.Secondary), style.Align(style.Center), style.Shrink(0)).Children(func() {
									ui.Text(badge).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.TextColor(p.MutedForeground), style.SingleLine(true))
								})
							}
						})
					}
				})
				if actions != nil {
					ui.Row().Style(style.Shrink(0), style.Gap(8)).Children(actions)
				}
			})
			if below != nil {
				below()
			}
		})
	}
	details := bind(&u.details)
	version := u.Version
	switch {
	case u.Failure != nil && (u.State == UpdateIdle || u.State == UpdateAvailable):
		row(mark(icons.TriangleAlert, p.Danger), i18n.T(c, u.Failure.Key, "app", name), m.Version, "", func() {
			kit.Secondary(c, i18n.T(c, "updates_details")).Key("details").OnClick(func() { details.Set(true) })
			kit.Secondary(c, i18n.T(c, "updates_check")).Key("check").OnClick(check)
		}, nil)
	case u.State == UpdateIdle:
		row(nil, i18n.T(c, "updates_version"), m.Version, "", func() {
			kit.Secondary(c, i18n.T(c, "updates_check")).Key("check").OnClick(check)
		}, nil)
	case u.State == UpdateChecking:
		row(nil, i18n.T(c, "updates_checking"), m.Version, "", cancel, nil)
	case u.State == UpdateAvailable:
		row(mark(icons.Download, p.Info), i18n.T(c, "updates_available", "version", version), m.Version, "", func() {
			IconButton(c, "download", nil, i18n.T(c, "updates_download"), true, false).
				OnClick(run(func(a *UpdateActions) func() { return a.Download }, func() { u.start(UpdateDownloading, c.Now()) }))
		}, releaseNotes)
	case u.State == UpdateDownloading:
		title := i18n.T(c, "updates_downloading", "version", version)
		if u.Verifying {
			title = i18n.T(c, "updates_verifying")
		}
		row(mark(icons.Download, p.Info), title, "", "", cancel, func() {
			v := ObserveValue(m, func() float64 {
				if u.Verifying {
					return -1
				}
				return u.Percent() / 100
			})
			ui.ProgressBar(v).Key("bar").Style(style.Width(style.Fill), style.Height(6)).Label(title)
			releaseNotes()
		})
	case u.State == UpdateReady:
		restart := func() {
			IconButton(c, "install", nil, i18n.T(c, "updates_restart_now"), true, false).
				OnClick(run(func(a *UpdateActions) func() { return a.Install }, func() { u.start(UpdateInstalling, c.Now()) }))
		}
		if u.deferred == version {
			row(mark(icons.CircleCheck, p.Success), i18n.T(c, "updates_ready_now", "version", version), "", "", restart, nil)
			break
		}
		row(mark(icons.CircleCheck, p.Success), i18n.T(c, "updates_ready_now", "version", version), "", i18n.T(c, "updates_restart_description"), func() {
			kit.Secondary(c, i18n.T(c, "updates_later")).Key("later").OnClick(func() { u.deferred = version; m.Refresh() })
			restart()
		}, releaseNotes)
	case u.State == UpdateInstalling:
		row(nil, i18n.T(c, "updates_installing"), version, "", func() { busy(i18n.T(c, "updates_installing")) }, nil)
	case u.State == UpdateRestarting:
		row(nil, i18n.T(c, "updates_restarting"), version, "", func() { busy(i18n.T(c, "updates_restarting")) }, nil)
	case u.State == UpdateStopped:
		// Relaunching leaves the preview.
		row(mark(icons.CircleCheck, p.Success), i18n.T(c, "updates_restart_needed"), version, "", func() {
			IconButton(c, "restart", nil, i18n.T(c, "updates_restart"), true, false).OnClick(run(func(a *UpdateActions) func() { return a.Restart }, func() { notice(c) }))
		}, nil)
	}
	if u.Failure != nil && (u.State == UpdateIdle || u.State == UpdateAvailable) {
		kit.Details(c, details, i18n.T(c, "updates_details"), "", u.Failure.Detail)
	}
}

// megabytes is a byte count in MB with one decimal.
func megabytes(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/(1<<20)) }

// notify reports the updater's latest outcome once.
func (u *Updater) notify(c *ui.Context, name string) {
	if u.State == UpdateReady && u.shown != UpdateReady {
		version := u.Version
		kit.Toast(c, kit.Done, i18n.T(c, "updates_ready", "version", version))
	}
	if f := u.Failure; f != nil && f != u.shownFailure {
		kit.Toast(c, kit.Failed, i18n.T(c, f.Key, "app", name))
	}
	u.shown, u.shownFailure = u.State, u.Failure
}
