package viewapi

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/style"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// CardTone colors status dots and labels on structured data cards and rows.
type CardTone string

const (
	CardToneNeutral CardTone = ""
	CardToneInfo    CardTone = "info"
	CardToneSuccess CardTone = "success"
	CardToneWarning CardTone = "warning"
	CardToneDanger  CardTone = "danger"
)

// CardRow is one compact horizontal item inside an ActionCard's Rows list.
type CardRow struct {
	ID         string
	Code       string
	Title      string
	Badge      string
	Status     string
	StatusTone CardTone
	Avatar     func(*ui.Context, float32)
	Open       func()
}

// CardButton is an inline action button rendered in an ActionCard's footer.
type CardButton struct {
	Label    string
	Primary  bool
	Disabled bool
	Run      func()
}

// ActionCard projects a tool's structured result or a custom data card.
// Products resolve and authorize any preview and Open actions; the renderer
// never reads a path.
type ActionCard struct {
	// Body optionally renders the owning module's current projection in place
	// of the static fields. It runs on the UI thread only while the turn is drawn.
	Body          func(*ui.Context)
	Code          string
	Badge         string
	Status        string
	StatusTone    CardTone
	Title, Detail string
	Meta          []string
	Image         ui.ImageSource
	ImageAlt      string
	ImageOpen     func()
	Open          func()
	Rows          []CardRow
	Buttons       []CardButton
	Chips         ChipStrip
	Media         MediaGrid
	// GeneratedMedia groups consecutive "image" or "video" results of the
	// same kind within a turn. Leave it empty for an ordinary card.
	GeneratedMedia string
	// Icon, when set, leads the card in a tile tinted by the title: what
	// kind of product it is, as a document, a table or a web page.
	Icon *ui.SVG
	// ID names the card among the window's, for its menu; it is needed
	// only with Actions.
	ID string
	// Actions, when given, fill a "more" menu at the card's end, in order:
	// what the product's module offers on it, such as export or showing it
	// in the asset library.
	Actions []CardAction
}

// CardAction is an item of an ActionCard's menu.
type CardAction struct {
	Label    string
	Icon     *ui.SVG
	Disabled bool
	Run      func()
}

type ChipStrip []string
type MediaGrid []MediaTile
type MediaTile struct {
	Title   string
	Preview ui.ImageSource
	Open    func()
}

func (card ActionCard) structured() bool {
	if card.Code != "" || card.Badge != "" || card.Status != "" || len(card.Meta) > 0 ||
		card.Image != nil || len(card.Rows) > 0 || len(card.Buttons) > 0 {
		return true
	}
	for _, chip := range card.Chips {
		if strings.TrimSpace(chip) != "" {
			return true
		}
	}
	return false
}

func cardToneColor(p *theme.Palette, tone CardTone) style.Color {
	switch tone {
	case CardToneInfo:
		return p.Primary
	case CardToneSuccess:
		return p.Success
	case CardToneWarning:
		return p.Warning
	case CardToneDanger:
		return p.Danger
	default:
		return p.MutedForeground
	}
}
