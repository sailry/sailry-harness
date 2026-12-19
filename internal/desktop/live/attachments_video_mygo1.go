//go:build mygo1

package live

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The resolver is called once, before layout. Mount the asynchronous result
// inside the supplied stage, rather than waiting for another conversation build.
func (r *Runtime) resolveConversationVideo(stage ui.Element, session string, file conversation.File) (*ui.VideoPlayer, bool) {
	c := ui.Current()
	visible := stage.InView(ui.InViewOptions{})
	type result struct {
		player *ui.VideoPlayer
		failed bool
	}
	ready := ui.NewSignal(result{})
	ui.Watch(visible.Get, func(inView, _ bool) {
		ready.Set(result{})
		if !inView {
			return
		}
		v := new(inlineVideo)
		ui.OnCleanup(v.close)
		_, failed := r.startInlineVideo(v, session, file, func() { ready.Set(result{v.player, v.failed}) })
		if failed {
			ready.Set(result{failed: true})
		}
	})
	stage.Style(s.Dynamic(func() s.Attr {
		if player := ready.Get().player; player != nil {
			if w, h := player.Size(); w > 0 && h > 0 {
				ratio := float32(w) / float32(h)
				return s.Of(s.MaxWidth(min(426, 240*ratio)), s.AspectRatio(ratio))
			}
		}
		return s.Of(s.MaxWidth(426), s.AspectRatio(float32(426)/240))
	}))
	stage.Children(func() {
		ui.DynamicOn(ready.Get, func(value result) {
			if value.player == nil && !value.failed {
				cover := ui.Box().Style(s.Size(s.Fill))
				kit.GeneratedMediaCover(c, cover, func() bool { return true })
				return
			}
			// The conversation installs a pending cover for a nil initial result.
			// Once resolved, the mounted player owns the loading and error states.
			stage.DrawOver(nil)
			player := value.player
			ui.Show(func() bool { return value.failed || player.Err() != nil }, func() {
				box := ui.Box().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center))
				kit.GeneratedMediaPlaceholder(c, box, icons.Video, i18n.T(c, "artifact_preview_failed"))
			}, func() {
				ui.Video(player).Fit(ui.Contain).Style(s.Size(s.Fill)).PassThrough(true)
				ui.Show(player.Ready, func() {
					hover := ui.NewSignal(false)
					button := ui.ButtonBase().Key("play").Label(file.Name()).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).OnHover(hover.Set).OnClick(func() {
						if player.Playing() {
							player.Pause()
						} else {
							player.Play()
						}
					})
					button.Children(func() {
						ui.Show(func() bool { return !player.Playing() || hover.Get() || button.Focused() }, func() {
							ui.Box().Style(s.Size(40), s.Radius(20), s.Background(func() s.Color { return theme.Of(c).Surface.Alpha(.87) }), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Icon(func() *ui.SVG {
									if player.Playing() {
										return icons.Pause
									}
									return icons.Play
								}).Style(s.FontSize(20), s.TextColor(func() s.Color { return theme.Of(c).Foreground }))
							})
						})
					})
				}, func() {
					cover := ui.Box().Style(s.Position(s.Absolute), s.Size(s.Fill))
					kit.GeneratedMediaCover(c, cover, func() bool { return true })
				})
			})
		})
	})
	return nil, false
}
