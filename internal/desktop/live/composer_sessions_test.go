package live

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSnapshotSessionAndDeferredReferences(t *testing.T) {
	source, parents := childPanelFixture(t, 48, 2)
	pid := protocol.ProjectID{42}
	for i := range source.snapshot.Sessions {
		source.snapshot.Sessions[i].Project = &pid
	}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	r := &Runtime{controller: controller}
	id := parents[0].String()
	current, ok := r.session(id)
	if !ok || current.Project == nil {
		t.Fatal("missing current project session")
	}
	project := current.Project.String()
	catalog := r.composerCatalog(id)
	catalog.referencesKey.project = project
	page, ok := sessionReferencePage(r.visibleSessions(), id, project, false)
	if !ok || page.Children != nil {
		t.Fatal("large session lists should wait for the picker")
	}
	catalog.references = []composer.Reference{page}
	load := r.sessionReferenceChildren(id)
	rows, ok := load(page)
	if !ok || len(rows) != len(source.snapshot.Sessions)-1 || rows[0].ID != source.snapshot.Sessions[1].ID.String() {
		t.Fatalf("incorrect session selection or order: %d", len(rows))
	}
	if again, ok := load(page); !ok || !sameReferenceSlice(rows, again) {
		t.Fatal("open picker rebuilt its unchanged rows")
	}
	if _, ok := load(composer.Reference{Kind: composer.Page, ID: "sessions", Source: "entity:fixture"}); ok {
		t.Fatal("picker intercepted a module page")
	}
	pending := current
	pending.Revision++
	r.admittedSessions = map[string]protocol.Session{id: pending}
	if got, ok := r.session(id); !ok || got.Revision != pending.Revision {
		t.Fatal("cached session displaced a newer admission")
	}
	other := protocol.ProjectID{99}
	sessions := slices.Clone(source.snapshot.Sessions)
	sessions[1].Archived = true
	sessions[2].Project = &other
	sessions[3].Project = nil
	sessions[4].Activity.Title = "Renamed"
	sessions[0].Revision = pending.Revision + 1
	sessions[0], sessions[5] = sessions[5], sessions[0]
	removed := sessions[6].ID
	source.snapshot.Sessions = append(sessions[:6:6], sessions[7:]...)
	if err := controller.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.session(id); !ok || got.Revision != sessions[5].Revision || got.ID != current.ID {
		t.Fatal("session index survived reordered snapshot")
	}
	if _, ok := r.session(removed.String()); ok {
		t.Fatal("removed session remained indexed")
	}
	r.confirmedRemovals = map[protocol.NodeID]map[protocol.SessionID]bool{controller.Target(): {sessions[0].ID: true}}
	catalog.sessionRows = nil
	rows, ok = load(page)
	if !ok || len(rows) != len(sessions)-6 || rows[0].Label != "Renamed" {
		t.Fatalf("stale menu: %d", len(rows))
	}
	inline, ok := sessionReferencePage(r.visibleSessions(), id, other.String(), false)
	if !ok || len(inline.Children) != 1 || inline.Children[0].ID != sessions[2].ID.String() {
		t.Fatal("wrong project in inline picker")
	}
	catalog.references = []composer.Reference{inline}
	if got, ok := load(page); !ok || !sameReferenceSlice(got, inline.Children) {
		t.Fatal("old page lost the current project scope")
	}
	catalog.references = nil
	if got, ok := load(page); !ok || len(got) != 0 {
		t.Fatal("stale picker exposed removed sessions")
	}
}
