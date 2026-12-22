package live

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func skillCatalogFixture(t testing.TB, packages, skills int) (*Runtime, *viewmodel.Conversation, *composer.State) {
	t.Helper()
	id := protocol.SessionID{2}
	snapshot := protocol.Snapshot{Node: protocol.NodeID{1}, Sessions: []protocol.Session{{ID: id, Revision: 1}}}
	teams := newTeamState()
	for i := range packages {
		summary := protocol.PluginSummary{Name: fmt.Sprintf("package-%03d", i), Digest: fmt.Sprintf("%064x", i), SettingsRevision: 1, Enabled: true}
		snapshot.Plugins = append(snapshot.Plugins, summary)
		info := protocol.PluginInfo{Summary: summary}
		for j := range skills {
			name := fmt.Sprintf("build-%03d-%03d", i, j)
			info.Skills = append(info.Skills, protocol.PluginSkill{Name: name, Description: strings.Repeat("Build and validate a workspace with "+name+". ", 5)})
		}
		teams.storeSkillPackage(info)
	}
	controller := client.New(&conversationTestTransport{snapshot: snapshot})
	t.Cleanup(func() { controller.Close() })
	r := &Runtime{
		controller: controller, Preferences: &preferences.Store{}, App: &shell.App{},
		teams: teams, packages: newPackageState(),
		snapshotRead: true, snapshotCopy: snapshot, snapshotRevision: controller.Revision(),
	}
	return r, &viewmodel.Conversation{ID: id.String()}, composer.New("")
}

// Streaming replies repeatedly project the same references while only the transcript changes.
func BenchmarkComposerCatalogStreamSkills(b *testing.B) {
	for _, size := range []struct{ packages, skills int }{{64, 1}, {64, 16}} {
		b.Run(fmt.Sprintf("%dx%d", size.packages, size.skills), func(b *testing.B) {
			r, cv, comp := skillCatalogFixture(b, size.packages, size.skills)
			_, commands := r.scopedCatalogReferences(cv, comp, nil, false)
			_, next := r.scopedCatalogReferences(cv, comp, nil, false)
			if !sameReferenceSlice(commands, next) || len(commands) < size.packages*size.skills {
				b.Fatal("skill commands missing or rebuilt")
			}
			b.ReportAllocs()
			for b.Loop() {
				r.scopedCatalogReferences(cv, comp, nil, false)
			}
		})
	}
}

func TestComposerCatalogLoadedSkillUpdates(t *testing.T) {
	r, cv, comp := skillCatalogFixture(t, 1, 1)
	r.teams.locale = "en"
	commands := func() []composer.Reference {
		_, rows := r.scopedCatalogReferences(cv, comp, nil, false)
		return rows
	}
	expect := func(label string) []composer.Reference {
		t.Helper()
		rows := commands()
		if !slices.ContainsFunc(rows, func(row composer.Reference) bool { return row.Kind == composer.Skill && row.Label == label }) {
			t.Fatalf("missing skill label %q", label)
		}
		return rows
	}
	ref := packageReference(r.snapshot().Plugins[0])
	info := r.teams.skills[ref].info
	delete(r.teams.skills, ref)
	r.teams.skillReads[ref] = true
	if slices.ContainsFunc(commands(), func(row composer.Reference) bool { return row.Kind == composer.Skill }) {
		t.Fatal("pending read supplied skill commands")
	}
	r.teams.storeSkillPackage(info)
	first := expect("/" + info.Skills[0].Name)
	info.Skills = slices.Clone(info.Skills)
	info.Skills[0].DisplayLocales = map[string]string{"en": "Compile", "zh-CN": "Build-CN"}
	r.teams.storeSkillPackage(info)
	refreshed := expect("/Compile")
	if sameReferenceSlice(first, refreshed) {
		t.Fatal("changed skill retained old commands")
	}
	info.Summary.SettingsRevision++
	r.teams.storeSkillPackage(info)
	if !sameReferenceSlice(refreshed, commands()) {
		t.Fatal("a different package revision rebuilt active commands")
	}
	r.teams.locale = "zh-CN"
	expect("/Build-CN")
}
