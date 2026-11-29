package native_test

import (
	"testing"

	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func TestComposerReferenceRegistration(t *testing.T) {
	var empty native.Assembly
	if empty.HasComposerReference(native.ComposerReferenceDatabases) || empty.HasComposerReference(native.ComposerReferenceSSH) {
		t.Fatal("empty assembly unexpectedly registered connection references")
	}
	dbOnly := native.Assemble(func(a *native.Assembly) {
		a.RegisterComposerReference(native.ComposerReferenceDatabases)
	})
	if !dbOnly.HasComposerReference(native.ComposerReferenceDatabases) || dbOnly.HasComposerReference(native.ComposerReferenceSSH) {
		t.Fatal("databases-only assembly did not match expected registration")
	}
	both := native.Assemble(
		func(a *native.Assembly) { a.RegisterComposerReference(native.ComposerReferenceDatabases) },
		func(a *native.Assembly) { a.RegisterComposerReference(native.ComposerReferenceSSH) },
	)
	if !both.HasComposerReference(native.ComposerReferenceDatabases) || !both.HasComposerReference(native.ComposerReferenceSSH) {
		t.Fatal("full assembly did not expose both connection references")
	}
}
