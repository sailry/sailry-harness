package conversation

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *State) videoRow(c *ui.Context, files []File, actions Actions) {
	kit.GeneratedMediaRow(c, "video", len(files), func(c *ui.Context, i int) {
		f := files[i]
		p := theme.Of(c)
		const width = 426
		stage := kit.GeneratedMediaStage(c, width, 240).Style(style.Background(p.Muted))
		session := s.renderSession
		player, failed := s.resolveVideo(stage, session, f)
		if failed {
			kit.GeneratedMediaPlaceholder(c, stage, icons.Video, i18n.T(c, "artifact_preview_failed"))
		} else {
			if player != nil {
				stage.Style(style.Dynamic(func() style.Attr {
					if w, h := player.Size(); w > 0 && h > 0 {
						ratio := float32(w) / float32(h)
						return style.Of(style.MaxWidth(min(width, 240*ratio)), style.AspectRatio(ratio))
					}
					return style.Of(style.MaxWidth(width), style.AspectRatio(float32(width)/240))
				}))
				stage.Children(func() {
					ui.Show(func() bool { return player.Err() != nil }, func() {
						ui.Dynamic(func() {
							kit.GeneratedMediaPlaceholder(c, ui.Box().Style(style.Size(style.Fill), style.Align(style.Center), style.Justify(style.Center)), icons.Video, i18n.T(c, "artifact_preview_failed"))
						})
					}, func() {
						ui.Video(player).Fit(ui.Contain).Style(style.Size(style.Fill)).PassThrough(true)
						ui.Show(player.Ready, func() {
							VideoControl(c, player, f.Name())
						})
					})
				})
			}
			kit.GeneratedMediaCover(c, stage, func() bool { return player == nil || player.Err() == nil && !player.Ready() })
		}
		ui.Row().Style(style.Width(style.Fill), style.MaxWidth(width), style.MinWidth(0), style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.Text(f.Name()).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			kit.IconButton(c, icons.ExternalLink, i18n.T(c, "files_open_system"), 28, false).OnClick(func() { actions.FileAction(f, OpenExternal) })
			kit.MenuButton(c, "video-"+f.ID, func(b ui.Element) {
				kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
			}, func(m *kit.Menu) {
				if m.Item(i18n.T(c, revealKey())).Chosen() {
					actions.FileAction(f, Reveal)
				}
				if m.Item(i18n.T(c, "files_download")).Chosen() {
					actions.FileAction(f, Download)
				}
			}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
		})
	})
}

// VideoControl keeps the playback button mounted as frames arrive. Both
// synchronous previews and the live resolver use the same player state.
func VideoControl(c *ui.Context, player *ui.VideoPlayer, label string) {
	hover := ui.NewSignal(false)
	button := ui.ButtonBase().Key("play").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Size(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(label).OnHover(hover.Set).OnClick(func() {
		if player.Playing() {
			player.Pause()
		} else {
			player.Play()
		}
	})
	button.Children(func() {
		ui.Show(func() bool { return !player.IsPlaying() || hover.Get() || button.Focused() }, func() {
			ui.Box().Style(style.Size(40), style.Radius(20), style.Background(func() style.Color { return theme.Of(c).Surface.Alpha(.87) }), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(func() *ui.SVG {
					if player.IsPlaying() {
						return icons.Pause
					}
					return icons.Play
				}).Style(style.FontSize(20), style.TextColor(func() style.Color { return theme.Of(c).Foreground }))
			})
		})

	})
}
