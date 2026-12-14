package botdesktop

import (
	"cmp"
	"reflect"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// Keep desks in snapshot order (also the tie-breaking input to SortFunc).
// Snapshot pointers, cursors and revisions alone do not identify UI changes.
type contactCatalog struct {
	node    protocol.NodeID
	desks   []catalogDesk
	ordered []*catalogDesk
	roles   map[protocol.RoleID]*catalogDesk
	teams   map[protocol.TeamID]*catalogDesk
	builtin *catalogDesk
	skills  []string
}

type catalogDesk struct {
	contact          ContactView
	index            int // position in the sorted sidebar
	active, archived deskSessions
	current          *viewapi.Session
	currentID        string
	avatar           string
	revision         uint64
	last             int64
}

func (p *controller) resetCatalog() {
	p.catalog = contactCatalog{}
	p.sidebarCache = sidebarRowCache{}
	p.contacts = nil
	clear(p.contactByKey)
	clear(p.sessions)
	clear(p.roleDetails)
	clear(p.teamDetails)
	p.memoryRev = 0
}

func (c *contactCatalog) matches(node protocol.NodeID, snap *protocol.Snapshot) bool {
	if c.node != node || len(c.roles) != len(snap.Roles) || len(c.teams) != len(snap.Teams) {
		return false
	}
	for i := range snap.Roles {
		if c.roles[snap.Roles[i].ID] != &c.desks[i] {
			return false
		}
	}
	for i := range snap.Teams {
		if c.teams[snap.Teams[i].ID] != &c.desks[len(snap.Roles)+i] {
			return false
		}
	}
	return true
}

func (p *controller) initCatalog(node protocol.NodeID, snap *protocol.Snapshot) {
	p.resetCatalog()
	n := len(snap.Roles) + len(snap.Teams)
	if len(snap.Roles) > 0 {
		n++
	}
	c := &p.catalog
	c.node = node
	c.desks = make([]catalogDesk, n)
	c.ordered = make([]*catalogDesk, n)
	c.roles = make(map[protocol.RoleID]*catalogDesk, len(snap.Roles))
	c.teams = make(map[protocol.TeamID]*catalogDesk, len(snap.Teams))
	p.contacts = make([]ContactView, n)
	for i := range snap.Roles {
		id := snap.Roles[i].ID
		d := &c.desks[i]
		c.roles[id] = d
		d.contact = ContactView{ID: id.String(), Kind: "bot", Node: node}
		d.contact.Key = "role:" + d.contact.ID
	}
	for i := range snap.Teams {
		id := snap.Teams[i].ID
		d := &c.desks[len(snap.Roles)+i]
		c.teams[id] = d
		d.contact = ContactView{ID: id.String(), Kind: "group", Node: node}
		d.contact.Key = "team:" + d.contact.ID
	}
	if len(snap.Roles) > 0 {
		c.builtin = &c.desks[n-1]
		c.builtin.contact = ContactView{Key: bot.DefaultGroupContactKey, ID: bot.DefaultGroupID, Kind: "group", Builtin: true, Node: node, Name: i18n.In("en", "team_default")}
	}
}

func (p *controller) syncCatalog(node protocol.NodeID, snap *protocol.Snapshot) {
	c := &p.catalog
	reorder := !c.matches(node, snap)
	if reorder {
		p.initCatalog(node, snap)
	}
	p.memoryRev = snap.MemoryRevision
	for i := range c.desks {
		d := &c.desks[i]
		d.active.rows = d.active.rows[:0]
		d.archived.rows = d.archived.rows[:0]
		d.current = nil
		d.contact.CreationOrder, d.contact.LastActivity, d.contact.Replying = 0, 0, false
	}
	// Retain only references into the latest inventory. Non-desk sessions are
	// still available to pane titles and navigation but never copied or sorted.
	clear(p.sessions)
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		p.sessions[s.ID] = s
		d := p.catalogDesk(s)
		if d == nil {
			continue
		}
		ct := &d.contact
		ct.CreationOrder = max(ct.CreationOrder, s.CreationOrder)
		last := sessionLastActivity(*s)
		ct.LastActivity = max(ct.LastActivity, last)
		if s.Archived {
			d.archived.add(i, last, s.CreationOrder)
			continue
		}
		d.active.add(i, last, s.CreationOrder)
		if d.current == nil || s.CreationOrder > d.current.CreationOrder {
			d.current = s
		}
		if run := s.Activity.Run; run != nil && (run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusQueued) {
			ct.Replying = true
		}
	}
	for i := range c.desks {
		d := &c.desks[i]
		ct := &d.contact
		if i < len(snap.Roles) {
			p.syncRole(ct, snap, &snap.Roles[i])
		} else if ct.Builtin {
			p.syncTeam(ct, snap, nil)
		} else {
			p.syncTeam(ct, snap, &snap.Teams[i-len(snap.Roles)])
		}
		ct.PinnedAt, ct.Pinned = p.pinnedContacts[ct.Key]
		ct.Sessions = d.active.project(snap.Sessions, ct.Sessions)
		ct.ArchivedSessions = d.archived.project(snap.Sessions, ct.ArchivedSessions)
		d.syncCurrent(p.services.Unread)
		if !reorder {
			old := &p.contacts[d.index]
			reorder = old.Pinned != ct.Pinned || old.PinnedAt != ct.PinnedAt || old.LastActivity != ct.LastActivity || old.Name != ct.Name
			*old = *ct
		}
		p.contactByKey[ct.Key] = *ct
	}
	if reorder {
		for i := range c.desks {
			c.ordered[i] = &c.desks[i]
		}
		slices.SortFunc(c.ordered, compareContacts)
		for i, desk := range c.ordered {
			desk.index = i
			p.contacts[i] = desk.contact
		}
	}
}

func compareContacts(x, y *catalogDesk) int {
	a, b := &x.contact, &y.contact
	if a.Pinned != b.Pinned {
		if a.Pinned {
			return -1
		}
		return 1
	}
	if c := cmp.Compare(b.LastActivity, a.LastActivity); c != 0 {
		return c
	}
	if a.Pinned && b.Pinned {
		if c := cmp.Compare(b.PinnedAt, a.PinnedAt); c != 0 {
			return c
		}
	}
	if a.Kind != b.Kind {
		if a.Kind == "bot" {
			return -1
		}
		return 1
	}
	return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
}

func (p *controller) syncRole(ct *ContactView, snap *protocol.Snapshot, r *protocol.RoleProfile) {
	ct.Name, ct.Description = strings.TrimSpace(r.Name), strings.TrimSpace(r.Description)
	ct.Icon = ""
	if r.Appearance != nil {
		ct.Icon = r.Appearance.Icon
	}
	ct.ModelName = resolveModelDisplayName(snap, r.Model)
	meta := p.roleDetails[ct.Key]
	meta.Description, meta.Model = ct.Description, ""
	if r.Model != nil {
		meta.Model = r.Model.Model
	}
	skills := append(p.catalog.skills[:0], r.Skills...)
	for _, skill := range r.BotSkills {
		if name := cmp.Or(skill.Name, skill.ID); skill.IsEnabled() && name != "" && !slices.Contains(skills, name) {
			skills = append(skills, name)
		}
	}
	if len(skills) == 0 {
		meta.Skills = slices.Clone(r.Skills)
	} else if !slices.Equal(meta.Skills, skills) {
		meta.Skills = slices.Clone(skills)
	}
	clear(skills)
	p.catalog.skills = skills[:0]
	p.roleDetails[ct.Key] = meta
}

func (p *controller) syncTeam(ct *ContactView, snap *protocol.Snapshot, t *protocol.TeamProfile) {
	meta := p.teamDetails[ct.Key]
	if t != nil {
		ct.Name, ct.Description = strings.TrimSpace(t.Name), strings.TrimSpace(t.Description)
		ct.ModelName = resolveModelDisplayName(snap, t.Model)
		meta.Description, meta.Lead, meta.Model = ct.Description, t.Lead, ""
		if t.Model != nil {
			meta.Model = strings.TrimSpace(t.Model.Model)
		}
		if !slices.Equal(meta.Members, t.Members) || (meta.Members == nil) != (t.Members == nil) {
			meta.Members = slices.Clone(t.Members)
		}
	} else if meta.Members == nil {
		meta.Members = make([]protocol.RoleID, len(snap.Roles))
		for i := range snap.Roles {
			meta.Members[i] = snap.Roles[i].ID
		}
	}
	if meta.MemberModels == nil {
		meta.MemberModels = make(map[protocol.RoleID]string, len(meta.Members))
	}
	clear(meta.MemberModels)
	// Members can be retained by UI slots. Copy the unchanged prefix only
	// when a member actually changes; never mutate a previously published list.
	var members []MemberView
	var avatars []string
	n := 0
	for _, id := range meta.Members {
		d := p.catalog.roles[id]
		if d == nil {
			continue
		}
		r := &d.contact
		m := MemberView{Key: r.Key, ID: r.ID, Name: r.Name, Icon: r.Icon, Description: r.Description}
		if m.Icon == "" {
			if d.avatar == "" {
				d.avatar = kit.BotAvatarFor(r.ID)
			}
			m.Icon = d.avatar
		}
		model := ""
		if t != nil {
			model = strings.TrimSpace(t.MemberModels[id].Model)
		}
		if model == "" {
			model = strings.TrimSpace(p.roleDetails[r.Key].Model)
		}
		if model != "" {
			meta.MemberModels[id] = model
		}
		if members == nil && (n >= len(ct.Members) || ct.Members[n] != m) {
			members = make([]MemberView, n, len(meta.Members))
			copy(members, ct.Members)
			avatars = make([]string, n, len(meta.Members))
			copy(avatars, ct.MemberAvatars)
		}
		if members != nil {
			members = append(members, m)
			avatars = append(avatars, m.Icon)
		}
		n++
	}
	if members != nil || n == 0 {
		ct.Members, ct.MemberAvatars = members, avatars
	} else if n < len(ct.Members) {
		ct.Members, ct.MemberAvatars = slices.Clone(ct.Members[:n]), slices.Clone(ct.MemberAvatars[:n])
	}
	p.teamDetails[ct.Key] = meta
}

func (d *catalogDesk) syncCurrent(unread func(string) int) {
	ct, s := &d.contact, d.current
	if s == nil || s.ID == (protocol.SessionID{}) {
		ct.SessionID, ct.SessionTitle, ct.SessionFP, ct.Unread = protocol.SessionID{}, "", "", false
		d.currentID = ""
		return
	}
	last := sessionLastActivity(*s)
	if ct.SessionID != s.ID {
		d.currentID = s.ID.String()
	}
	if ct.SessionFP == "" || d.revision != s.Revision || d.last != last {
		ct.SessionFP = previewFingerprint(*s)
		d.revision, d.last = s.Revision, last
	}
	ct.SessionID, ct.SessionTitle = s.ID, strings.TrimSpace(s.Activity.Title)
	ct.Unread = s.Activity.Attention.Unread || (unread != nil && unread(d.currentID) > 0)
}

// Capture sort keys by value: run timestamps can change through shared pointers.
// Sort small indices, not full protocol.Session values.
type deskRow struct {
	source   int
	last     int64
	creation uint64
}

type deskSessions struct {
	rows  []deskRow
	order []int
	dirty bool
}

func (l *deskSessions) add(source int, last int64, creation uint64) {
	n := len(l.rows)
	if n < len(l.order) && !l.dirty {
		old := l.rows[:n+1][n]
		if old.last != last || old.creation != creation {
			l.dirty = true
		}
	}
	l.rows = append(l.rows, deskRow{source, last, creation})
}

func (l *deskSessions) project(src, prev []viewapi.Session) []viewapi.Session {
	if l.dirty || len(l.rows) != len(l.order) {
		l.dirty = false
		l.order = l.order[:0]
		for i := range l.rows {
			l.order = append(l.order, i)
		}
		slices.SortFunc(l.order, func(a, b int) int {
			x, y := l.rows[a], l.rows[b]
			if diff := cmp.Compare(y.last, x.last); diff != 0 {
				return diff
			}
			return cmp.Compare(y.creation, x.creation)
		})
	}
	if len(l.rows) == 0 {
		return nil
	}
	var out []viewapi.Session
	for i, j := range l.order {
		s := &src[l.rows[j].source]
		// Sessions are exposed in full via ContactView, including config and
		// roster changes that need not advance Revision.
		if out == nil && (len(prev) != len(l.order) || !sameSession(&prev[i], s)) {
			out = make([]viewapi.Session, len(l.order))
			copy(out[:i], prev)
		}
		if out != nil {
			out[i] = *s
		}
	}
	if out == nil {
		return prev
	}
	return out
}

// ContactView publishes shallow session copies. Compare references, not their
// contents: even an equal replacement must detach the old snapshot. Shared
// pointees are already live in the view; derived fields are recomputed above.
func sameSession(a, b *viewapi.Session) bool {
	if a.ID != b.ID || a.Revision != b.Revision || a.Archived != b.Archived || a.Activity != b.Activity ||
		a.CreationOrder != b.CreationOrder || a.Association != b.Association || a.ProjectTask != b.ProjectTask ||
		a.Project != b.Project || a.Worktree != b.Worktree || a.Profile != b.Profile || a.Fork != b.Fork || a.Delegation != b.Delegation {
		return false
	}
	x, y := &a.Config, &b.Config
	if x.Assistant != y.Assistant || x.Resource != y.Resource || x.Provider != y.Provider || x.Model != y.Model ||
		x.Effort != y.Effort || x.Mode != y.Mode || x.Permission != y.Permission || x.Credential != y.Credential || x.Silent != y.Silent ||
		!sameMap(x.Features, y.Features) || !sameMap(x.Options, y.Options) {
		return false
	}
	r, s := &a.Roles, &b.Roles
	return r.Execution == s.Execution && r.SelectedRole == s.SelectedRole && r.Team == s.Team && r.Instructions == s.Instructions &&
		r.ReplySpeaker == s.ReplySpeaker && r.GroupReplyTo == s.GroupReplyTo && r.GroupObserver == s.GroupObserver &&
		sameSlice(r.Profiles, s.Profiles) && sameSlice(r.Providers, s.Providers) && sameMap(r.Models, s.Models)
}

func sameMap[K comparable, V any](a, b map[K]V) bool {
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}

func sameSlice[T any](a, b []T) bool {
	if len(a) != len(b) || cap(a) != cap(b) {
		return false
	}
	if cap(a) == 0 {
		return (a == nil) == (b == nil)
	}
	return &a[:1][0] == &b[:1][0]
}
