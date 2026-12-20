package shell

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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

// ReplyBlockRenderer receives a sender only for a writable transcript. A nil
// sender must still allow history and previews to show the block read-only.
type ReplyBlockRenderer func(c *ui.Context, code string, send func(text string, settled func(bool)) bool) bool

func (a *Assembly) RegisterReplyBlock(lang string, render ReplyBlockRenderer) {
	if render == nil {
		panic("shell: nil reply block renderer")
	}
	lang = strings.ToLower(strings.TrimSpace(lang))
	a.RegisterMarkdownBlock(lang, func(c *ui.Context, _ protocol.NodeID, code string) bool {
		return render(c, code, nil)
	})
	if a.replyBlocks == nil {
		a.replyBlocks = make(map[string]ReplyBlockRenderer)
	}
	a.replyBlocks[lang] = render
}

// ReplyBlocks is the window's immutable set of interactive reply renderers.
func (a *App) ReplyBlocks() map[string]ReplyBlockRenderer { return a.replyBlocks }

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
	a.replyBlocks = maps.Clone(assembly.replyBlocks)
}

// LinkDecoration supplies an inline leading icon or custom artwork, optional
// hover tooltip, and interactivity declaration for a custom URL scheme (such as
// "sailry-bot" or "sailry-task") inside conversation Markdown.
type LinkDecoration struct {
	Icon  *ui.SVG
	Color s.Color
	// Draw optionally paints custom leading inline artwork (such as a multi-color
	// Bot avatar) into r, taking precedence over monochrome Icon when non-nil.
	Draw    func(p *ui.Painter, r ui.Rect)
	Tooltip string
	// HideTooltip suppresses the tooltip entirely, including Markdown's default
	// raw-URL fallback.
	HideTooltip bool
	// NonInteractive marks the decorated link as a non-clickable inline badge:
	// no pointer cursor, no hover highlight, no click handler, no link context
	// menu, and no raw-URL fallback tooltip.
	NonInteractive bool
}

// LinkDecorationFunc resolves an inline decoration for dest on node.
type LinkDecorationFunc func(c *ui.Context, node protocol.NodeID, dest string) (LinkDecoration, bool)

// LinkSchemeSpec declares a custom URL scheme's visual decoration, clickability,
// and optional click handler in one registration.
type LinkSchemeSpec struct {
	// Scheme is the lowercase URL scheme name (e.g. "sailry-bot", "sailry-task").
	Scheme string
	// Decorate resolves the inline leading icon/artwork, tooltip, and per-link
	// interactivity for destinations of this scheme.
	Decorate LinkDecorationFunc
	// Clickable declares whether links of this scheme can be clicked. When false,
	// links render as static inline badges without pointer cursor, hover
	// highlight, click handler, or link context menu.
	Clickable bool
	// Handler opens clicked links when Clickable is true.
	Handler LinkHandler
}

type linkDecorationEntry struct {
	priority int
	fn       LinkDecorationFunc
}

func normalizeCustomLinkScheme(scheme string) (string, bool) {
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if scheme == "" || scheme == "http" || scheme == "https" || scheme == "mailto" || scheme == "tel" {
		return "", false
	}
	return scheme, true
}

// RegisterLinkDecoration registers an inline icon/tooltip decorator at priority
// zero for a custom URL scheme across every window created from this assembly.
func (a *Assembly) RegisterLinkDecoration(scheme string, fn LinkDecorationFunc) {
	a.RegisterLinkDecorationWithPriority(scheme, 0, fn)
}

// RegisterLinkDecorationWithPriority registers an inline decorator for a custom
// URL scheme at priority. A duplicate at the same priority panics; a higher
// priority replaces a lower-priority decorator.
func (a *Assembly) RegisterLinkDecorationWithPriority(scheme string, priority int, fn LinkDecorationFunc) {
	norm, ok := normalizeCustomLinkScheme(scheme)
	if !ok || fn == nil {
		panic(fmt.Sprintf("shell: invalid link decoration registration %q", scheme))
	}
	if a.linkDecorations == nil {
		a.linkDecorations = make(map[string]linkDecorationEntry)
	}
	if prev, dup := a.linkDecorations[norm]; dup {
		if prev.priority == priority {
			panic(fmt.Sprintf("shell: duplicate link decoration %q", norm))
		}
		if priority < prev.priority {
			return
		}
	}
	a.linkDecorations[norm] = linkDecorationEntry{priority: priority, fn: fn}
}

// RegisterLinkScheme declares a custom URL scheme's decoration, clickability,
// and optional click handler at priority zero.
func (a *Assembly) RegisterLinkScheme(spec LinkSchemeSpec) {
	a.RegisterLinkSchemeWithPriority(0, spec)
}

// RegisterLinkSchemeWithPriority declares a custom URL scheme's decoration,
// clickability, and optional click handler at priority.
func (a *Assembly) RegisterLinkSchemeWithPriority(priority int, spec LinkSchemeSpec) {
	scheme, ok := normalizeCustomLinkScheme(spec.Scheme)
	if !ok {
		panic(fmt.Sprintf("shell: invalid link scheme registration %q", spec.Scheme))
	}
	if spec.Clickable && spec.Handler != nil {
		a.RegisterLinkHandlerWithPriority(LinkRoute{Kind: LinkScheme, Name: scheme}, priority, spec.Handler)
	}
	if spec.Decorate != nil || !spec.Clickable {
		decorate := spec.Decorate
		clickable := spec.Clickable
		a.RegisterLinkDecorationWithPriority(scheme, priority, func(c *ui.Context, node protocol.NodeID, dest string) (LinkDecoration, bool) {
			if decorate == nil {
				return LinkDecoration{NonInteractive: !clickable}, true
			}
			dec, ok := decorate(c, node, dest)
			if !ok {
				if !clickable {
					return LinkDecoration{NonInteractive: true}, true
				}
				return LinkDecoration{}, false
			}
			if !clickable {
				dec.NonInteractive = true
			}
			return dec, true
		})
	}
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
	if len(assembly.linkDecorations) == 0 {
		a.linkDecorations = nil
		return
	}
	a.linkDecorations = make(map[string]LinkDecorationFunc, len(assembly.linkDecorations))
	for scheme, entry := range assembly.linkDecorations {
		if entry.fn != nil {
			a.linkDecorations[scheme] = entry.fn
		}
	}
}
