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
