package botdesktop

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const sessionPreviewLimit = 256
const sessionPreviewRetry = 5 * time.Second

// Keep the full version comparable without formatting a string for every
// visible session on every frame. Run changes can share both timestamps.
type sessionPreviewVersion struct {
	revision     uint64
	lastActivity int64
	turn         protocol.TurnID
	runRevision  uint64
	status       protocol.ConversationStatus
}

func previewVersion(s viewapi.Session) sessionPreviewVersion {
	v := sessionPreviewVersion{revision: s.Revision, lastActivity: sessionLastActivity(s)}
	if run := s.Activity.Run; run != nil {
		v.turn, v.runRevision, v.status = run.Turn, run.Revision, run.Status
	}
	return v
}

type sessionPreviewEntry struct {
	version sessionPreviewVersion
	text    string
	retryAt time.Time
}

// Only the UI thread touches pending. The worker owns a separate list of IDs.
type sessionPreviewRead struct {
	pending map[protocol.SessionID]sessionPreviewVersion
	cancel  context.CancelFunc
}

func previewFingerprint(s viewapi.Session) string {
	return fmt.Sprintf("%d:%d", s.Revision, sessionLastActivity(s))
}

func (p *controller) resetSessionPreviews() {
	if p.previewRead != nil {
		p.previewRead.cancel()
		p.previewRead = nil
	}
	p.sessionPreviews = nil
	p.previewWanted = nil
}

// Reserve space for the selected contact and current chats before older
// sessions. A stable candidate set prevents large catalogs from cycling
// through evicted previews on every sync.
func (p *controller) selectSessionPreviews() {
	wanted := p.previewWanted
	clear(wanted)
	if len(p.contacts) == 0 {
		return
	}
	add := func(s *viewapi.Session) {
		if s == nil || s.ID == (protocol.SessionID{}) || len(wanted) >= sessionPreviewLimit {
			return
		}
		if wanted == nil {
			wanted = make(map[protocol.SessionID]sessionPreviewVersion)
			p.previewWanted = wanted
		}
		wanted[s.ID] = previewVersion(*s)
	}
	recent := func(ct ContactView) {
		for i := range min(5, len(ct.Sessions)) {
			s := &ct.Sessions[i]
			if s.ID != ct.SessionID {
				add(s)
			}
		}
	}
	selected, ok := p.selectedContact()
	if !ok {
		selected = p.contacts[0]
	}
	add(p.sessions[selected.SessionID])
	recent(selected)
	for _, ct := range p.contacts {
		if len(wanted) == sessionPreviewLimit {
			return
		}
		if ct.SessionID != (protocol.SessionID{}) && ct.Key != selected.Key {
			add(p.sessions[ct.SessionID])
		}
	}
	for _, ct := range p.contacts {
		if len(wanted) == sessionPreviewLimit {
			return
		}
		if ct.Key != selected.Key {
			recent(ct)
		}
	}
}

func (p *controller) refreshSessionPreviews() {
	if p.closed {
		return
	}
	node := p.activeNode()
	if p.previewNode != node {
		p.resetSessionPreviews()
		p.previewNode = node
	}
	p.selectSessionPreviews()
	if len(p.previewWanted) == 0 {
		p.resetSessionPreviews()
		return
	}
	services := p.services
	online := p.connected()
	if node != services.Node && services.NodeAvailability != nil {
		availability := services.NodeAvailability(node)
		if availability.Removed {
			p.resetSessionPreviews()
			return
		}
		online = availability.Online
	}
	hits := 0
	for id, entry := range p.sessionPreviews {
		version, ok := p.previewWanted[id]
		switch {
		case !ok || version != entry.version:
			delete(p.sessionPreviews, id)
		case entry.retryAt.IsZero():
			hits++
		case !online:
			// Retry failed reads immediately on reconnect.
			delete(p.sessionPreviews, id)
		}
	}
	if read := p.previewRead; read != nil {
		for id, version := range read.pending {
			if wanted, ok := p.previewWanted[id]; !ok || wanted != version {
				delete(read.pending, id)
			}
		}
		if online && len(read.pending) != 0 {
			return
		}
		read.cancel()
		p.previewRead = nil
	}
	if !online || hits == len(p.previewWanted) || services.PrepareOn == nil || services.ExecuteOn == nil || services.Async == nil || services.Post == nil {
		return
	}
	p.fetchSessionPreviews(node)
}

func (p *controller) fetchSessionPreviews(node protocol.NodeID) {
	now := time.Now()
	var ids []protocol.SessionID
	for id := range p.previewWanted {
		if cached, ok := p.sessionPreviews[id]; ok && (cached.retryAt.IsZero() || now.Before(cached.retryAt)) {
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return
	}
	services := p.services
	ctx, cancel := context.WithCancel(p.ctx)
	read := &sessionPreviewRead{pending: make(map[protocol.SessionID]sessionPreviewVersion, len(ids)), cancel: cancel}
	for _, id := range ids {
		read.pending[id] = p.previewWanted[id]
	}
	p.previewRead = read
	finish := func(fetched map[protocol.SessionID]string) {
		if p.previewRead != read {
			return
		}
		p.previewRead = nil
		if p.closed || p.activeNode() != node {
			return
		}
		if p.sessionPreviews == nil {
			p.sessionPreviews = make(map[protocol.SessionID]sessionPreviewEntry, len(read.pending))
		}
		retryAt := time.Now().Add(sessionPreviewRetry)
		changed := false
		for id, version := range read.pending {
			text, ok := fetched[id]
			entry := sessionPreviewEntry{version: version, text: text}
			if !ok {
				entry.retryAt = retryAt
			}
			p.sessionPreviews[id] = entry
			changed = changed || text != ""
		}
		if changed || len(p.sessionPreviews) < len(p.previewWanted) {
			p.invalidate()
		}
	}
	if !services.Async(func() {
		defer cancel()
		fetched := readSessionPreviews(ctx, services, node, ids)
		if ctx.Err() == nil {
			services.Post(func(*ui.Context) { finish(fetched) })
		}
	}) {
		cancel()
		finish(nil)
	}
}

func readSessionPreviews(ctx context.Context, services viewapi.Services, node protocol.NodeID, ids []protocol.SessionID) map[protocol.SessionID]string {
	fetched := make(map[protocol.SessionID]string, len(ids))
	for batch := range slices.Chunk(ids, 8) {
		if ctx.Err() != nil {
			break
		}
		req, err := services.PrepareOn(node, protocol.Command{
			Kind: "read_activity",
			Data: &protocol.CommandReadActivityPayload{Sessions: batch},
		})
		if err != nil {
			continue
		}
		out, err := services.ExecuteOn(ctx, node, req)
		if err != nil || out.Kind != "activity" {
			continue
		}
		previews, ok := out.Data.([]protocol.ActivityPreview)
		if !ok {
			raw, err := json.Marshal(out.Data)
			if err != nil || json.Unmarshal(raw, &previews) != nil {
				continue
			}
		}
		for _, item := range previews {
			if !slices.Contains(batch, item.Session) {
				continue
			}
			// A session with no assistant text is a valid cache hit.
			text := ""
			if item.Text != nil {
				text = kit.ConversationPreview(*item.Text)
			}
			fetched[item.Session] = text
		}
	}
	return fetched
}
