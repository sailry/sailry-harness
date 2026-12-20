package picker

import (
	format "github.com/egoist/mygo/i18n"
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *State) tile(c *ui.Context, e Entry, side, image float32) {
	ui.Dynamic(func() {
		if icon, ok := s.systemImage(c, e, image); ok {
			ui.Image(func() ui.ImageSource { return icon }).Fit(ui.Contain).Style(st.Size(image), st.Shrink(0))
			return
		}
		p := theme.Of(c)
		icon, ink := icons.File, p.MutedForeground
		switch Class(e) {
		case "folder":
			icon, ink = icons.Folder, p.Warning
		case "text":
			icon = icons.FileText
		case "pdf":
			icon, ink = icons.FileText, p.Danger
		case "sheet":
			icon, ink = icons.FileText, p.Success
		case "code":
			icon, ink = icons.FileCode, p.Primary
		case "image":
			icon, ink = icons.FileImage, p.Success
		case "archive":
			icon, ink = icons.Archive, p.Warning
		case "package":
			icon, ink = icons.Package, p.Magenta
		case "audio":
			icon, ink = icons.Volume, p.Danger
		case "video":
			icon, ink = icons.Video, p.Danger
		}

		ui.Box().Style(st.Size(side), st.Shrink(0), st.Align(st.Center), st.Justify(st.Center)).Children(func() { ui.Icon(icon).Style(st.FontSize(side), st.TextColor(ink)) })
	})
}

// modified is an entry's modification time as the list shows it, and in full
// as its tooltip does: today's and yesterday's with the time of day, any
// other as a date, a dash for none. The frame's language writes the dates,
// and the desktop's hour cycle the times.
func (s *State) modified(c *ui.Context, e Entry) (short, full string) {
	now := c.Now()
	if s.o.Preview {
		now = CatalogNow
	}
	locale, cycle := i18n.Match(c.Locale()), c.Region().Get().HourCycle
	at := e.Modified.In(now.Location())
	clock := func() string {
		return format.FormatDate(locale, at, format.DateOptions{Skeleton: "jm", HourCycle: cycle})
	}
	switch Day(e.Modified, now) {
	case -1:
		return "—", ""
	case 0:
		short = i18n.T(c, "directory_modified_today", "time", clock())
	case 1:
		short = i18n.T(c, "directory_modified_yesterday", "time", clock())
	default:
		short = format.FormatDate(locale, at, format.DateOptions{Date: format.MediumStyle})
	}
	return short, format.FormatDate(locale, at, format.DateOptions{Date: format.LongStyle, Time: format.MediumStyle, HourCycle: cycle})
}

func (s *State) status(c *ui.Context) {
	text := s.counts(c)
	ui.Text(text).Key("status").Role(ui.RoleStatus).Style(st.FontSize(kit.CaptionFont), st.SingleLine(true), st.Shrink(0), st.TextColor(theme.Of(c).MutedForeground))
}

func (s *State) footer(c *ui.Context, b bindings) {
	p := theme.Of(c)
	paths, icon, text, path := s.summary(c)
	pending, off, reading := b.pending.Get(), b.off.Get(), b.reading.Get()
	ui.Row().Key("footer").Style(st.Width(st.Fill), st.Height(52), st.Shrink(0), st.Padding(0, 12, 0, 16), st.Gap(12), st.Align(st.Center), st.BorderWidth(1, 0, 0, 0), st.BorderColor(p.Border)).Children(func() {
		ui.Row().Key("selection").Style(st.Grow(1), st.Shrink(1), st.MinWidth(0), st.Gap(8), st.Align(st.Center), st.TextColor(p.MutedForeground)).Children(func() {
			if text == "" {
				return
			}
			ui.Icon(icon).Style(st.FontSize(14), st.Shrink(0))
			selected := ui.Text(text).Style(st.FontSize(kit.CaptionFont), st.SingleLine(true), st.Shrink(1), st.MinWidth(0))
			if path != "" {
				kit.Tooltip(c, selected.TruncateMiddle().Style(st.Font("monospace"), st.Ellipsis("…")), path)
			}
		})
		if s.o.Alternate != nil {
			kit.Secondary(c, i18n.T(c, s.o.AlternateLabel)).Key("alternate").Disabled(off || pending).OnClick(func() { alternate := s.o.Alternate; s.Close(); alternate(c) })
		} else if s.loaded {
			s.status(c)
		}
		kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").OnClick(s.Close)
		button := kit.PrimaryBusy(c, i18n.T(c, s.o.Confirm), off || reading || paths == nil, pending).Key("confirm").OnClick(s.confirm)
		if text != "" && paths != nil {
			kit.Tooltip(c, button, text)
		}
	})
}
