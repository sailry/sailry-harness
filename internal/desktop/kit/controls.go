//go:build !mygo1

package kit

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var controlHover = ui.ElementTransition{Duration: 120 * time.Millisecond, Ease: EaseOut, Colors: true}

// Ghost is Kit's ghost button with Sailry's subtle_button states:
// transparent, accent on hover, secondary_active when pressed or selected. It
// is a MyGo ButtonBase, which keeps focus, keys and accessibility.
func Ghost(c *ui.Context, label string, selected bool) ui.Element {
	return GhostLook(c, ui.ButtonBase(c).Label(label), selected)
}

// GhostLook gives a button without a look Kit's ghost states, as Ghost.
func GhostLook(c *ui.Context, b ui.Element, selected bool) ui.Element {
	p := theme.Of(c)
	b.Radius(p.Radius).Center().TextColor(p.Foreground)
	fill := p.Active
	if selected && p.Dark && p.Variant == nil && !b.Pressed() {
		fill = p.SelectionAccent()
	}
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed() || selected:
			b.Background(fill)
		case b.Hovered():
			b.Background(p.Hover)
		}
	} else if selected {
		b.Background(fill)
	}
	return b
}

// IconButton is a square ghost button holding one icon, named by label for
// its tooltip and assistive technology. Kit sizes: xsmall 20, small 28,
// default 32, rail 36; icons are 16 (14 below 24).
func IconButton(c *ui.Context, icon *ui.SVG, label string, size float32, selected bool) ui.Element {
	return IconButtonHint(c, icon, label, "", size, selected)
}

// IconButtonPlaced is an IconButton whose tooltip opens on placement.
func IconButtonPlaced(c *ui.Context, icon *ui.SVG, label string, size float32, selected bool, placement Placement) ui.Element {
	return IconButtonHintPlaced(c, icon, label, "", size, selected, placement)
}

// IconButtonHint is an IconButton whose tooltip also shows the shortcut
// that does the same, hint.
func IconButtonHint(c *ui.Context, icon *ui.SVG, label, hint string, size float32, selected bool) ui.Element {
	return IconLook(c, ui.ButtonBase(c), icon, label, hint, size, selected)
}

// IconButtonHintPlaced is an IconButtonHint whose tooltip opens on placement.
func IconButtonHintPlaced(c *ui.Context, icon *ui.SVG, label, hint string, size float32, selected bool, placement Placement) ui.Element {
	return IconLookPlaced(c, ui.ButtonBase(c), icon, label, hint, size, selected, placement)
}

// IconLook gives a button without a look, as a MenuButton's trigger, the
// look of an IconButtonHint.
func IconLook(c *ui.Context, b ui.Element, icon *ui.SVG, label, hint string, size float32, selected bool) ui.Element {
	return IconLookPlaced(c, b, icon, label, hint, size, selected, Top)
}

// IconLookPlaced is IconLook with an explicit tooltip Placement.
func IconLookPlaced(c *ui.Context, b ui.Element, icon *ui.SVG, label, hint string, size float32, selected bool, placement Placement) ui.Element {
	tip := label
	if hint != "" {
		tip += " " + hint
	}
	Tooltip(c, GhostLook(c, b.Label(label), selected).Size(size, size), tip, TooltipProps{Placement: placement})
	return b.Children(func() { ui.Icon(c, icon).FontSize(IconFont) })
}

// Primary is Kit's primary button in the button.primary colors: the
// neutral foreground fill of the built-in theme.
func Primary(c *ui.Context, label string, disabled bool) ui.Element {
	return PrimaryLook(c, ui.ButtonBase(c).Label(label), disabled)
}

// PrimaryLook styles b, such as a menu trigger, as Primary.
func PrimaryLook(c *ui.Context, b ui.Element, disabled bool) ui.Element {
	p := theme.Of(c)
	b.Disabled(disabled).DimDisabled(false).Radius(p.Radius).Center().Gap(6).
		PaddingX(12).Height(32).TextColor(p.OnPrimary).Background(p.ButtonPrimary).Transition(controlHover)
	if !disabled {
		b.Cursor(ui.CursorPointer)
	}
	switch {
	case disabled && !p.Dark:
		b.Background(p.Muted).Border(1, p.Border).TextColor(p.MutedForeground.Alpha(0.75))
	case disabled:
		b.Background(p.ButtonPrimary.Alpha(0.15)).TextColor(p.MutedForeground.Alpha(0.65))
	case b.Pressed():
		b.Background(p.ButtonPrimaryActive)
	case b.Hovered():
		b.Background(p.ButtonPrimaryHi)
	}
	return b
}

// Tag is Kit's small Tag: a rounded label in the emphasis color at 12%.
func Tag(c *ui.Context, text string) ui.Element {
	p := theme.Of(c)
	tag := ui.Text(c, text).FontSize(BadgeFont).SingleLine().Padding(2, 7)
	if digits := strings.TrimSuffix(text, "+"); digits != "" && strings.Trim(digits, "0123456789") == "" {
		tag.FontSize(CountFont).FontFeatures("tnum").Padding(1, 5)
	}
	return tag.Radius(999).
		Background(p.Primary.Alpha(0.12)).TextColor(p.Primary)
}

// Secondary is Kit's outline button: a 1 DIP border over the
// button.secondary fill, 32 high, its label 14.
func Secondary(c *ui.Context, label string) ui.Element {
	return SecondaryLook(c, ui.ButtonBase(c).Label(label)).Children(func() { ui.Text(c, label).FontSize(RowFont).SingleLine() })
}

// SecondaryIcon is Secondary with a leading 16 DIP icon before its 14 DIP
// label, for a toolbar action that names itself in words.
func SecondaryIcon(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return SecondaryLook(c, ui.ButtonBase(c).Label(label)).Children(func() {
		ui.Icon(c, icon).FontSize(16).PassThrough()
		ui.Text(c, label).FontSize(RowFont).SingleLine()
	})
}

// PrimaryBusy is Primary with its label, and while the operation it started
// runs the busy mark (Busy) before the label and no press.
func PrimaryBusy(c *ui.Context, label string, disabled, busy bool) ui.Element {
	return Primary(c, label, disabled || busy).Busy(busy).Children(func() {
		if busy {
			Busy(c)
		}
		ui.Text(c, label).FontSize(RowFont).SingleLine()
	})
}

// BusyAction holds an Action's place while its operation runs: the busy
// mark for the icon, named by label, and no press.
func BusyAction(c *ui.Context, label string) ui.Element {
	return ui.ButtonBase(c).Label(label).Disabled(true).Busy(true).Size(28, 28).Shrink(0).Center().
		Children(func() { Busy(c) })
}

// SecondaryBusy is Secondary while the operation it started runs: the busy
// mark before the label, as a plugin control shows its loading, and no
// press until the operation ends.
func SecondaryBusy(c *ui.Context, label string, busy bool) ui.Element {
	return SecondaryLook(c, ui.ButtonBase(c).Label(label).Disabled(busy).Busy(busy)).Children(func() {
		if busy {
			Busy(c)
		}
		ui.Text(c, label).FontSize(RowFont).SingleLine()
	})
}

// SecondaryLook gives a button base Secondary's look, for a trigger with
// content of its own (a MenuButton's label and caret).
func SecondaryLook(c *ui.Context, b ui.Element) ui.Element {
	p := theme.Of(c)
	b.Radius(p.Radius).Center().Gap(6).PaddingX(12).Height(32).
		Border(1, p.Border).Background(p.ButtonSecondary).TextColor(p.ButtonSecondaryForeground).Transition(controlHover)
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			b.Background(p.ButtonSecondaryActive)
		case b.Hovered():
			b.Background(p.ButtonSecondaryHover)
		}
	}
	return b
}

// Danger is Kit's danger button, for what removes something.
func Danger(c *ui.Context, label string) ui.Element {
	return dangerLook(c, ui.ButtonBase(c).Label(label)).Children(func() { ui.Text(c, label).FontSize(RowFont).SingleLine() })
}

// DangerBusy is Danger, and while the removal it started runs the busy
// mark before its label and no press.
func DangerBusy(c *ui.Context, label string, busy bool) ui.Element {
	return dangerLook(c, ui.ButtonBase(c).Label(label).Disabled(busy).Busy(busy)).Children(func() {
		if busy {
			BusyIn(c, theme.Of(c).DangerForeground)
		}
		ui.Text(c, label).FontSize(RowFont).SingleLine()
	})
}

// dangerLook is the destructive button without its content.
func dangerLook(c *ui.Context, b ui.Element) ui.Element {
	p := theme.Of(c)
	b.Radius(p.Radius).Center().Gap(6).PaddingX(12).Height(32).
		Background(p.Danger).TextColor(p.DangerForeground).Transition(controlHover)
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			b.Background(p.Tokens.ErrorActive)
		case b.Hovered():
			b.Background(p.Tokens.ErrorHover)
		}
	}
	return b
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

func (t Tone) color(p *theme.Palette) ui.Color {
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

// Badge is a Tag in a tone: the tone's color on 12% of it.
func Badge(c *ui.Context, text string, tone Tone) ui.Element {
	col := tone.color(theme.Of(c))
	return ui.Text(c, text).FontSize(BadgeFont).SingleLine().Padding(2, 7).Radius(999).
		Background(col.Alpha(0.12)).TextColor(col)
}

// Tags are short facts about a record as Tags in the emphasis color, in place
// of a line joined by separators: each reads apart from the others.
func Tags(c *ui.Context, tags ...string) ui.Element {
	return ui.Row(c).Shrink(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
		for i, tag := range tags {
			if tag != "" {
				Tag(c.Key(i), tag).Shrink(0)
			}
		}
	})
}

// IconBadge is a Badge led by a glyph: metadata such as a project or a
// checklist marker in the same pill, the glyph a step below the text.
func IconBadge(c *ui.Context, icon *ui.SVG, text string, tone Tone) ui.Element {
	col := tone.color(theme.Of(c))
	return badgeWithGlyph(c, text, col, func(size float32) {
		ui.Icon(c, icon).FontSize(size).TextColor(col).Shrink(0)
	})
}

func badgeWithGlyph(c *ui.Context, text string, col ui.Color, glyph func(float32)) ui.Element {
	return ui.Row(c).Shrink(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Padding(2, 7, 2, 6).Radius(999).
		Background(col.Alpha(0.12)).TextColor(col).Children(func() {
		glyph(11)
		ui.Text(c, text).FontSize(CaptionFont).TextColor(col).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
	})
}

// StatusDot is an 8 DIP dot in a tone, named by label for assistive
// technology.
func StatusDot(c *ui.Context, tone Tone, label string) ui.Element {
	return ui.Box(c).Size(8, 8).Shrink(0).Radius(4).Background(tone.color(theme.Of(c))).Label(label)
}

// StatusRing is the status dot on a mark: the same 8 DIP dot in a 1 DIP
// ring of the color under it, so it stands apart from the mark.
func StatusRing(c *ui.Context, tone Tone, under ui.Color) ui.Element {
	return ui.Box(c).Size(10, 10).Shrink(0).Radius(5).Background(tone.color(theme.Of(c))).Border(1, under)
}

// ShortcutBadge overlays a key at the top right without changing the button's hit area.
func ShortcutBadge(c *ui.Context, button ui.Element, label string) {
	if label == "" {
		return
	}
	p := theme.Of(c)
	button.Children(func() {
		ui.Row(c.Key("shortcut-badge")).Absolute().Right(-3).Top(-2).MinWidth(14).Height(14).PaddingX(2).Center().
			Radius(4).Background(p.Foreground).PassThrough().Children(func() {
			ui.Text(c, label).SingleLine().FontSize(CountFont).TextColor(p.Background).PassThrough()
		})
	})
}
