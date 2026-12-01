package shell

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// MarkdownBlockRenderer renders a custom fenced Markdown code block for a
// product-registered language (such as "tasks"). Returning false falls back to
// the standard code block renderer.
type MarkdownBlockRenderer func(c *ui.Context, node protocol.NodeID, code string) bool

// RegisterMarkdownBlock registers a custom Markdown fenced block renderer for
// every window created from this assembly.
func (a *Assembly) RegisterMarkdownBlock(lang string, render MarkdownBlockRenderer) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" || lang == "mermaid" || lang == "card" || render == nil {
		panic(fmt.Sprintf("shell: invalid markdown block registration %q", lang))
	}
	if a.markdownBlocks == nil {
		a.markdownBlocks = make(map[string]MarkdownBlockRenderer)
	}
	if _, dup := a.markdownBlocks[lang]; dup {
		panic(fmt.Sprintf("shell: duplicate markdown block %q", lang))
	}
	a.markdownBlocks[lang] = render
}

// MarkdownBlock returns the registered Markdown block renderer for lang, if any.
func (a *App) MarkdownBlock(lang string) MarkdownBlockRenderer {
	if a == nil {
		return nil
	}
	return a.markdownBlocks[strings.ToLower(strings.TrimSpace(lang))]
}

// MarkdownBlockNames returns all registered custom Markdown block languages.
func (a *App) MarkdownBlockNames() []string {
	if a == nil || len(a.markdownBlocks) == 0 {
		return nil
	}
	names := make([]string, 0, len(a.markdownBlocks))
	for name := range a.markdownBlocks {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (a *App) installMarkdownBlocks(assembly Assembly) {
	a.markdownBlocks = maps.Clone(assembly.markdownBlocks)
}

// LinkDecoration supplies an inline leading icon and optional hover tooltip for
// a custom URL scheme (such as "sailry-task") inside conversation Markdown.
type LinkDecoration struct {
	Icon    *ui.SVG
	Color   ui.Color
	Tooltip string
}

// LinkDecorationFunc resolves an inline decoration for dest on node.
type LinkDecorationFunc func(c *ui.Context, node protocol.NodeID, dest string) (LinkDecoration, bool)

// RegisterLinkDecoration registers an inline icon/tooltip decorator for a
// custom URL scheme across every window created from this assembly.
func (a *Assembly) RegisterLinkDecoration(scheme string, fn LinkDecorationFunc) {
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if scheme == "" || scheme == "http" || scheme == "https" || scheme == "mailto" || scheme == "tel" || fn == nil {
		panic(fmt.Sprintf("shell: invalid link decoration registration %q", scheme))
	}
	if a.linkDecorations == nil {
		a.linkDecorations = make(map[string]LinkDecorationFunc)
	}
	if _, dup := a.linkDecorations[scheme]; dup {
		panic(fmt.Sprintf("shell: duplicate link decoration %q", scheme))
	}
	a.linkDecorations[scheme] = fn
}

// LinkDecorationFor returns the registered decorator for scheme, if any.
func (a *App) LinkDecorationFor(scheme string) LinkDecorationFunc {
	if a == nil {
		return nil
	}
	return a.linkDecorations[strings.ToLower(strings.TrimSpace(scheme))]
}

// LinkDecorationSchemes returns all registered custom link decoration schemes.
func (a *App) LinkDecorationSchemes() []string {
	if a == nil || len(a.linkDecorations) == 0 {
		return nil
	}
	names := make([]string, 0, len(a.linkDecorations))
	for name := range a.linkDecorations {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (a *App) installLinkDecorations(assembly Assembly) {
	a.linkDecorations = maps.Clone(assembly.linkDecorations)
}
