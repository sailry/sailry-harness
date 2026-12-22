// Package i18n looks up shared and assembled module copy in the window's language.
package i18n

//go:generate go run ./gen -src ../../../locales -keys keys.txt -out locales

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"go.yaml.in/yaml/v3"
)

// Languages are the catalogs shipped, the source language first.
var Languages = []string{"en", "zh-CN", "zh-TW", "ja", "ko", "fr", "de", "es", "pt-BR", "ru"}

//go:embed locales/*.yml
var files embed.FS

// Catalog contains the shared translations and the translations for an assembly.
type Catalog struct {
	messages    map[string]map[string]string
	productName func(string) string
}

var shared = &Catalog{messages: load(files, false)}

// WithProductName returns a window-local view of the same messages. The
// resolver receives a supported locale. An empty name keeps the catalog
// default. Neither the source catalog nor other windows are changed.
func (c *Catalog) WithProductName(resolve func(string) string) *Catalog {
	return &Catalog{messages: c.messages, productName: resolve}
}

// WithTransform returns a copy of the catalog with transform applied to each
// loaded message. A nil transform returns c unchanged.
func (c *Catalog) WithTransform(transform func(lang, key, value string) string) *Catalog {
	if transform == nil {
		return c
	}
	messages := make(map[string]map[string]string, len(c.messages))
	for lang, keys := range c.messages {
		cloned := make(map[string]string, len(keys))
		for key, value := range keys {
			cloned[key] = interfaceCopy(transform(lang, key, value))
		}
		messages[lang] = cloned
	}
	return &Catalog{messages: messages, productName: c.productName}
}

// New adds the supplied module catalogs to the shared catalog. Each source
// embeds locales/<language>.yml and must define its keys in English.
func New(sources ...fs.FS) *Catalog {
	if len(sources) == 0 {
		return shared
	}
	messages := make(map[string]map[string]string, len(Languages))
	for lang, keys := range shared.messages {
		messages[lang] = maps.Clone(keys)
	}
	for i, source := range sources {
		module := load(source, true)
		for lang, keys := range module {
			for key, value := range keys {
				if _, exists := messages[lang][key]; exists {
					panic(fmt.Sprintf("i18n: module catalog %d (%s) redefines %q", i+1, lang, key))
				}
				messages[lang][key] = value
			}
		}
	}
	return &Catalog{messages: messages}
}

func load(source fs.FS, module bool) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, lang := range Languages {
		path := "locales/" + lang + ".yml"
		data, err := fs.ReadFile(source, path)
		if module && lang != "en" && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			panic(err)
		}
		m := map[string]string{}
		if err := yaml.Unmarshal(data, &m); err != nil {
			panic(fmt.Sprintf("i18n: %s: %v", path, err))
		}
		if module && lang != "en" {
			for key := range m {
				if _, exists := out["en"][key]; !exists {
					panic(fmt.Sprintf("i18n: %s: %q has no English definition", path, key))
				}
			}
		}
		// Apply the UI copy rule before substitutions. A chat title, a
		// path or any other value supplied at run time is never trimmed.
		for key, text := range m {
			m[key] = interfaceCopy(text)
		}
		out[lang] = m
	}
	return out
}

func interfaceCopy(text string) string {
	// Keep standalone symbols (including an overflow button) intact.
	trimmed := strings.TrimRight(text, ".!?。！？…")
	if trimmed == text || strings.TrimSpace(trimmed) == "" {
		return text
	}
	return strings.TrimRight(trimmed, " \u00a0\u202f")
}

// Match returns the supported catalog for a BCP 47 or system locale tag.
func Match(tag string) string {
	return MatchPreferred(tag)
}

// MatchPreferred selects the first supported system preference, then English.
func MatchPreferred(tags ...string) string {
	for _, tag := range tags {
		if catalog := preferred(tag); catalog != "" {
			return catalog
		}
	}
	return "en"
}

func preferred(tag string) string {
	// Window labels normally arrive with an already resolved catalog tag.
	if slices.Contains(Languages, tag) {
		return tag
	}
	normalized := strings.ToLower(strings.ReplaceAll(tag, "_", "-"))
	normalized, _, _ = strings.Cut(normalized, ".")
	parts := strings.Split(normalized, "-")
	switch parts[0] {
	case "zh":
		if slices.Contains(parts, "hant") || !slices.Contains(parts, "hans") && slices.ContainsFunc(parts, func(part string) bool { return part == "tw" || part == "hk" || part == "mo" }) {
			return "zh-TW"
		}
		return "zh-CN"
	case "pt":
		if slices.Contains(parts, "br") {
			return "pt-BR"
		}
	case "en", "ja", "ko", "fr", "de", "es", "ru":
		return parts[0]
	}
	return ""
}

// Bind sets the assembly catalog for this window, including its overlays.
// Call it at the root before building the view. A nil catalog selects the shared copy.
func Bind(c *ui.Context, catalog *Catalog) {
	if catalog == nil {
		catalog = shared
	}
	windowCatalog(c, catalog)
}

// T says key in the frame's language; args are name, value pairs filling
// %{name}. A key missing from a translation falls back to English, and one
// missing everywhere shows as itself (Keys and the tests catch that).
func T(c *ui.Context, key string, args ...any) string {
	return windowCatalog(c, nil).In(c.Locale(), key, args...)
}

// Lookup finds key in the frame's language (falling back to English) and
// reports whether a translation was defined.
func Lookup(c *ui.Context, key string, args ...any) (string, bool) {
	return windowCatalog(c, nil).Lookup(c.Locale(), key, args...)
}

// In looks up shared copy without a window.
func In(lang, key string, args ...any) string {
	return shared.In(lang, key, args...)
}

// In looks up copy in this assembly without a window.
func (c *Catalog) In(lang, key string, args ...any) string {
	if s, ok := c.Lookup(lang, key, args...); ok {
		return s
	}
	return key
}

// Lookup looks up copy in this assembly without a window and reports whether
// the key exists in the target language or English fallback.
func (c *Catalog) Lookup(lang, key string, args ...any) (string, bool) {
	lang = Match(lang)
	s, ok := c.messages[lang][key]
	if !ok {
		if s, ok = c.messages["en"][key]; !ok {
			return "", false
		}
	}
	if key == "app" || strings.Contains(s, "%{app}") {
		name := c.messages[lang]["app"]
		if c.productName != nil {
			if resolved := strings.TrimSpace(c.productName(lang)); resolved != "" {
				name = resolved
			}
		}
		for i := 0; i+1 < len(args); i += 2 {
			if args[i] == "app" {
				name = fmt.Sprint(args[i+1])
				break
			}
		}
		if key == "app" {
			return name, true
		}
		// Substitute into the template only. Names, paths and user text can
		// themselves contain placeholders and must never be interpreted as copy.
		parts := strings.Split(s, "%{app}")
		for i := range parts {
			parts[i] = substitute(parts[i], args)
		}
		return strings.Join(parts, name), true
	}
	return substitute(s, args), true
}

func substitute(s string, args []any) string {
	for i := 0; i+1 < len(args); i += 2 {
		// A few reference strings name their values {name}, without %.
		name, v := fmt.Sprint(args[i]), fmt.Sprint(args[i+1])
		s = strings.ReplaceAll(strings.ReplaceAll(s, "%{"+name+"}", v), "{"+name+"}", v)
	}
	return s
}

// Keys returns the keys of a shared catalog.
func Keys(lang string) []string {
	return slices.Collect(maps.Keys(shared.messages[lang]))
}
