//go:build mygo1

package shell

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// EntityReferenceItem is one product-owned item offered in the composer's `@`
// mention picker under a registered EntityReferenceProvider.
type EntityReferenceItem struct {
	Type        string
	ID          string
	Project     string
	Label       string
	Description string
	Badge       string
	Summary     string
	Alias       string
	DotColor    s.Color
	Icon        *ui.SVG
	// Page opens another level instead of inserting a reference. The provider
	// receives this opaque key only when the user enters the page.
	Page string
	// Current offers the page itself as a localized Select current row.
	Current bool
	// Selection inserts every member as an independent chip. Label is the
	// localized row key, not an entity sent to the model.
	Selection []EntityReferenceItem
}

// EntityReferenceDrag transfers native project context, never file data.
// Only the originating window, node, project and registered provider match.
type EntityReferenceDrag struct {
	App      *App
	Node     protocol.NodeID
	Provider string
	Item     EntityReferenceItem
}

// EntityReferenceRead runs off the UI thread. Use do only for read-only
// queries against the conversation's execution Node.
type EntityReferenceRead func(ctx context.Context, do func(context.Context, protocol.Command) (protocol.Output, error)) ([]EntityReferenceItem, error)

// EntityReferenceProvider registers a dynamic `@` mention category (for
// example, board tasks) without coupling Harness to product item types.
type EntityReferenceProvider struct {
	ID    string
	Label string
	Key   bool
	Group string
	Icon  *ui.SVG
	Alias string
	Items func(node protocol.NodeID) []EntityReferenceItem
	// ProjectItems is the lazy alternative to Items. Capture window state on
	// the UI thread on page entry (page is empty for the root).
	ProjectItems func(app *App, node protocol.NodeID, project, page string) EntityReferenceRead
}

// ComposerReference identifies an optional composer `@` mention category that
// an assembled product module enables on a Desktop window.
type ComposerReference string

const (
	// ComposerReferenceDatabases enables the Databases category in the `@`
	// mention picker.
	ComposerReferenceDatabases ComposerReference = "databases"
	// ComposerReferenceSSH enables the SSH connections category in the `@`
	// mention picker.
	ComposerReferenceSSH ComposerReference = "ssh"
)

func validComposerReference(kind ComposerReference) bool {
	switch kind {
	case ComposerReferenceDatabases, ComposerReferenceSSH:
		return true
	default:
		return false
	}
}

// RegisterComposerReference declares an optional `@` mention category for every
// window created from this assembly.
func (a *Assembly) RegisterComposerReference(kind ComposerReference) {
	if !validComposerReference(kind) {
		panic(fmt.Sprintf("shell: unknown composer reference %q", kind))
	}
	if a.HasComposerReference(kind) {
		panic(fmt.Sprintf("shell: duplicate composer reference %q", kind))
	}
	if a.composerReferences == nil {
		a.composerReferences = make(map[ComposerReference]bool)
	}
	a.composerReferences[kind] = true
}

// HasComposerReference reports whether this assembly registered the given
// optional composer `@` mention category.
func (a Assembly) HasComposerReference(kind ComposerReference) bool {
	return a.composerReferences[kind]
}

// HasComposerReference reports whether this window's assembly registered the
// given optional composer `@` mention category.
func (a *App) HasComposerReference(kind ComposerReference) bool {
	return a != nil && a.composerReferences[kind]
}

func (a *App) installComposerReferences(assembly Assembly) {
	a.composerReferences = maps.Clone(assembly.composerReferences)
	a.entityReferences = slices.Clone(assembly.entityReferences)
}

// RegisterEntityReferenceProvider registers a product-owned `@` mention
// category for every window created from this assembly.
func (a *Assembly) RegisterEntityReferenceProvider(provider EntityReferenceProvider) {
	provider.ID = strings.TrimSpace(provider.ID)
	if provider.ID == "" || strings.TrimSpace(provider.Label) == "" || (provider.Items == nil) == (provider.ProjectItems == nil) {
		panic(fmt.Sprintf("shell: invalid entity reference provider %q", provider.ID))
	}
	if slices.ContainsFunc(a.entityReferences, func(existing EntityReferenceProvider) bool { return existing.ID == provider.ID }) {
		panic(fmt.Sprintf("shell: duplicate entity reference provider %q", provider.ID))
	}
	a.entityReferences = append(a.entityReferences, provider)
}

// EntityReferenceProviders returns all registered product `@` mention providers.
func (a *App) EntityReferenceProviders() []EntityReferenceProvider {
	if a == nil {
		return nil
	}
	return a.entityReferences
}
