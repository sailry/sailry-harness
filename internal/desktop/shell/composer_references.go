package shell

import (
	"fmt"
	"maps"
)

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
}
