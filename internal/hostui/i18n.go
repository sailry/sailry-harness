// Package hostui provides the desktop system tray, pairing window and
// permission guide for a standalone Host process.
package hostui

import (
	"embed"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/identity"
)

// MinimumFontSize is the floor for every text element in Host desktop windows.
const MinimumFontSize float32 = 14

//go:embed locales/*.yml
var localeFiles embed.FS

// SupportedLanguages lists all 10 locales shipped for standalone Host tray and windows.
var SupportedLanguages = []string{"en", "zh-CN", "zh-TW", "ja", "ko", "fr", "de", "es", "pt-BR", "ru"}

var catalog = loadCatalog()

func loadCatalog() *i18n.Catalog {
	for _, lang := range SupportedLanguages {
		if _, err := localeFiles.ReadFile("locales/" + lang + ".yml"); err != nil {
			panic(fmt.Sprintf("hostui: missing embedded locale %s: %v", lang, err))
		}
	}
	return i18n.New(localeFiles)
}

// BindLocale attaches the Host UI catalog to a window frame.
func BindLocale(c *ui.Context) {
	i18n.Bind(c, catalog)
}

// Text resolves a localized string inside a window frame.
func Text(c *ui.Context, key string, args ...any) string {
	return catalog.In(c.Locale(), key, args...)
}

// TextIn resolves a localized string for a BCP 47 language tag.
func TextIn(lang, key string, args ...any) string {
	return catalog.In(lang, key, args...)
}

// DisplayName derives the standalone Host display name from the product identity.
func DisplayName(product identity.Desktop) string {
	base := strings.TrimSpace(product.Name)
	if base == "" {
		base = strings.TrimSpace(product.Release.Package.Name)
	}
	if base == "" {
		return "Sailry Host"
	}
	if strings.HasSuffix(strings.ToLower(base), " host") {
		return base
	}
	return base + " Host"
}
