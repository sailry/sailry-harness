package shell

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestComposerReferenceAssemblyRegistration(t *testing.T) {
	t.Run("defaults omit optional categories", func(t *testing.T) {
		var assembly Assembly
		if assembly.HasComposerReference(ComposerReferenceDatabases) || assembly.HasComposerReference(ComposerReferenceSSH) {
			t.Fatal("empty assembly reported optional composer references")
		}
		app := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
		if app.HasComposerReference(ComposerReferenceDatabases) || app.HasComposerReference(ComposerReferenceSSH) {
			t.Fatal("empty window reported optional composer references")
		}
	})

	t.Run("registration is independent and cloned per window", func(t *testing.T) {
		assembly := Assemble(func(a *Assembly) {
			a.RegisterComposerReference(ComposerReferenceDatabases)
		})
		if !assembly.HasComposerReference(ComposerReferenceDatabases) || assembly.HasComposerReference(ComposerReferenceSSH) {
			t.Fatal("databases-only assembly did not keep SSH omitted")
		}
		app := NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
		assembly.RegisterComposerReference(ComposerReferenceSSH)
		if !app.HasComposerReference(ComposerReferenceDatabases) || app.HasComposerReference(ComposerReferenceSSH) {
			t.Fatal("mutating assembly after window creation affected an existing window")
		}
	})

	t.Run("rejects unknown kind", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("unknown composer reference kind was not rejected")
			}
		}()
		var assembly Assembly
		assembly.RegisterComposerReference("unknown")
	})

	t.Run("rejects duplicate registration", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("duplicate composer reference registration was not rejected")
			}
		}()
		Assemble(
			func(a *Assembly) { a.RegisterComposerReference(ComposerReferenceSSH) },
			func(a *Assembly) { a.RegisterComposerReference(ComposerReferenceSSH) },
		)
	})
}

func TestSampleComposerConnectionReferencesFollowAssembly(t *testing.T) {
	hasRef := func(refs []composer.Reference, id string) bool {
		return slices.ContainsFunc(refs, func(ref composer.Reference) bool { return ref.ID == id })
	}
	hasConnGroup := func(refs []composer.Reference) bool {
		return slices.ContainsFunc(refs, func(ref composer.Reference) bool { return ref.Group == "reference_group_connections" })
	}

	for _, variant := range []struct {
		name               string
		assembly           Assembly
		wantDatabases, ssh bool
	}{
		{name: "empty"},
		{
			name: "databases only",
			assembly: Assemble(func(a *Assembly) {
				a.RegisterComposerReference(ComposerReferenceDatabases)
			}),
			wantDatabases: true,
		},
		{
			name: "ssh only",
			assembly: Assemble(func(a *Assembly) {
				a.RegisterComposerReference(ComposerReferenceSSH)
			}),
			ssh: true,
		},
		{
			name: "both",
			assembly: Assemble(func(a *Assembly) {
				a.RegisterComposerReference(ComposerReferenceDatabases)
				a.RegisterComposerReference(ComposerReferenceSSH)
			}),
			wantDatabases: true,
			ssh:           true,
		},
	} {
		t.Run(variant.name, func(t *testing.T) {
			for _, demo := range []bool{false, true} {
				mode := "preview"
				var app *App
				if demo {
					mode = "demo"
					app = NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, variant.assembly)
					app.enterDemo("en")
				} else {
					app = NewWithAssembly(preview.Load(), variant.assembly)
				}
				t.Run(mode, func(t *testing.T) {
					cv := app.Data.Find(app.Sidebar.Selected)
					if cv == nil {
						t.Fatal("sample window has no selected conversation")
					}
					ctx := app.sampleComposer(cv, app.Composer(cv.ID))
					if got := hasRef(ctx.References, "databases"); got != variant.wantDatabases {
						t.Fatalf("databases ref = %v, want %v", got, variant.wantDatabases)
					}
					if got := hasRef(ctx.References, "ssh"); got != variant.ssh {
						t.Fatalf("ssh ref = %v, want %v", got, variant.ssh)
					}
					if got := hasConnGroup(ctx.References); got != (variant.wantDatabases || variant.ssh) {
						t.Fatalf("connections group = %v, want %v", got, variant.wantDatabases || variant.ssh)
					}
				})
			}
		})
	}
}
