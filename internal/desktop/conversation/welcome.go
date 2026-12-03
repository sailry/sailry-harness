package conversation

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The new session's welcome page: the product's logo over its greeting, the
// composer with the mode shortcuts over it (WelcomeShortcuts, in the
// composer's AboveSlot, where a conversation's prompts show), and the
// sessions to resume under it. Compact (State.WelcomeCompact), the page
// keeps to the greeting and the composer.

type WelcomeCard = preferences.WelcomeCard

// WelcomeCardAt returns the copy and action visible in one slot: the app's
// configured card, else the built-in mode.
func (s *State) WelcomeCardAt(c *ui.Context, slot int) WelcomeCard {
	m := modes[slot]
	card := WelcomeCard{Title: m.title, Detail: m.detail, FillPrompt: m.prompt}
	if slot < len(s.DefaultCards) {
		card = s.DefaultCards[slot]
	}
	card.Title = i18n.T(c, card.Title)
	card.Detail = i18n.T(c, card.Detail)
	card.FillPrompt = i18n.T(c, card.FillPrompt)
	return card
}

// mode is a welcome shortcut: its theme key, copy keys and default icon
// and color (Kit's base colors).
type mode struct {
	key, title, detail, prompt string
	icon                       *ui.SVG
	color                      func(*theme.Palette) ui.Color
}

var modes = []mode{
	{"explore", "welcome_explore", "welcome_explore_detail", "welcome_explore_prompt", icons.Search, func(p *theme.Palette) ui.Color { return p.MutedForeground }},
	{"build", "welcome_build", "welcome_build_detail", "welcome_build_prompt", icons.Terminal, func(p *theme.Palette) ui.Color { return p.MutedForeground }},
	{"review", "welcome_review", "welcome_review_detail", "welcome_review_prompt", icons.Eye, func(p *theme.Palette) ui.Color { return p.MutedForeground }},
	{"plan", "welcome_plan", "welcome_plan_detail", "welcome_plan_prompt", icons.List, func(p *theme.Palette) ui.Color { return p.MutedForeground }},
	{"fix", "welcome_fix", "welcome_fix_detail", "welcome_fix_prompt", icons.CircleAlert, func(p *theme.Palette) ui.Color { return p.MutedForeground }},
}

// WelcomeShortcut is a mode shortcut over the welcome page's composer: its
// card, and its icon in the mode's color (the theme's art where it has
// one).
type WelcomeShortcut struct {
	Card WelcomeCard
	Icon func(c *ui.Context, size float32)
}

// WelcomeShortcuts are the welcome page's mode shortcuts, none on a compact
// page. The host lays them over the composer, as a conversation's prompts.
func WelcomeShortcuts(c *ui.Context, s *State) []WelcomeShortcut {
	if s.WelcomeCompact {
		return nil
	}
	p := theme.Of(c)
	shortcuts := make([]WelcomeShortcut, len(modes))
	for i, m := range modes {
		color := m.color(p)
		if p.Variant != nil {
			color = p.Variant.Cards[m.key].Icon.Or(color)
		}
		shortcuts[i] = WelcomeShortcut{Card: s.WelcomeCardAt(c, i), Icon: func(c *ui.Context, size float32) {
			kit.ArtIcon(c, m.key, m.icon, size, color)
		}}
	}
	return shortcuts
}

// RecentSession is a session the welcome page offers to resume: its title,
// where it is (its project), that project's glyph and color, when it last
// changed, and whether a reply runs in it.
type RecentSession struct {
	ID, Node     string
	Title, Place string
	Icon, Color  string
	Updated      time.Time
	Running      bool
}

// recentShown is how many sessions the welcome page lists, two a row.
const recentShown = 4

// Welcome builds the page in place of an empty transcript. composer builds
// the composer under the greeting.
func Welcome(c *ui.Context, s *State, composer func()) {
	WelcomeIdentity(c, s, composer, "", nil, false)
}

// WelcomeFor is Welcome for a named agent such as a team or role: the
// agent's avatar (drawn by avatar at its size, when given) and its name take
// the place of the logo and greeting; the layout and composer stay the
// same, without the sessions to resume.
func WelcomeFor(c *ui.Context, s *State, composer func(), name string, avatar func(*ui.Context, float32)) {
	WelcomeIdentity(c, s, composer, name, avatar, false)
}

// WelcomeNearInputFor is WelcomeFor with the title just over the composer's
// field, as a group chat opens: the composer comes up over its activity
// strip, which a chat not yet started leaves empty.
func WelcomeNearInputFor(c *ui.Context, s *State, composer func(), name string, avatar func(*ui.Context, float32)) {
	WelcomeIdentity(c, s, composer, name, avatar, true)
}

// nearInputPull is how far WelcomeNearInputFor raises the composer: the
// minimum height of the composer's activity strip above its surface.
const nearInputPull = 28

// Welcome page geometry: the logo's size, the greeting's, the room between
// the greeting and the composer, and the sessions' inset, which lines them
// up with the shortcuts over the composer.
const (
	welcomeLogo   = 56
	welcomeTitle  = 28
	welcomeLead   = 28
	welcomeInset  = 24
	recentGap     = 24
	recentRowGap  = 4
	recentColGap  = 12
	recentAvatar  = 30
	recentRowPadY = 12
)

// WelcomeIdentity draws a mounted conversation's welcome, named for an
// agent when name is set.
func WelcomeIdentity(c *ui.Context, s *State, composer func(), name string, avatar func(*ui.Context, float32), nearInput bool, description ...string) {
	name = strings.TrimSpace(name)
	desc := ""
	if len(description) > 0 {
		desc = strings.TrimSpace(description[0])
	}
	scroll := ui.Scroll(c.Key("welcome")).Grow(1)
	width := min(scroll.LayoutBounds().W, theme.ContentWidth)
	if width <= 0 {
		width = theme.ContentWidth
	}
	compact := width < 320
	padding := float32(24)
	if compact {
		padding = 8
	}
	scroll.Children(func() {
		// At least the scroll's height (last frame's), so the page centers
		// vertically; taller content grows from the top instead of being
		// cut at both ends.
		// On its first frame the scroll has no height yet: the page stays
		// hidden for that frame and draws centered on the next, rather than
		// showing at the top and jumping down.
		h := scroll.LayoutBounds().H
		page := ui.Column(c).FillWidth().MinHeight(h).MaxWidth(theme.ContentWidth).Margin(0, ui.Auto)
		if h <= 0 {
			page.Opacity(0)
			c.Invalidate()
		}
		page.Padding(48, 0).Justify(ui.Center).Children(func() {
			ui.Column(c.Key("hero")).FillWidth().PaddingX(padding).Margin(0, 0, welcomeLead, 0).Gap(10).AlignItems(ui.Center).Children(func() {
				if name != "" {
					agentHero(c, name, desc, avatar, compact, width-2*padding)
					return
				}
				kit.Banner(c, "hero.new_session")
				welcomeMark(c, s)
				ui.Text(c, i18n.T(c, "welcome_title")).FontSize(welcomeTitle).FontWeight(500).LineHeight(1.25).
					TextAlign(ui.Center).FillWidth()
				ui.Text(c, i18n.T(c, "welcome_subtitle")).FontSize(kit.RowFont).TextColor(theme.Of(c).MutedForeground).
					TextAlign(ui.Center).FillWidth()
			})
			if nearInput {
				ui.Column(c.Key("composer-near")).FillWidth().Margin(-nearInputPull, 0, 0, 0).Children(composer)
			} else {
				composer()
			}
			if name == "" && !s.WelcomeCompact {
				recentSessions(c, s)
			}
		})
	})
}

// welcomeMark is the page's logo over the greeting: the theme's brand where
// it has one, else the product's (State.Logo).
func welcomeMark(c *ui.Context, s *State) {
	if theme.Of(c).Variant.Asset("brand") != nil {
		ui.Box(c.Key("mark")).Margin(0, 0, 14, 0).Children(func() { kit.Brand(c, welcomeLogo) })
		return
	}
	if s.Logo == nil {
		return
	}
	ui.Image(c.Key("mark"), s.Logo).Size(welcomeLogo, welcomeLogo).Fit(ui.Contain).Shrink(0).Margin(0, 0, 14, 0)
}

// recentSessions lists the sessions to resume under the composer, two a
// row inset to the shortcuts' edge: each its project's glyph, its title over
// its place, and when it last changed, or that it runs. A row is plain until
// hovered.
func recentSessions(c *ui.Context, s *State) {
	if len(s.Recent) == 0 || s.OpenRecent == nil {
		return
	}
	recent := s.Recent[:min(len(s.Recent), recentShown)]
	ui.Column(c.Key("recent")).FillWidth().MinWidth(0).PaddingX(welcomeInset).Margin(recentGap, 0, 0, 0).Gap(recentRowGap).Children(func() {
		for i := 0; i < len(recent); i += 2 {
			ui.Row(c.Key(i)).FillWidth().MinWidth(0).Gap(recentColGap).Children(func() {
				for _, r := range recent[i:min(i+2, len(recent))] {
					recentRow(c, s, r)
				}
				if i+1 >= len(recent) {
					ui.Box(c.Key("pad")).Grow(1).Shrink(1).Basis(0).MinWidth(0)
				}
			})
		}
	})
}

func recentRow(c *ui.Context, s *State, r RecentSession) {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key("session-"+r.Node+"/"+r.ID)).Label(r.Title).Grow(1).Shrink(1).Basis(0).MinWidth(0).
		Padding(recentRowPadY, 16, recentRowPadY, 14).Gap(12).Radius(12).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if b.Hovered() || b.Pressed() {
		b.Background(p.Hover)
	}
	b.Children(func() {
		tint := kit.ProjectColor(c, r.Color)
		ui.Box(c.Key("glyph")).Size(recentAvatar, recentAvatar).Shrink(0).Radius(9).Background(tint.Alpha(0.16)).Center().Children(func() {
			if r.Icon == "" {
				ui.Icon(c, icons.Chat).FontSize(16).TextColor(tint)
			} else {
				kit.ProjectGlyph(c, r.Icon, r.Color, 16)
			}
			if r.Running {
				ui.Box(c.Key("live")).Absolute().Right(-2).Bottom(-2).Size(10, 10).Radius(5).Background(p.Primary).Border(2, p.Background)
			}
		})
		ui.Column(c.Key("texts")).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, r.Title).FontSize(kit.RowFont).FontWeight(500).SingleLine().Ellipsis("…").FillWidth().Shrink(1).MinWidth(0)
			if r.Place != "" {
				ui.Text(c, r.Place).FontSize(12).TextColor(p.Description()).SingleLine().Ellipsis("…").FillWidth().Shrink(1).MinWidth(0)
			}
		})
		if r.Running {
			ui.Text(c.Key("when"), i18n.T(c, "chat_running")).FontSize(12).TextColor(p.Primary).Shrink(0)
		} else if !r.Updated.IsZero() {
			ui.Text(c.Key("when"), i18n.Ago(c, r.Updated, c.Now())).FontSize(12).TextColor(p.Description()).Shrink(0)
		}
	}).OnClick(func() { s.OpenRecent(r) })
}

// agentHero is a named agent's hero: an elevated avatar above its name and
// optional description, centered within room DIPs.
func agentHero(c *ui.Context, name, description string, avatar func(*ui.Context, float32), compact bool, room float32) {
	p := theme.Of(c)
	size, picture := float32(24), float32(88)
	if compact {
		size, picture = 18, 60
	}
	ui.Column(c.Key("agent")).MaxWidth(max(room, 0)).Gap(8).Padding(4, 0).AlignItems(ui.Center).Children(func() {
		if avatar != nil {
			ui.Box(c.Key("avatar")).
				Padding(4).
				Radius((picture+8)/2).
				Background(p.Surface).
				Border(1, p.Border).
				Shadow(0, 8, 24, 0, p.Foreground.Alpha(0.08)).
				Margin(0, 0, 6, 0).
				Children(func() { avatar(c, picture) })
		}
		ui.Text(c, name).FontSize(size).FontWeight(600).MinWidth(0).TextAlign(ui.Center)
		if description != "" {
			ui.Text(c, description).
				FontSize(kit.RowFont).
				LineHeight(21.0 / 14).
				TextColor(p.MutedForeground).
				TextAlign(ui.Center).
				MaxWidth(min(max(room, 0), 460))
		}
	})
}
