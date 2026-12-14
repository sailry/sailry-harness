package live

import (
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func workspaceLocationsFixture(count int) *Runtime {
	r := &Runtime{controller: &client.Client{}, App: &shell.App{Data: &viewmodel.Data{}}, snapshotRead: true}
	r.snapshotCopy.Node = protocol.NodeID{1}
	r.workspace = &workspaceState{projects: make(map[protocol.WorktreeID]*workspaceProject), admitted: make(map[protocol.WorktreeID]protocol.Worktree)}
	for i := 1; i <= count; i++ {
		id := protocol.ProjectID{byte(i)}
		project := &viewmodel.Project{Host: r.snapshotCopy.Node.String(), ID: id.String()}
		r.App.Data.Projects = append(r.App.Data.Projects, project)
		var main *workspaceProject
		for j, path := range []string{"main", "linked", "other"} {
			tree := protocol.Worktree{ID: protocol.WorktreeID{byte(i), byte(j)}, Project: &id, Main: j == 0, Path: path}
			r.snapshotCopy.Worktrees = append(r.snapshotCopy.Worktrees, tree)
			cached := &workspaceProject{runtime: r, owner: tree}
			r.workspace.projects[tree.ID] = cached
			if tree.Main {
				main = cached
			}
			if j == 1 {
				cached.statusKnown = true
				cached.status.Branch = new("active")
			}
			main.worktrees.Entries = append(main.worktrees.Entries, protocol.GitWorktree{Path: path, Main: tree.Main, Branch: new("listed")})
			project.Conversations = append(project.Conversations, &viewmodel.Conversation{WorktreePath: path})
		}
	}
	return r
}

func BenchmarkProjectWorkspaceLocations(b *testing.B) {
	for _, count := range []int{1, 16} {
		b.Run(fmt.Sprintf("projects=%d", count), func(b *testing.B) {
			r := workspaceLocationsFixture(count)
			r.projectWorkspaceLocations()
			b.ReportAllocs()
			for b.Loop() {
				r.projectWorkspaceLocations()
			}
		})
	}
}

func TestProjectWorkspaceLocations(t *testing.T) {
	r := workspaceLocationsFixture(2)
	project, remote := r.App.Data.Projects[0], r.App.Data.Projects[1]
	remote.Host = (protocol.NodeID{2}).String()
	main := r.workspace.projects[protocol.WorktreeID{1}]
	linked := r.workspace.projects[protocol.WorktreeID{1, 1}]
	other := r.workspace.projects[protocol.WorktreeID{2, 1}]
	other.status.Branch = new("remote")
	main.worktrees.Entries[2].Branch = nil
	r.workspace.admitted[main.owner.ID] = main.owner
	var reads []protocol.WorktreeID
	r.projectLocations = func(reader shell.ProjectLocationReader) {
		reads = append(reads, reader.Main)
	}
	r.projectWorkspaceLocations()
	if _, admitted := r.workspace.admitted[main.owner.ID]; admitted {
		t.Fatal("snapshot worktree still pending admission")
	}
	if len(remote.Worktrees) != 0 || remote.Branch != "" || remote.Conversations[1].Worktree != "" {
		t.Fatal("updated a project on another node")
	}
	previous := project.Worktrees
	if len(previous) != 3 || previous[0].Branch != "listed" || previous[1].Branch != "active" || previous[2].Branch != "other" || project.Branch != "listed" {
		t.Fatalf("incorrect projection: %q, %+v", project.Branch, previous)
	}
	cv := &viewmodel.Conversation{WorktreePath: "linked"}
	project.Conversations = append(project.Conversations, cv)
	r.projectWorkspaceLocations()
	if &previous[0] != &project.Worktrees[0] || cv.Worktree != "active" {
		t.Fatal("stable listing was rebuilt or newly mounted session missed its branch")
	}
	linked.status.Branch, linked.status.Head = nil, new("123456789abcdef")
	r.projectWorkspaceLocations()
	if previous[1].Branch != "active" || project.Worktrees[1].Branch != "1234567" || cv.Worktree != "1234567" {
		t.Fatalf("detached checkout: previous=%+v current=%+v session=%q", previous, project.Worktrees, cv.Worktree)
	}
	main.worktrees.Entries = main.worktrees.Entries[:1]
	main.statusKnown, main.status.Branch = true, new("trunk")
	linked.status.Branch = new("unlisted")
	r.projectWorkspaceLocations()
	if len(project.Worktrees) != 1 || project.Branch != "trunk" || project.Worktrees[0].Branch != "trunk" || cv.Worktree != "unlisted" {
		t.Fatalf("status refresh: %q, %+v, %q", project.Branch, project.Worktrees, cv.Worktree)
	}
	if len(reads) != 1 || reads[0] != main.owner.ID {
		t.Fatalf("unexpected location reads: %v", reads)
	}
}

func TestProjectWorkspaceLocationsWithoutListing(t *testing.T) {
	r := workspaceLocationsFixture(1)
	project := r.App.Data.Projects[0]
	project.Host = ""
	r.workspace.projects[protocol.WorktreeID{1}].worktrees.Entries = nil
	previous := []viewmodel.Worktree{{Path: "main", Main: true}, {Path: "linked", Branch: "old"}}
	project.Worktrees = previous
	r.projectWorkspaceLocations()
	if previous[0].Branch != "" || previous[1].Branch != "old" || project.Worktrees[0].Branch != "main" || project.Worktrees[1].Branch != "active" {
		t.Fatalf("fallback labels: previous=%+v current=%+v", previous, project.Worktrees)
	}
}
