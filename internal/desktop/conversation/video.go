package conversation

import (
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// VideoResolver owns playback and returns a failure flag for the file fallback.
type VideoResolver func(stage ui.Element, session string, file File) (player *ui.VideoPlayer, failed bool)

func videoBlock(b Block) bool {
	if b.Kind != FilesBlock || len(b.Files) == 0 {
		return false
	}
	for _, f := range b.Files {
		if f.Document {
			return false
		}
		mime, _, _ := strings.Cut(f.Mime, ";")
		switch strings.ToLower(strings.TrimSpace(mime)) {
		case "video/mp4", "video/webm", "video/quicktime":
		case "", "application/octet-stream":
			switch strings.ToLower(path.Ext(f.Path)) {
			case ".mp4", ".m4v", ".webm", ".mov":
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (s *State) videoRow(c *ui.Context, files []File, actions Actions) {
	kit.GeneratedMediaRow(c, "video", len(files), func(c *ui.Context, i int) {
		f := files[i]
		c = c.Key(f.ID)
		p := theme.Of(c)
		const width = 426
		stage := kit.GeneratedMediaStage(c, width, 240).Background(p.Muted)
		player, failed := s.resolveVideo(stage, s.renderSession, f)
		if failed || player != nil && player.Err() != nil {
			kit.GeneratedMediaPlaceholder(c, stage, icons.Video, i18n.T(c, "artifact_preview_failed"))
		} else {
			if player != nil {
				if w, h := player.Size(); w > 0 && h > 0 {
					ratio := float32(w) / float32(h)
					stage.MaxWidth(min(width, 240*ratio)).AspectRatio(ratio)
				}
				stage.Children(func() {
					ui.Video(c, player).Fill().Fit(ui.Contain).PassThrough()
					if !player.Ready() {
						return
					}
					glyph, action := icons.Play, player.Play
					if player.Playing() {
						glyph, action = icons.Pause, player.Pause
					}
					button := ui.ButtonBase(c.Key("play")).Absolute().Top(0).Left(0).Fill().Center().Label(f.Name()).Cursor(ui.CursorPointer).OnClick(action)
					if !player.Playing() || button.Hovered() || button.Focused() {
						button.Children(func() {
							ui.Box(c).Size(40, 40).Radius(20).Background(p.Surface.Alpha(.87)).Center().Children(func() {
								ui.Icon(c, glyph).FontSize(20).TextColor(p.Foreground)
							})
						})
					}
				})
			}
			kit.GeneratedMediaCover(c, stage, player == nil || !player.Ready())
		}
		ui.Row(c).FillWidth().MaxWidth(width).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, f.Name()).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
			kit.IconButton(c.Key("open"), icons.ExternalLink, i18n.T(c, "files_open_system"), 28, false).OnClick(func() { actions.FileAction(f, OpenExternal) })
			kit.MenuButton(c.Key("more"), "video-"+f.ID, func(b ui.Element) {
				kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
			}, func(m *kit.Menu) {
				if m.Item(i18n.T(c, revealKey())).Chosen() {
					actions.FileAction(f, Reveal)
				}
				if m.Item(i18n.T(c, "files_download")).Chosen() {
					actions.FileAction(f, Download)
				}
			}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
		})
	})
}
