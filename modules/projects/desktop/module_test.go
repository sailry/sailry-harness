package projectsdesktop

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	memorydesktop "github.com/sailry/sailry-harness/modules/memory/desktop"
)

func TestRegisterEnablesProjectsAndMemoryKindScope(t *testing.T) {
	assembly := shell.Assemble(Register)
	if !assembly.EnableProjects {
		t.Fatal("Register did not set Assembly.EnableProjects")
	}
	if !memorydesktop.IsKindRegistered("project") {
		t.Fatal("Register did not register \"project\" memory kind")
	}
	if !memorydesktop.IsScopeRegistered("project") {
		t.Fatal("Register did not register \"project\" memory scope")
	}
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
	if !app.ProjectsEnabled() {
		t.Fatal("app.ProjectsEnabled() = false, want true")
	}
	if app.HomePage() != PageID || app.Page != PageID {
		t.Fatalf("HomePage=%q Page=%q, want %q", app.HomePage(), app.Page, PageID)
	}
	order, _ := app.FeaturePreferences()
	if !slices.Contains(order, string(PageID)) {
		t.Fatalf("rail features = %v, want %q present", order, PageID)
	}
}
