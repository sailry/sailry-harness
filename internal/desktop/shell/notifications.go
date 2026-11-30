package shell

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// NoticeHeading is the heading a package gave its notice, in a language, ""
// when it gave none: a reminder says Reminder above its own title. System
// notices keep the application's headings.
func NoticeHeading(n *viewmodel.Notice, language string) string {
	if n.Presentation == nil {
		return ""
	}
	if n.Details != nil {
		switch n.Details.Kind {
		case "power", "diagnostic", "system":
			return ""
		}
	}
	if heading := n.Presentation.Locales[language]; heading != "" {
		return heading
	}
	return n.Presentation.Heading
}

// noticeTitle names a notice in the bell and the centre: its own title, and a
// notice without one by its package's heading before the generic fallback.
func noticeTitle(c *ui.Context, n *viewmodel.Notice) string {
	if strings.TrimSpace(n.Title) == "" {
		if heading := NoticeHeading(n, i18n.Match(c.Locale())); heading != "" {
			return heading
		}
	}
	if n.TitleKey != "" {
		return i18n.T(c, n.TitleKey)
	}
	return n.Title
}

// noticeSource names the host a notice came from.
func (a *App) noticeSource(c *ui.Context, n *viewmodel.Notice) string {
	if a.Data.Workspace != nil {
		for _, host := range a.Data.Workspace.Hosts {
			if host.ID == n.Node {
				return a.hostName(c, host.Name)
			}
		}
	}
	return a.hostName(c, n.Host)
}

func (a *App) noticeIDs(read bool) []string {
	var ids []string
	for _, n := range a.Data.Notices {
		if n.Read == read {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// notificationCenter is the bell's notices as one card of rows, newest
// first, under the All and Unread filter and the bell's two actions.
func (a *App) notificationCenter(c *ui.Context) {
	kit.Page(c, "notification-center", i18n.T(c, "notification_center"), "", func() {
		ui.Row(c.Key("toolbar")).Gap(8).Children(func() {
			kit.Segmented(c, "filter", &a.noticeTab, []string{i18n.T(c, "notification_all"), i18n.T(c, "notification_unread")}, kit.SegmentedProps{})
			ui.Spacer(c)
			kit.Secondary(c.Key("read"), i18n.T(c, "notifications_read_all")).Disabled(len(a.noticeIDs(false)) == 0).OnClick(func() {
				a.readNotices()
			})
			kit.Secondary(c.Key("delete"), i18n.T(c, "notification_delete_read")).Disabled(len(a.noticeIDs(true)) == 0).OnClick(func() {
				a.dismissRead()
			})
		})
		var shown []*viewmodel.Notice
		for _, n := range SortNotices(a.Data.Notices) {
			// The notice open stays under Unread though opening it read it.
			if a.noticeTab == 1 && n.Read && a.noticeDetail != n.ID {
				continue
			}
			shown = append(shown, n)
		}
		if len(shown) == 0 {
			kit.Result(c, kit.ResultProps{Icon: icons.Bell, Title: i18n.T(c, "notifications_empty"), Card: true})
			return
		}
		kit.Card(c.Key("list"), func() {
			for _, n := range shown {
				kit.Bleed(c, n.ID, func() {
					// An open notice's row and details share one fill, so they
					// read as one item.
					expanded := a.noticeDetail == n.ID
					item := ui.Column(c.Key("item")).Margin(0, -16)
					if expanded {
						item.Background(theme.Of(c).Hover)
					}
					item.Children(func() {
						a.notificationRow(c, n, expanded)
						if expanded {
							a.notificationDetails(c, n)
						}
					})
				})
			}
		})
	})
}

// notificationRow is a notice in the centre's card, at the row metrics: the
// kind's glyph in a tinted circle, the title (medium while unread) with its
// age at the line's end over its message on one muted line, then the unread
// dot and the quiet actions. A notice without a message, and the open one,
// whose message is whole in its details, has its kind and host on that line.
// The row's box fills to the card's edges under the pointer, whichever part
// it is over. The button that opens the notice's details takes all of it
// before the actions, which are its siblings: MyGo does not expose a button
// built inside a button to assistive technology.
func (a *App) notificationRow(c *ui.Context, n *viewmodel.Notice, expanded bool) {
	p := theme.Of(c)
	title := noticeTitle(c, n)
	glyph, color, kind := noticeLook(p, n.Kind)
	line := strings.Join(strings.Fields(n.Message), " ")
	metaLine := line == "" || expanded
	row := ui.Row(c.Key("row")).PaddingEnd(12).Gap(8).AlignItems(ui.Center).TextColor(p.SurfaceForeground)
	if row.Hovered() && !expanded {
		row.Background(p.Hover)
	}
	row.Children(func() {
		ui.ButtonBase(c.Key("details")).Label(title).Expanded(expanded).Grow(1).Shrink(1).MinWidth(0).Padding(kit.RowPad, 0, kit.RowPad, 16).
			Gap(kit.RowIconGap).MinHeight(kit.RowMinHeight).Justify(ui.Start).Cursor(ui.CursorPointer).Children(func() {
			ui.Row(c.Key("lead")).Size(noticeLead, noticeLead).Shrink(0).Radius(noticeLead / 2).Center().Background(color.Alpha(0.14)).Children(func() {
				ui.Icon(c, glyph).FontSize(16).TextColor(color)
			})
			ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
				ui.Row(c.Key("title")).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(kit.RowFont).TextColor(p.Foreground).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
					if !expanded && !n.Time.IsZero() {
						ui.Text(c, a.noticeAge(c, n)).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().Shrink(0).TextColor(p.MutedForeground)
					}
				})
				if metaLine {
					ui.Row(c.Key("meta")).Gap(8).AlignItems(ui.Center).Children(func() {
						kit.Tags(c.Key("tags"), i18n.T(c, kind), a.noticeSource(c, n))
						if expanded && !n.Time.IsZero() {
							ui.Text(c.Key("age"), a.noticeAge(c, n)).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().Shrink(0).TextColor(p.MutedForeground)
						}
					})
				} else {
					ui.Text(c, line).FontSize(kit.RowFont).SingleLine().Ellipsis("…").TextColor(p.Description())
				}
			})
		}).OnClick(func() {
			if expanded {
				a.noticeDetail = ""
				return
			}
			a.noticeDetail = n.ID
			a.readNotice(n)
		})
		ui.Row(c.Key("actions")).Shrink(0).Gap(2).AlignItems(ui.Center).Children(func() {
			// The dot's room stays when read, so the actions line up.
			dot := ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Margin(0, 4)
			if !n.Read {
				dot.Background(p.Primary)
			}
			canOpenTarget := a.CanOpenNoticeTarget(n)
			canOpenSession := n.Session != "" && a.Data.Find(n.Session) != nil
			if canOpenTarget || canOpenSession {
				openLabel := i18n.T(c, "notification_open_conversation")
				if canOpenTarget {
					if def := a.nativePage(Page(n.Target.Page)); def != nil && def.Feature.Label != "" {
						openLabel = i18n.T(c, def.Feature.Label)
					} else {
						openLabel = title
					}
				}
				kit.IconButton(c.Key("open"), icons.ChevronRight, openLabel, 28, false).TextColor(p.MutedForeground).OnClick(func() {
					a.readNotice(n)
					if canOpenTarget && a.OpenNoticeTarget(c, n) {
						return
					}
					if canOpenSession {
						a.selectConversation(n.Session)
					}
				})
			} else {
				// Its room stays too, so the dots line up.
				ui.Box(c.Key("open")).Size(28, 28).Shrink(0)
			}
			kit.IconButton(c.Key("dismiss"), icons.Trash, i18n.T(c, "settings_delete"), 28, false).TextColor(p.MutedForeground).OnClick(func() {
				a.dismissNotice(n)
			})
		})
	})
}

// notificationDetails is an open notice's text, facts and report under its
// row, in line with the row's title. The facts are muted labels before
// their values on one line, without those the row's line already shows: the
// kind and the host, and the conversation when it is the title. The report
// is folded under Technical details, a tinted code block that scrolls past
// reportHeight, with Copy at its header's end. The details start under the
// row's title.
func (a *App) notificationDetails(c *ui.Context, n *viewmodel.Notice) {
	p := theme.Of(c)
	body := ui.Column(c.Key("body")).Padding(0, 16, 14, 16+noticeLead+kit.RowIconGap).Gap(10)
	report := ui.Local(body, "report", func() bool { return false })
	body.Children(func() {
		_, _, kind := noticeLook(p, n.Kind)
		var facts [][2]string
		if !n.Time.IsZero() {
			facts = append(facts, [2]string{i18n.T(c, "notification_time"), n.Time.Local().Format("2006-01-02 15:04:05")})
		}
		if n.Session != "" {
			title := n.Session
			if cv := a.Data.Find(n.Session); cv != nil {
				title = cv.Title
			}
			if title != noticeTitle(c, n) {
				facts = append(facts, [2]string{i18n.T(c, "settings_conversation"), title})
			}
		}
		conflictNote := ""
		if n.Details != nil {
			if n.Details.Kind == "personal_kv_conflict" {
				conflictNote = i18n.T(c, "personal_kv_conflict_description")
			}
			switch value := n.Details.Data.(type) {
			case *protocol.NotificationDetailsTask:
				if result := i18n.T(c, statusKey(value.Status)); result != i18n.T(c, kind) {
					facts = append(facts, [2]string{i18n.T(c, "notification_result"), result})
				}
				if value.StartedMs != nil && value.FinishedMs != nil {
					facts = append(facts, [2]string{i18n.T(c, "notification_duration"), i18n.T(c, "notification_seconds", "count", max(0, (*value.FinishedMs-*value.StartedMs)/int64(time.Second/time.Millisecond)))})
				}
			case *protocol.NotificationDetailsPowerPayload:
				facts = append(facts, [2]string{i18n.T(c, "notification_exit_code"), fmt.Sprint(value.Code)})
			}
		}
		hasText := n.Message != "" || n.DetailText != "" || conflictNote != ""
		if hasText || len(facts) > 0 {
			ui.Column(c.Key("card")).FillWidth().Background(p.Muted.Alpha(0.6)).Border(1, p.Border).
				Radius(p.Radius).Padding(12, 14).Gap(10).Children(func() {
				if hasText {
					ui.Column(c.Key("messages")).FillWidth().Gap(6).Children(func() {
						if n.Message != "" {
							ui.Text(c, n.Message).FillWidth().FontSize(kit.RowFont).LineHeight(1.6).TextColor(p.Foreground).Selectable()
						}
						if n.DetailText != "" {
							ui.Text(c, n.DetailText).FillWidth().FontSize(kit.RowFont).LineHeight(1.55).TextColor(p.Description()).Selectable()
						}
						if conflictNote != "" {
							ui.Text(c, conflictNote).FillWidth().FontSize(kit.RowFont).LineHeight(1.55).TextColor(p.Description()).Selectable()
						}
					})
				}
				if hasText && len(facts) > 0 {
					ui.Divider(c.Key("meta-divider")).Background(p.Border)
				}
				if len(facts) > 0 {
					ui.Column(c.Key("facts")).FillWidth().Gap(6).Children(func() {
						for i, fact := range facts {
							ui.Row(c.Key(i)).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
								ui.Text(c, fact[0]).MinWidth(56).FontSize(kit.RowFont).SingleLine().Shrink(0).TextColor(p.MutedForeground)
								ui.Text(c, fact[1]).FontSize(kit.RowFont).FontFeatures("tnum").LineHeight(1.45).Grow(1).Shrink(1).MinWidth(0).Selectable().TextColor(p.SurfaceForeground)
							})
						}
					})
				}
			})
		}
		if n.Report != "" {
			noticeReport(c, n.Report, report)
		}
	})
}

// noticeLead is a notice's glyph circle; reportHeight bounds its open
// report, which scrolls past it.
const (
	noticeLead   = 32
	reportHeight = 240
)

// noticeReport is a notice's technical report, folded while !*open: a
// disclosure header with Copy at its end over the JSON, as code in
// messages looks (kit.CodeBlock).
func noticeReport(c *ui.Context, report string, open *bool) {
	p := theme.Of(c)
	ui.Column(c.Key("report")).Background(p.Muted.Alpha(0.5)).Border(1, p.Border).
		Radius(p.Radius).Clip().Children(func() {
		ui.Row(c.Key("header")).AlignItems(ui.Center).Padding(2, 6, 2, 4).Children(func() {
			label := i18n.T(c, "notification_technical")
			chevron := icons.ChevronRight
			if *open {
				chevron = icons.ChevronDown
			}
			toggle := ui.ButtonBase(c.Key("toggle")).Label(label).Expanded(*open).Grow(1).Height(28).PaddingX(6).Gap(6).
				Justify(ui.Start).Radius(p.Radius).Cursor(ui.CursorPointer).TextColor(p.MutedForeground)
			if toggle.Hovered() {
				toggle.TextColor(p.SurfaceForeground)
			}
			toggle.Children(func() {
				ui.Icon(c, chevron).FontSize(14)
				ui.Text(c, label).FontSize(kit.RowFont).SingleLine()
			}).OnClick(func() { *open = !*open })
			kit.IconButton(c.Key("copy"), icons.Copy, i18n.T(c, "notification_copy_report"), 24, false).TextColor(p.MutedForeground).
				OnClick(func() {
					c.WriteClipboard(report)
					kit.Toast(c, kit.Done, i18n.T(c, "notification_report_copied"))
				})
		})
		if *open {
			ui.Divider(c.Key("divider")).Background(p.Border)
			scroll := ui.Scroll(c.Key("json")).FillWidth().MaxHeight(reportHeight).Padding(6, 0, 8, 4)
			kit.Code(c, scroll, report, kit.CodeOptions{Language: editor.LanguageNamed("json"), Tint: true})
		}
	})
}

func statusKey(status protocol.ConversationStatus) string {
	switch status {
	case protocol.ConversationStatusQueued:
		return "turn_queued"
	case protocol.ConversationStatusRunning:
		return "activity_running"
	case protocol.ConversationStatusStopping:
		return "chat_stopping"
	case protocol.ConversationStatusCompleted:
		return "activity_completed"
	case protocol.ConversationStatusContinued:
		return "turn_continued"
	case protocol.ConversationStatusCancelled:
		return "turn_cancelled"
	case protocol.ConversationStatusInterrupted:
		return "chat_interrupted"
	default:
		return "activity_failed"
	}
}

// The notices' actions go to the Node through the window's hooks. Where
// none is set, and in the demo, whose notices are its own and reach no
// Node, they change the list in memory.

func (a *App) readNotice(n *preview.Notice) {
	if !a.Demo() && a.Hooks.ReadNotice != nil {
		a.Hooks.ReadNotice(n.ID)
		return
	}
	n.Read = true
}

func (a *App) readNotices() {
	if !a.Demo() && a.Hooks.ReadNotices != nil {
		a.Hooks.ReadNotices(a.noticeIDs(false))
		return
	}
	for _, n := range a.Data.Notices {
		n.Read = true
	}
}

func (a *App) dismissRead() {
	if !a.Demo() && a.Hooks.DismissRead != nil {
		a.Hooks.DismissRead(a.noticeIDs(true))
		return
	}
	a.Data.Notices = slices.DeleteFunc(a.Data.Notices, func(n *preview.Notice) bool { return n.Read })
}

func (a *App) dismissNotice(n *preview.Notice) {
	if !a.Demo() && a.Hooks.DismissNotices != nil {
		a.Hooks.DismissNotices([]string{n.ID})
		return
	}
	a.Data.Notices = slices.DeleteFunc(a.Data.Notices, func(x *preview.Notice) bool { return x == n })
	if a.noticeDetail == n.ID {
		a.noticeDetail = ""
	}
}
