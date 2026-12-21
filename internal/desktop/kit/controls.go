package kit

import (
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var controlHover = ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: EaseOut}, Colors: true}

// Ghost keeps the native button's keyboard, focus and accessibility behavior.
func Ghost(c *ui.Context, label string, selected bool) ui.Element {
	return GhostLook(c, ui.ButtonBase().Label(label), selected)
}

// Keep the last pair of immutable bundles, not a window or a palette. MyGo
// interns a reused bundle instead of reserving style slots per virtual row.
type ghostStyles struct {
	foreground, hover, active, selection style.Color
	radius                               float32
	normal, selected                     style.Attr
}

var recentGhost atomic.Pointer[ghostStyles]

func ghostStyle(p *theme.Palette, selected bool) style.Attr {
	selection := p.Active
	if p.Dark && p.Variant == nil {
		selection = p.SelectionAccent()
	}
	g := recentGhost.Load()
	if g == nil || g.foreground != p.Foreground || g.hover != p.Hover || g.active != p.Active || g.selection != selection || g.radius != p.Radius {
		makeStyle := func(fill style.Attr) style.Attr {
			return style.Of(style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
				style.Disabled(style.Cursor(style.CursorDefault)), style.Radius(p.Radius), style.TextColor(p.Foreground), fill, style.Pressed(style.Background(p.Active)))
		}
		g = &ghostStyles{foreground: p.Foreground, hover: p.Hover, active: p.Active, selection: selection, radius: p.Radius,
			normal: makeStyle(style.Hover(style.Background(p.Hover))), selected: makeStyle(style.Background(selection))}
		recentGhost.Store(g)
	}
	if selected {
		return g.selected
	}
	return g.normal
}

// GhostLook styles a button or menu trigger without replacing its handlers.
func GhostLook(c *ui.Context, b ui.Element, selected bool) ui.Element {
	return b.Style(style.Dynamic(func() style.Attr { return ghostStyle(theme.Of(c), selected) }))
}

// MenuGhostLook follows the open state without replacing the native trigger.
func MenuGhostLook(c *ui.Context, b ui.Element, id string) ui.Element {
	return b.Style(style.Dynamic(func() style.Attr { return ghostStyle(theme.Of(c), MenuOpen(c, id)) }))
}

// IconButton is a square ghost button named by label for its tooltip and accessibility.
func IconButton(c *ui.Context, icon *ui.SVG, label string, size float32, selected bool) ui.Element {
	return IconButtonHint(c, icon, label, "", size, selected)
}

// IconButtonPlaced opens the tooltip on placement.
func IconButtonPlaced(c *ui.Context, icon *ui.SVG, label string, size float32, selected bool, placement Placement) ui.Element {
	return IconButtonHintPlaced(c, icon, label, "", size, selected, placement)
}

// IconButtonHint includes the shortcut in the tooltip.
func IconButtonHint(c *ui.Context, icon *ui.SVG, label, hint string, size float32, selected bool) ui.Element {
	return IconLook(c, ui.ButtonBase(), icon, label, hint, size, selected)
}

// IconButtonHintPlaced is IconButtonHint with an explicit tooltip placement.
func IconButtonHintPlaced(c *ui.Context, icon *ui.SVG, label, hint string, size float32, selected bool, placement Placement) ui.Element {
	return IconLookPlaced(c, ui.ButtonBase(), icon, label, hint, size, selected, placement)
}

// IconLook styles a trigger as an icon button.
func IconLook(c *ui.Context, b ui.Element, icon *ui.SVG, label, hint string, size float32, selected bool) ui.Element {
	return IconLookPlaced(c, b, icon, label, hint, size, selected, Top)
}

// IconLookPlaced is IconLook with an explicit tooltip placement.
func IconLookPlaced(c *ui.Context, b ui.Element, icon *ui.SVG, label, hint string, size float32, selected bool, placement Placement) ui.Element {
	tip := label
	if hint != "" {
		tip += " " + hint
	}
	return iconContent(c, GhostLook(c, b.Label(label), selected), icon, size, tip, placement)
}

func iconContent(c *ui.Context, b ui.Element, icon *ui.SVG, size float32, tip string, placement Placement) ui.Element {
	b.Style(style.Size(size))
	Tooltip(c, b, tip, TooltipProps{Placement: placement})
	return b.Children(func() { ui.Icon(icon).Style(style.FontSize(IconFont)) })
}

// Primary is a filled button ready for the caller's content.
func Primary(c *ui.Context, label string, disabled bool) ui.Element {
	return PrimaryLook(c, ui.ButtonBase().Label(label), disabled)
}

func actionStyle(colors func(*theme.Palette) style.Attr) func(*ui.Context) style.Attr {
	return theme.Bundle(func(p *theme.Palette) style.Attr {
		return style.Of(style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.PaddingX(12), style.Height(32),
			style.Cursor(style.CursorPointer), style.Disabled(style.Cursor(style.CursorDefault)), ui.Animate(&controlHover),
			style.Radius(p.Radius), colors(p))
	})
}

// PrimaryLook styles a menu trigger or button as Primary.
func PrimaryLook(c *ui.Context, b ui.Element, disabled bool) ui.Element {
	return b.Disabled(disabled).DimDisabled(false).Style(primaryStyle(c))
}

var primaryStyle = actionStyle(func(p *theme.Palette) style.Attr {
	off := style.Of(style.Background(p.Muted), style.BorderWidth(1), style.BorderColor(p.Border), style.TextColor(p.MutedForeground.Alpha(.75)))
	if p.Dark {
		off = style.Of(style.Background(p.ButtonPrimary.Alpha(.15)), style.TextColor(p.MutedForeground.Alpha(.65)))
	}
	return style.Of(style.Background(p.ButtonPrimary), style.TextColor(p.OnPrimary),
		style.Hover(style.Background(p.ButtonPrimaryHi)), style.Pressed(style.Background(p.ButtonPrimaryActive)), style.Disabled(off))
})

// SecondaryLook gives a trigger the outline button's colors and geometry.
func SecondaryLook(c *ui.Context, b ui.Element) ui.Element {
	return b.Style(secondaryStyle(c))
}

var secondaryStyle = actionStyle(func(p *theme.Palette) style.Attr {
	return style.Of(style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.ButtonSecondary),
		style.TextColor(p.ButtonSecondaryForeground), style.Hover(style.Background(p.ButtonSecondaryHover)),
		style.Pressed(style.Background(p.ButtonSecondaryActive)))
})

func dangerLook(c *ui.Context, b ui.Element) ui.Element {
	return b.Style(dangerStyle(c))
}

var dangerStyle = actionStyle(func(p *theme.Palette) style.Attr {
	return style.Of(style.Background(p.Danger), style.TextColor(p.DangerForeground),
		style.Hover(style.Background(p.Tokens.ErrorHover)), style.Pressed(style.Background(p.Tokens.ErrorActive)))
})

func actionLabel(label string) {
	ui.Text(label).Style(style.FontSize(RowFont), style.SingleLine(true))
}

// Secondary is a 32 DIP outline button with its label.
func Secondary(c *ui.Context, label string) ui.Element {
	return SecondaryBusy(c, label, false)
}

// SecondaryIcon adds a leading icon to Secondary.
func SecondaryIcon(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return SecondaryLook(c, ui.ButtonBase().Label(label)).Children(func() {
		ui.Icon(icon).PassThrough(true).Style(style.FontSize(16))
		actionLabel(label)
	})
}

// PrimaryBusy shows the operation's busy mark before its label and blocks presses.
func PrimaryBusy(c *ui.Context, label string, disabled, busy bool) ui.Element {
	return Primary(c, label, disabled || busy).Busy(busy).Children(func() {
		if busy {
			Busy(c)
		}
		actionLabel(label)
	})
}

// BusyAction holds the icon's place during an operation.
func BusyAction(c *ui.Context, label string) ui.Element {
	return ui.ButtonBase().Label(label).Disabled(true).Busy(true).Style(style.Size(28), style.Shrink(0)).
		Children(func() { Busy(c) })
}

// SecondaryBusy is Secondary while its operation runs.
func SecondaryBusy(c *ui.Context, label string, busy bool) ui.Element {
	return SecondaryLook(c, ui.ButtonBase().Label(label).Disabled(busy).Busy(busy)).Children(func() {
		if busy {
			Busy(c)
		}
		actionLabel(label)
	})
}

// Danger is a destructive action.
func Danger(c *ui.Context, label string) ui.Element {
	return DangerBusy(c, label, false)
}

// DangerBusy blocks removal until the previous operation completes.
func DangerBusy(c *ui.Context, label string, busy bool) ui.Element {
	return dangerLook(c, ui.ButtonBase().Label(label).Disabled(busy).Busy(busy)).Children(func() {
		if busy {
			ui.DynamicOn(func() style.Color { return theme.Of(c).DangerForeground }, func(color style.Color) { BusyIn(c, color) })
		}
		actionLabel(label)
	})
}

// Tone colors a badge or a status dot.
type Tone int

const (
	Neutral Tone = iota
	Info
	Positive
	Caution
	Negative
)

func (t Tone) color(p *theme.Palette) style.Color {
	switch t {
	case Info:
		return p.Primary
	case Positive:
		return p.Success
	case Caution:
		return p.Warning
	case Negative:
		return p.Danger
	}
	return p.MutedForeground
}

// Tag is a small pill in the emphasis color. Numeric counts use tabular figures.
func Tag(c *ui.Context, text string) ui.Element {
	tag := Badge(c, text, Info)
	if digits := strings.TrimSuffix(text, "+"); digits != "" && strings.Trim(digits, "0123456789") == "" {
		tag.Style(style.FontSize(CountFont), style.FontFeatures("tnum"), style.Padding(1, 5))
	}
	return tag
}

func badgeColors(col style.Color) style.Attr {
	return style.Of(style.Background(col.Alpha(.12)), style.TextColor(col))
}

// Badge is a Tag in a tone, on a 12% tint of that color.
func Badge(c *ui.Context, text string, tone Tone) ui.Element {
	return ui.Text(text).Style(style.FontSize(BadgeFont), style.SingleLine(true), style.Padding(2, 7), style.Radius(999),
		style.Dynamic(func() style.Attr { return badgeColors(tone.color(theme.Of(c))) }))
}

// Tags shows individual facts without separators.
func Tags(c *ui.Context, tags ...string) ui.Element {
	return ui.Row().Style(style.Shrink(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
		for i, tag := range tags {
			if tag != "" {
				Tag(c, tag).Key(i).Style(style.Shrink(0))
			}
		}
	})
}

// IconBadge adds a glyph to a badge.
func IconBadge(c *ui.Context, icon *ui.SVG, text string, tone Tone) ui.Element {
	return glyphBadge(text, style.Dynamic(func() style.Attr { return badgeColors(tone.color(theme.Of(c))) }), func(size float32) {
		ui.Icon(icon).Style(style.FontSize(size), style.Shrink(0))
	})
}

func badgeWithGlyph(_ *ui.Context, text string, color style.Color, glyph func(float32)) ui.Element {
	return glyphBadge(text, badgeColors(color), glyph)
}

func glyphBadge(text string, colors style.Attr, glyph func(float32)) ui.Element {
	return ui.Row().Style(style.Shrink(1), style.MinWidth(0), style.Gap(4), style.Align(style.Center),
		style.Padding(2, 7, 2, 6), style.Radius(999), colors).Children(func() {
		glyph(11)
		ui.Text(text).Style(style.FontSize(CaptionFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
	})
}

// StatusDot is an accessible 8 DIP status indicator.
func StatusDot(c *ui.Context, tone Tone, label string) ui.Element {
	return ui.Box().Label(label).Style(style.Size(8), style.Shrink(0), style.Radius(4),
		style.Background(func() style.Color { return tone.color(theme.Of(c)) }))
}

// StatusRing frames a status dot with one DIP of the surface under it.
func StatusRing(c *ui.Context, tone Tone, under style.Color) ui.Element {
	return ui.Box().Style(style.Size(10), style.Shrink(0), style.Radius(5), style.BorderWidth(1), style.BorderColor(under),
		style.Background(func() style.Color { return tone.color(theme.Of(c)) }))
}

// ShortcutBadge overlays a key without changing the button's hit area.
func ShortcutBadge(c *ui.Context, button ui.Element, label string) {
	if label == "" {
		return
	}
	button.Children(func() {
		// Dynamic mounts the replacement before disposing the previous badge.
		// Both briefly share this button, so the decoration has no sibling key.
		badge := ui.Row().IgnoreInput(true).Style(style.Position(style.Absolute), style.Right(-3), style.Top(-2),
			style.MinWidth(14), style.Height(14), style.PaddingX(2), style.Align(style.Center), style.Justify(style.Center),
			style.Radius(4), style.Background(func() style.Color { return theme.Of(c).Foreground })).Children(func() {
			ui.Text(label).Style(style.SingleLine(true), style.FontSize(CountFont), style.TextColor(func() style.Color { return theme.Of(c).Background }))
		})
		ui.OnCleanup(badge.Remove)
	})
}
