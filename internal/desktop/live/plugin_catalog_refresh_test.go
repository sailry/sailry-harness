package live

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func pluginCatalogFixture(t testing.TB, count int) *Runtime {
	t.Helper()
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	for i := range count {
		summary := protocol.DefaultPluginSummary()
		summary.Name, summary.Digest = fmt.Sprintf("fixture-%d", i), strings.Repeat("a", 64)
		summary.Revision, summary.Enabled, summary.Version = 1, true, new("1.0.0")
		snapshot.Plugins = append(snapshot.Plugins, summary)
	}
	r := pluginWindowFixture(t, &pluginViewTestNode{snapshot: snapshot})
	for _, summary := range snapshot.Plugins {
		info := protocol.DefaultPluginInfo()
		info.Summary = summary
		info.Extension = new(protocol.DefaultPluginExtension())
		info.Extension.Actions = []protocol.PluginAction{protocol.PluginActionReadConversation}
		info.Skills = []protocol.PluginSkill{{Name: "fixture"}}
		r.packages.infos[summary.Name] = info
	}
	return r
}

func TestPluginCatalogUnrelatedDeliveries(t *testing.T) {
	r := pluginCatalogFixture(t, 4)
	first := r.pluginViewList()
	for range 4 {
		r.delivered++
		next := r.pluginViewList()
		if len(next) != 4 || &next[0] != &first[0] {
			t.Fatal("unrelated delivery rebuilt the plugin catalog")
		}
	}
	// A new Node snapshot can contain equal summaries with new pointers.
	r.snapshotCopy.Plugins = slices.Clone(r.snapshotCopy.Plugins)
	r.snapshotCopy.Plugins[0].Version = new("1.0.0")
	r.delivered++
	if next := r.pluginViewList(); &next[0] != &first[0] {
		t.Fatal("an equal summary replaced the catalog")
	}
}

func TestPluginCatalogRefresh(t *testing.T) {
	r := pluginCatalogFixture(t, 3)
	before := r.pluginViewList()
	name := before[1].Summary.Name
	read := func() []protocol.PluginInfo {
		r.delivered++
		return r.pluginViewList()
	}
	// Installed metadata can change without a digest or summary change.
	info := r.packages.infos[name]
	info.Extension = new(*info.Extension)
	info.Extension.Actions = nil
	r.packages.infos[name] = info
	if next := read(); len(next[1].Extension.Actions) != 0 || len(before[1].Extension.Actions) != 1 {
		t.Fatal("stale capabilities or mutation of a published catalog")
	}
	info.Skills = []protocol.PluginSkill{{Name: "updated"}}
	r.packages.infos[name] = info
	if next := read(); next[1].Skills[0].Name != "updated" {
		t.Fatal("stale skill metadata")
	}
	summaries := slices.Clone(r.snapshotCopy.Plugins)
	summaries[1].Enabled = false
	summaries[1].Compatibility = protocol.PluginCompatibility{Kind: "unsupported", Data: protocol.PluginCompatibilityUnsupportedPayload{Reason: "changed"}}
	r.snapshotCopy.Plugins = summaries
	if next := read(); next[1].Summary.Enabled || next[1].Summary.Compatibility.Kind != "unsupported" {
		t.Fatal("stale summary")
	}
	summaries = slices.Clone(summaries)
	slices.Reverse(summaries)
	r.snapshotCopy.Plugins = summaries
	if next := read(); next[0].Summary.Name != before[2].Summary.Name || next[2].Summary.Name != before[0].Summary.Name {
		t.Fatal("stale package order")
	}
	r.packages.removed[summaries[2].Name] = summaries[2].Revision
	if next := read(); len(next) != 2 || len(before) != 3 {
		t.Fatal("trailing removal was lost")
	}
	summaries = slices.Clone(summaries)
	summaries[1].Digest = strings.Repeat("b", 64)
	r.snapshotCopy.Plugins = summaries
	r.packages.reads[name] = true
	if next := read(); len(next) != 1 {
		t.Fatal("stale package retained during an upgrade")
	}
	delete(r.packages.reads, name)
	info.Summary = summaries[1]
	r.packages.infos[name] = info
	if next := read(); len(next) != 2 || next[1].Summary.Digest != info.Summary.Digest {
		t.Fatal("new package metadata was not published")
	}
}

func TestPluginCatalogMissingMetadata(t *testing.T) {
	r := pluginCatalogFixture(t, 2)
	first := r.pluginViewList()
	last := first[1].Summary
	delete(r.packages.infos, last.Name)
	r.packages.failures[last.Name] = packageVersion(last)
	r.delivered++
	remaining := r.pluginViewList()
	if len(remaining) != 1 || r.packages.reads[last.Name] {
		t.Fatal("missing metadata was retained or a failed version was retried")
	}
	// The visible catalog stays the same, but the package can now be read.
	delete(r.packages.failures, last.Name)
	r.delivered++
	if next := r.pluginViewList(); len(next) != 1 || &next[0] != &remaining[0] || !r.packages.reads[last.Name] {
		t.Fatal("a pending metadata read replaced the catalog or was skipped")
	}
	r.packages.removed[first[0].Summary.Name] = first[0].Summary.Revision
	r.delivered++
	if next := r.pluginViewList(); next != nil || r.pluginCatalog != nil {
		t.Fatal("retained an empty catalog")
	}
}

func BenchmarkPluginCatalogDelivery(b *testing.B) {
	r := pluginCatalogFixture(b, 32)
	r.pluginViewList()
	b.ReportAllocs()
	for b.Loop() {
		r.delivered++
		r.pluginViewList()
	}
}
