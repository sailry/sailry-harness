package settings

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The dialogs' shared pieces: a bordered list, account authorization, buttons
// with icons and destructive confirmation.

// Heights of a modal list's rows.
const (
	rowSingle = 53
	rowDouble = 64
)

// ModalList is a muted heading with a count and, at its end, the list's
// compact add action; then one bordered box of rows apart by dividers, or
// the empty text in a dashed box. The box takes a translucent muted fill so
// its rows read as one group over a frosted dialog. n is the rows' count; action may be nil.
func ModalList(c *ui.Context, key any, heading, count, empty string, n int, rows func(), action func()) {
	p := theme.Of(c)
	ui.Column().Key(key).Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
		if heading != "" || action != nil {
			ui.Row().Key("heading").Style(style.Gap(8), style.MinHeight(24), style.Align(style.Center)).Children(func() {
				ui.Text(heading).Style(style.FontSize(kit.RowFont), style.Shrink(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(p.PopoverForeground))
				if count != "" {
					ui.Text(count).Style(style.FontSize(kit.RowFont), style.Shrink(0), style.TextColor(p.MutedForeground))
				}
				ui.Spacer()
				if action != nil {
					action()
				}
			})
		}
		if n == 0 {
			if empty != "" {
				ui.Text(empty).Style(style.FontSize(kit.RowFont), style.TextAlign(style.Center), style.Padding(16), style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(kit.DashedBorder(p)), style.BorderStyle(style.Dashed), style.Radius(p.RadiusLg), style.TextColor(p.MutedForeground))
			}
			return
		}
		// Clip both axes so the end rows' hover and press fills follow the frame.
		frame := ui.Column().Key("frame").Style(style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.RadiusLg)).Dividers(style.Rule{Width: 1, Color: p.Border}).Style(style.Overflow(style.Clip))
		if !p.Dark && p.Variant == nil {
			kit.CardSurface(c, frame)
		} else {
			frame.Style(style.Background(p.Muted.Alpha(.5)))
		}
		frame.Children(rows)
	})
}

// ListRow holds a modal list row's options.
type ListRow struct {
	Subtitle, Meta string
	Tags           []string // badges after the title
	Leading        func()
	Trailing       func() // independent controls; their clicks do not open the row
	Chevron        bool   // the row navigates
	Selected       *bool  // single selection: the check of the chosen row; nil for none
	Remove         func()
	RemoveLabel    string
	Expanded       *bool  // a disclosure chevron; content shows under the row while true
	Content        func() // the expanded content
	Disabled       bool
	OnClick        func()
}

// Render draws a row with the given title: 53 high, 64 with a subtitle, a ghost
// button of a leading disclosure, the leading slot, a regular title over a
// muted subtitle, a muted meta, then the trailing controls and the mark.
func (r ListRow) Render(c *ui.Context, key any, title string) {
	p := theme.Of(c)
	h := float32(rowSingle)
	if r.Subtitle != "" {
		h = rowDouble
	}
	expanded := ui.NewSignal(r.Expanded != nil && *r.Expanded)
	ui.Column().Key(key).Children(func() {
		// A row with no action is not a button: it takes no hover style.
		var b ui.Element
		if r.OnClick != nil {
			b = kit.GhostLook(c, ui.ButtonBase().Key("row").Label(title).Disabled(r.Disabled), false).Style(style.Radius(0)).OnClick(func() {
				r.OnClick()
				if r.Expanded != nil {
					expanded.Set(*r.Expanded)
				}
			})
		} else {
			b = ui.Row().Key("row").Style(style.Align(style.Center), style.Justify(style.Center), style.TextColor(p.Foreground))
		}
		b.Style(style.Height(h), style.PaddingX(16), style.Gap(12), style.Justify(style.Start), style.Width(style.Fill))
		if r.Disabled {
			b.Style(style.Opacity(0.5))
		}
		b.Children(func() {
			if r.Expanded != nil {
				ui.Dynamic(func() {
					chev := icons.ChevronRight
					if expanded.Get() {
						chev = icons.ChevronDown
					}
					ui.Icon(chev).Style(style.FontSize(14), style.Shrink(0), style.TextColor(p.MutedForeground))
				})
			}
			label := kit.MetaProps{Leading: r.Leading, Title: title, Description: r.Subtitle, DescriptionLines: 1}
			if len(r.Tags) > 0 {
				label.AfterTitle = func() {
					kit.Tags(c, r.Tags...).Style(style.Shrink(0), style.MaxWidth(style.Percent(50)), style.Overflow(style.ClipX))
				}
			}
			kit.Meta(c, label).Key("label").Style(style.Grow(1))
			if r.Meta != "" {
				ui.Text(r.Meta).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(style.Percent(40)), style.Shrink(0), style.TextColor(p.MutedForeground))
			}
			if r.Trailing != nil {
				ui.Row().Key("trailing").Style(style.Shrink(0), style.Gap(4)).Children(r.Trailing)
			}
			switch {
			case r.Chevron:
				ui.Icon(icons.ChevronRight).Style(style.FontSize(16), style.Shrink(0), style.TextColor(p.MutedForeground))
			case r.Selected != nil && *r.Selected:
				ui.Row().Style(style.Size(20, 20), style.Shrink(0), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Primary)).Children(func() {
					ui.Icon(icons.Check).Style(style.FontSize(12), style.TextColor(p.Background))
				})
			case r.Remove != nil:
				kit.Action(c, icons.Close, r.RemoveLabel, r.Disabled).Key("remove").OnClick(r.Remove)
			}
		})
		if r.Expanded != nil && r.Content != nil {
			ui.Show(expanded.Get, func() {
				ui.Column().Key("content").Style(style.Padding(0, 16, 16, 40)).Children(r.Content)
			})
		}
	})
}

// IconButton is a Kit button with a leading icon: primary, or outlined.
func IconButton(c *ui.Context, key any, icon *ui.SVG, label string, primary, disabled bool) ui.Element {
	var b ui.Element
	if primary {
		b = kit.Primary(c, label, disabled).Key(key)
	} else {
		b = kit.SecondaryLook(c, ui.ButtonBase().Key(key).Label(label).Disabled(disabled))
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(style.FontSize(16))
		}
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
	})
}

// Confirm resolves a destructive prompt exactly once, including dismissal.
func Confirm(c *ui.Context, key any, open *bool, title, consequence, action string, answer func(bool)) {
	if !*open {
		return
	}
	kit.AlertDialog(c, ui.NewSignal(true), title, consequence, func(index int) { *open = false; answer(index == 1) }, i18n.T(c, "settings_cancel"), action)
}

// Flow is an account authorization's state.
type Flow int

const (
	FlowStarting Flow = iota // no code or link yet
	FlowDevice               // a code to enter at URL
	FlowBrowser              // a page opened in the browser
	FlowExpired              // the code or link can no longer complete
	FlowFailed               // the attempt stopped; the toast told why
)

// Authorization is an account sign-in shown in the shared dialog: the
// flow, its code and URL, and Callback for a pasted redirect.
type Authorization struct {
	Open       bool
	Title      string
	Flow       Flow
	Code, URL  string
	Expires    string // the device code's time left, "" unknown
	Callback   bool   // the flow takes a pasted code or redirect URL
	Pasted     string
	Busy       bool
	Cancelling bool
	OpenURL    func(string)
	Submit     func(string)
	Retry      func()
	Cancel     func()
}

// AuthorizationDialog is a 48 DIP tile, the title, a hint, the code in cells, a
// status line with a spinner, then the flow's actions over a full-width
// Cancel; 400 wide. refresh restarts the flow, submit takes the pasted
// callback.
func AuthorizationDialog(c *ui.Context, key any, a *Authorization, tile func(), refresh, submit func()) {
	if !a.Open {
		return
	}
	p := theme.Of(c)
	t := func(k string, args ...any) string { return i18n.T(c, k, args...) }
	shown := ui.NewSignal(a.Open)
	ui.Watch(shown.Get, func(open, wasOpen bool) {
		if wasOpen && !open && a.Open && !a.Cancelling {
			if a.Cancel != nil {
				a.Cancel()
			} else {
				a.Open = false
			}
		}
	})
	kit.Dialog(c, shown, func(panel ui.Element) {
		panel.Key(key).Style(style.Width(func() float32 { return DialogWidth(c, 400) })).Label(a.Title)
		ui.Column().Key("authorization").Style(style.Align(style.Center), style.Padding(12, 8, 4, 8)).Children(func() {
			ui.Dynamic(func() {
				ui.Row().Style(style.Size(48, 48), style.Align(style.Center), style.Justify(style.Center)).Children(tile)
				ui.Text(a.Title).Style(style.FontSize(kit.DialogTitleFont), style.SingleLine(true), style.Margin(14, 0, 0, 0))
				hint := ""
				switch {
				case a.Code != "" && a.URL != "" && a.Flow != FlowBrowser && a.Flow != FlowStarting:
					hint = t("authorization_enter_code", "host", host(a.URL))
				case a.URL != "" && a.Flow != FlowStarting && a.Flow != FlowDevice:
					hint = t("authorization_browser")
				}
				if hint != "" {
					ui.Text(hint).Style(style.FontSize(kit.RowFont), style.TextAlign(style.Center), style.Margin(4, 0, 0, 0), style.TextColor(p.MutedForeground))
				}
				if a.Code != "" && a.Flow != FlowBrowser && a.Flow != FlowStarting {
					ui.Row().Key("code").Style(style.Gap(4), style.Margin(22, 0, 0, 0), style.Opacity(map[bool]float32{true: 0.5, false: 1}[a.Flow != FlowDevice])).Children(func() {
						for i, r := range a.Code {
							if r == '-' || r == ' ' {
								ui.Box().Key(i).Style(style.Width(14))
								continue
							}
							ui.Text(string(r)).Key(i).Style(style.Size(28, 38), style.FontSize(kit.PageTitleFont), style.Font("monospace"), style.TextAlign(style.Center), style.Padding(8, 0), style.BorderWidth(1), style.BorderColor(p.Border), style.Radius(p.Radius), style.Background(p.Background))
						}
						kit.Action(c, icons.Copy, t("authorization_copy_code"), false).Key("copy").OnClick(func() {
							c.WriteClipboard(a.Code)
							kit.Copied(c)
						})
					})
				}
				status, spin, warn := "", false, false
				switch a.Flow {
				case FlowStarting:
					status, spin = t("authorization_starting"), true
				case FlowDevice:
					status, spin = t("authorization_waiting"), true
					if a.Expires != "" {
						status = t("authorization_waiting_time", "time", a.Expires)
					}
				case FlowBrowser:
					status, spin = t("authorization_waiting"), true
				case FlowExpired:
					status, warn = t("authorization_link_expired"), true
					if a.Code != "" {
						status = t("authorization_code_expired")
					}
				}
				if status != "" {
					ui.Row().Key("status").Style(style.Height(20), style.Gap(6), style.Margin(16, 0, 0, 0)).Children(func() {
						if spin {
							kit.Busy(c)
						}
						col := p.MutedForeground
						if warn {
							col = p.Warning
						}
						ui.Text(status).Style(style.FontSize(kit.RowFont), style.TextColor(col))
					})
				}
				callback := a.Callback && a.Flow == FlowBrowser && !a.Busy && !a.Cancelling
				if callback {
					ui.Row().Key("callback").Style(style.Gap(8), style.Width(style.Fill), style.Margin(16, 0, 0, 0)).Children(func() {
						textInput(&a.Pasted).Key("pasted").Label(t("provider_login_callback")).
							Placeholder(t("provider_login_callback_placeholder")).Style(style.Grow(1))
						kit.Primary(c, t("provider_login_continue"), false).Key("continue").
							Children(func() { ui.Text(t("provider_login_continue")).Style(style.FontSize(kit.RowFont)) }).OnClick(submit)
					})
				}
				open := func() {
					if a.OpenURL != nil {
						a.OpenURL(a.URL)
					} else {
						notice(c)
					}
				}
				var secondary, primary string
				var onSecondary, onPrimary func()
				switch a.Flow {
				case FlowDevice:
					primary, onPrimary = "authorization_open", open
				case FlowBrowser:
					secondary, onSecondary = "authorization_copy_link", func() {
						c.WriteClipboard(a.URL)
						kit.Copied(c)
					}
					primary, onPrimary = "authorization_reopen", open
				case FlowExpired:
					primary, onPrimary = "authorization_refresh", refresh
				case FlowFailed:
					primary, onPrimary = "authorization_retry", refresh
				}
				actions := primary != ""
				if actions {
					ui.Row().Key("actions").Style(style.Gap(8), style.Width(style.Fill), style.Margin(22, 0, 0, 0)).Children(func() {
						if secondary != "" {
							kit.Secondary(c, t(secondary)).Key("secondary").Style(style.Grow(1)).Disabled(a.Cancelling).OnClick(onSecondary)
						}
						if !callback {
							kit.Primary(c, t(primary), a.Busy || a.Cancelling).Key("primary").Style(style.Grow(1)).
								Children(func() { ui.Text(t(primary)).Style(style.FontSize(kit.RowFont)) }).OnClick(onPrimary)
						} else {
							kit.Secondary(c, t(primary)).Key("primary").Style(style.Grow(1)).Disabled(a.Busy || a.Cancelling).OnClick(onPrimary)
						}
					})
				}
				gap := float32(22)
				if actions {
					gap = 8
				}
				kit.Secondary(c, t("authorization_cancel")).Key("cancel").Style(style.Width(style.Fill), style.Margin(gap, 0, 0, 0)).Disabled(a.Cancelling).
					OnClick(func() { shown.Set(false) })
			})
		})
	})
}

// host is a URL's host name, for the code hint.
func host(url string) string {
	_, s, ok := strings.Cut(url, "://")
	if !ok {
		s = url
	}
	s, _, _ = strings.Cut(s, "/")
	return s
}
