package viewmodel

import (
	"testing"
	"time"
)

func TestDataMostRecentProject(t *testing.T) {
	now := time.Now()
	older := &Project{
		ID:           "old",
		Host:         "local",
		LastSyncedAt: now.Add(-2 * time.Hour),
		Conversations: []*Conversation{
			{ID: "c1", Updated: now.Add(-1 * time.Hour)},
			{ID: "draft/9", Updated: now.Add(time.Hour)}, // drafts must be ignored
		},
	}
	newer := &Project{
		ID:           "new",
		Host:         "remote",
		LastSyncedAt: now.Add(-3 * time.Hour),
		Conversations: []*Conversation{
			{ID: "c2", Updated: now.Add(-10 * time.Minute)},
		},
	}
	d := &Data{Projects: []*Project{older, newer}}
	if got := d.MostRecentProject("local"); got != newer {
		t.Fatalf("MostRecentProject = %+v, want newer", got)
	}

	// Tie-breaking prefers preferredNode when timestamps are equal/zero.
	pRemote := &Project{ID: "r", Host: "remote"}
	pLocal := &Project{ID: "l", Host: "local"}
	dTie := &Data{Projects: []*Project{pRemote, pLocal}}
	if got := dTie.MostRecentProject("local"); got != pLocal {
		t.Fatalf("MostRecentProject tie-break = %+v, want pLocal", got)
	}

	// Empty project list returns nil.
	if got := (&Data{}).MostRecentProject("local"); got != nil {
		t.Fatalf("MostRecentProject on empty = %+v, want nil", got)
	}
}
