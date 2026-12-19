//go:build mygo1

package panel

import "testing"

type hostRefreshProbe struct{ tree, git int }

func (p *hostRefreshProbe) RefreshFiles()        { p.tree++ }
func (p *hostRefreshProbe) GitSelectionChanged() { p.git++ }

func TestProjectRefreshPublishesExternalChangesOnly(t *testing.T) {
	pr := editorFixture("a", "unchanged")
	probe := new(hostRefreshProbe)
	pr.FileBrowserState(func() any { return probe })
	pr.SetGitWorkspace(GitWorkspaceBinding{State: probe})
	var revision uint64
	pr.FileDirectory.Revision = func() uint64 { return revision }
	pr.Refresh()
	*probe = hostRefreshProbe{}
	for range 12 {
		pr.Refresh()
	}
	if *probe != (hostRefreshProbe{}) {
		t.Fatalf("idle project republished changes: %+v", probe)
	}
	revision++
	pr.Refresh()
	pr.Files.item("a").dirty = true
	pr.Refresh()
	pr.Files.item("a").dirty = false
	pr.Refresh()
	pr.Git.Show("changed.go")
	pr.Refresh()
	pr.Git.SetScope("staged")
	pr.Refresh()
	pr.Refresh()
	if probe.tree != 3 || probe.git != 2 {
		t.Fatalf("missing external changes: %+v", probe)
	}
}
