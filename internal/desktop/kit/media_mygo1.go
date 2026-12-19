//go:build mygo1

package kit

import (
	"hash/fnv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// TileSize is the leading tile slot of a media row.
const TileSize = 36

// MediaRow is the settings lists' shared record: a 36 DIP leading tile, then
// a title at RowFont in regular weight, as the settings rows' titles, with an
// optional badge, and a one-line description in muted text TitleGap below
// it. Either function may be nil.
func MediaRow(c *ui.Context, title, description string, tile, badge func()) ui.Element {
	o := mediaMeta(c, title, tile, badge)
	o.Description = description
	o.DescriptionLines = 1
	o.DescriptionColor = theme.Of(c).Description()
	return Meta(c, o).Style(s.Grow(1), s.TextColor(func() s.Color { return theme.Of(c).Foreground }))
}

// MediaTagRow is MediaRow with Tags as its second line in place of a
// description.
func MediaTagRow(c *ui.Context, title string, tags []string, tile, badge func()) ui.Element {
	var line func()
	if len(tags) > 0 {
		line = func() { Tags(c, tags...) }
	}
	return MediaRecord(c, title, tile, badge, line)
}

// MediaRecord is MediaRow with the description line built by the caller, for
// a line with parts of its own, such as one that has a tooltip.
func MediaRecord(c *ui.Context, title string, tile, badge, description func()) ui.Element {
	return renderMeta(c, mediaMeta(c, title, tile, badge), description).Style(s.Grow(1), s.TextColor(func() s.Color { return theme.Of(c).Foreground }))
}

func mediaMeta(c *ui.Context, title string, tile, badge func()) MetaProps {
	o := MetaProps{Title: title}
	if tile != nil {
		o.Leading = func() {
			ui.Row().Style(s.Size(TileSize), s.Align(s.Center), s.Justify(s.Center)).Children(tile)
		}
	}
	if badge != nil {
		o.AfterTitle = func() {
			ui.Row().Style(s.Shrink(0), s.MaxWidth(s.Percent(50)), s.Overflow(s.ClipX)).Children(badge)
		}
	}
	return o
}

// Tint is the tile colors of a record that declares none, chosen by its
// name's FNV hash.
func Tint(name string) [2]s.Color {
	h := fnv.New32a()
	h.Write([]byte(name))
	return theme.Tints[h.Sum32()%uint32(len(theme.Tints))]
}

// Tile is the emblem of a record: a gradient chosen by the name's FNV hash,
// radius 11, with a white glyph 5/9 of its size, or the name's initial.
func Tile(c *ui.Context, name string, glyph *ui.SVG) {
	tint := Tint(name)
	ui.Row().Style(s.Size(TileSize), s.Radius(11), s.Align(s.Center), s.Justify(s.Center),
		ui.GradientFill(ui.LinearGradient{From: tint[0], To: tint[1], Angle: 180}), s.TextColor(theme.OnTint)).Children(func() {
		if glyph != nil {
			ui.Icon(glyph).Style(s.FontSize(TileSize * 5 / 9))
			return
		}
		// A name not given yet has no initial: the tile shows its tint alone.
		if r := []rune(name); len(r) > 0 {
			ui.Text(string(r[:1])).Style(s.FontSize(TileSize * 5 / 9))
		}
	})
}

// Logo is a brand's mark (icons.BrandColor) in its own colors at size, a
// mark without them in the text color, or the label's initial for a brand
// the collection does not have.
func Logo(c *ui.Context, brand, label string, size float32) {
	ui.Row().Style(s.Size(size), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if mark := icons.BrandColor(brand); mark != nil {
			ui.Image(mark).Style(s.Size(size))
		} else if r := []rune(label); len(r) > 0 {
			ui.Text(string(r[:1])).Style(s.FontSize(size * 3 / 4))
		}
	})
}
