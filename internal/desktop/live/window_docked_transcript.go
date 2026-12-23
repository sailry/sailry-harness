package live

import (
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Contact avatars and footer metadata follow host updates, not message
// deltas. Inline results already have their own per-card bindings.
func (x *conversationActions) ObserveDockedDetails()  { x.r.App.Observe() }
func (a *dockedHistoryActions) ObserveDockedDetails() { a.live.ObserveDockedDetails() }

// DockedResourceRevision identifies the resources retained by this mounted
// feed. The same session may also be mounted in another panel with its own
// file actions. A missing or provisional binding cannot authorize reuse.
func (x *conversationActions) DockedResourceRevision() (uint64, string) {
	id, err := protocol.ParseSessionID(x.cv.ID)
	if err != nil {
		return 0, ""
	}
	feed := x.r.conversationFeeds[id]
	if feed == nil || feed.bound == nil {
		return 0, ""
	}
	return x.dockedScope(x.feedResources(feed))
}

// Opening and disconnected pages can retain a row only while the panel
// owns the preview. previewRevision also verifies the offline feed and access.
func (x *conversationActions) DockedPreviewRevision() (uint64, string) {
	p := x.r.conversationPresentations[x.cv]
	if (!p.preview && !p.offline) || p.overlay != nil {
		return 0, ""
	}
	return x.dockedScope(x.previewRevision())
}

func (x *conversationActions) dockedScope(revision uint64) (uint64, string) {
	var scope string
	if source := x.resourceSource; source != nil {
		if source.retired || source.owner != x.r || source.session != x.cv.ID {
			return 0, ""
		}
		scope = source.id
		if scope == "" {
			// A fresh unadmitted panel differs from an unscoped view. It
			// cannot retain authorized actions from a previous source.
			scope = "unadmitted"
		}
	}
	return revision, scope
}

// History owns a separate read-only projection. Forward only the transcript
// identities and clocks, never a writable action interface.
func (a *dockedHistoryActions) DockedTextGeneration() (uint64, uint64) {
	x := a.live
	p := x.r.conversationPresentations[x.cv]
	if p.preview || p.offline || p.overlay != nil {
		return 0, 0
	}
	return p.generation, x.r.dockedCatalogRevision()
}

func (a *dockedHistoryActions) DockedPreviewRevision() (uint64, string) {
	return a.live.DockedPreviewRevision()
}

func (a *dockedHistoryActions) DockedResourceRevision() (uint64, string) {
	return a.live.DockedResourceRevision()
}

func (a *dockedHistoryActions) TranscriptClock(row int) (time.Time, time.Time) {
	return a.live.TranscriptClock(row)
}

type dockedRole struct {
	id           protocol.RoleID
	name, avatar string
}

type dockedTeam struct {
	id      protocol.TeamID
	name    string
	members []protocol.RoleID
}

// Share the speaker lookup across all mounted rows on the UI thread.
// A read marker in another session must not change the speaker revision.
type dockedCatalog struct {
	inventory, revision uint64
	roles               []dockedRole
	teams               []dockedTeam
}

func (d *dockedCatalog) matches(snapshot protocol.Snapshot) bool {
	if len(d.roles) != len(snapshot.Roles) || len(d.teams) != len(snapshot.Teams) {
		return false
	}
	for i, role := range snapshot.Roles {
		if d.roles[i] != (dockedRole{role.ID, role.Name, roleAvatar(role.Appearance)}) {
			return false
		}
	}
	for i, team := range snapshot.Teams {
		old := d.teams[i]
		if old.id != team.ID || old.name != team.Name || !slices.Equal(old.members, team.Members) {
			return false
		}
	}
	return true
}

func (r *Runtime) dockedCatalogRevision() uint64 {
	index := &r.snapshotIndex
	revision := r.controller.Revision()
	index.mu.Lock()
	defer index.mu.Unlock()
	d := &index.speakers
	if d.revision != 0 && d.inventory == revision {
		return d.revision
	}
	r.refreshSnapshotLocked(revision)
	snapshot := r.snapshotCopy
	d.inventory = r.snapshotRevision
	if d.revision == 0 || !d.matches(snapshot) {
		d.revision++
		d.roles = make([]dockedRole, len(snapshot.Roles))
		for i, role := range snapshot.Roles {
			d.roles[i] = dockedRole{role.ID, role.Name, roleAvatar(role.Appearance)}
		}
		d.teams = make([]dockedTeam, len(snapshot.Teams))
		for i, team := range snapshot.Teams {
			d.teams[i] = dockedTeam{team.ID, team.Name, slices.Clone(team.Members)}
		}
	}
	return d.revision
}
