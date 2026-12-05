package client

import (
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func BenchmarkClientSnapshotVsReadSnapshot(b *testing.B) {
	snap := protocol.DefaultSnapshot()
	for i := 0; i < 40; i++ {
		snap.Projects = append(snap.Projects, protocol.Project{
			ID:   protocol.NewProjectID(),
			Name: fmt.Sprintf("Project %d", i),
			Path: fmt.Sprintf("/workspace/project-%d", i),
		})
		snap.Sessions = append(snap.Sessions, protocol.Session{
			ID: protocol.NewSessionID(),
		})
	}
	c := &Client{project: &Projection{snapshot: &snap}, revision: 1}

	b.Run("ReadSnapshotZeroCopy", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s, _ := c.ReadSnapshot()
			if len(s.Projects) != 40 {
				b.Fatal("unexpected snapshot")
			}
		}
	})

	b.Run("SnapshotReflectClone", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := c.Snapshot()
			if len(s.Projects) != 40 {
				b.Fatal("unexpected snapshot")
			}
		}
	})
}
