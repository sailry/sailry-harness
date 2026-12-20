package conversation

import (
	"strings"
	"time"
)

// Only the ordinary live feed can vouch for a generation. Retain a value
// snapshot per visible row, never a pointer into a mutable projection.
type textProjection struct {
	generation, invalidation                               uint64
	user, text, source, label, role                        string
	sent, finished                                         time.Time
	elapsed                                                time.Duration
	controls                                               Controls
	reading, compact, last, notice                         bool
	older                                                  int
	loadingOlder, failed, readonly, hideMenus, hideChanges bool
	connection                                             Connection
}

func (m *sessionMount) completedText(i int) (textProjection, bool) {
	feed, ok := m.actions.(interface{ TranscriptGeneration() uint64 })
	s := m.session
	if !ok || i < 0 || m.slot != m.id || s == nil || s.Loading || s.Diagnostic != nil ||
		s.RenderTurnResult != nil || s.ReplyFooter != nil || s.DefaultSpeaker != "" || s.DefaultSpeakerAvatar != nil || s.Speakers != SpeakersOff ||
		len(s.References) != 0 || len(m.state.references[m.id]) != 0 || m.state.SearchOpenIn(m.id) {
		return textProjection{}, false
	}
	t := &m.turns[i]
	r := &t.Reply
	if r.Status != Completed || t.InputOnly || t.Arriving || t.Editing != nil || t.Compaction != nil || t.Marker != nil || t.ExternalSender != nil || t.Origin != nil ||
		len(t.Segments)+len(t.Images)+len(t.Files)+len(r.Citations) != 0 || r.Changes != nil || len(r.Blocks) != 1 || r.Phase != PhaseNone || r.Waiting != 0 || r.LoginRecovery || r.PhaseElapsed != 0 {
		return textProjection{}, false
	}
	b := &r.Blocks[0]
	generation := feed.TranscriptGeneration()
	// Links and embeds can depend on a resource outside the feed.
	if generation == 0 || b.Kind != TextBlock || strings.ContainsAny(b.Text, "[<") || strings.Contains(b.Text, "://") {
		return textProjection{}, false
	}
	reading := m.state.reading == t.ID
	if active := m.state.ReaderActive; active != nil {
		reading = active(t.ID)
	}
	return textProjection{
		generation: generation, invalidation: m.invalidation, user: t.User, text: b.Text, source: b.SourceTurn, label: b.Label, role: b.SpeakerRole,
		sent: t.Sent, finished: r.Finished, elapsed: r.Elapsed, controls: t.Controls, notice: r.Notice,
		reading: reading, compact: m.state.CompactDisplay, last: i == len(m.turns)-1,
		older: s.Older, loadingOlder: s.LoadingOlder, failed: s.OlderFailed, readonly: s.ReadOnly, connection: s.Connection,
		hideMenus: s.HideTurnMenus, hideChanges: s.HideTurnChanges,
	}, true
}
