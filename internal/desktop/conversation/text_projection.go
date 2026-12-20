package conversation

import (
	"strings"
	"time"
)

// Retain a value snapshot per visible row, never a pointer into a mutable
// projection. Only live feeds can vouch for a generation.
type textProjection struct {
	generation, invalidation, catalog                      uint64
	speakers                                               SpeakerMode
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
	s := m.session
	if i < 0 || s == nil || s.Loading || s.Diagnostic != nil || s.RenderTurnResult != nil || s.ReplyFooter != nil || m.state.SearchOpenIn(m.id) {
		return textProjection{}, false
	}
	t := &m.turns[i]
	r := &t.Reply
	if r.Status != Completed || t.InputOnly || t.Arriving || t.Editing != nil || t.Compaction != nil || t.Marker != nil || t.ExternalSender != nil || t.Origin != nil ||
		len(t.Segments)+len(t.Images)+len(t.Files)+len(r.Citations) != 0 || r.Changes != nil || len(r.Blocks) != 1 || r.Phase != PhaseNone || r.Waiting != 0 || r.LoginRecovery || r.PhaseElapsed != 0 {
		return textProjection{}, false
	}
	b := &r.Blocks[0]
	if b.Kind != TextBlock {
		return textProjection{}, false
	}
	var generation, catalog uint64
	if m.slot == m.id {
		feed, ok := m.actions.(interface{ TranscriptGeneration() uint64 })
		if !ok || s.DefaultSpeaker != "" || s.DefaultSpeakerAvatar != nil || s.Speakers != SpeakersOff ||
			len(s.References) != 0 || len(m.state.references[m.id]) != 0 || strings.ContainsAny(b.Text, "[<") || strings.Contains(b.Text, "://") {
			return textProjection{}, false
		}
		generation = feed.TranscriptGeneration()
	} else {
		// Only an explicitly named speaker uses the catalog rather than a
		// caller-supplied avatar. Inline links open through the latest slot
		// frame. Keep reference chips and resource embeds on the full path.
		feed, ok := m.actions.(interface{ DockedTextGeneration() (uint64, uint64) })
		if !ok || !s.HideTurnMenus || !s.HideTurnChanges || b.Label == "" ||
			t.User != "" && len(m.state.turnReferences(m.id, s, t.ID)) != 0 || !inlineReply(b.Text) {
			return textProjection{}, false
		}
		generation, catalog = feed.DockedTextGeneration()
	}
	if generation == 0 {
		return textProjection{}, false
	}
	reading := m.state.reading == t.ID
	if active := m.state.ReaderActive; active != nil {
		reading = active(t.ID)
	}
	return textProjection{
		generation: generation, invalidation: m.invalidation, catalog: catalog, speakers: s.speakerMode(),
		user: t.User, text: b.Text, source: b.SourceTurn, label: b.Label, role: b.SpeakerRole,
		sent: t.Sent, finished: r.Finished, elapsed: r.Elapsed, controls: t.Controls, notice: r.Notice,
		reading: reading, compact: m.state.CompactDisplay, last: i == len(m.turns)-1,
		older: s.Older, loadingOlder: s.LoadingOlder, failed: s.OlderFailed, readonly: s.ReadOnly, connection: s.Connection,
		hideMenus: s.HideTurnMenus, hideChanges: s.HideTurnChanges,
	}, true
}

// Standalone links can turn into file cards independently of the transcript.
// Leave images, custom code blocks and ambiguous markup to the embed resolver.
func inlineReply(text string) bool {
	if strings.Contains(text, "![") || strings.Contains(text, "```") || strings.Contains(text, "~~~") {
		return false
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		// A comparison in prose or a table is not an autolink or HTML.
		for rest := line; ; {
			_, after, found := strings.Cut(rest, "<")
			if !found {
				break
			}
			if !strings.HasPrefix(after, " ") {
				return false
			}
			rest = after
		}
		if strings.HasPrefix(line, "[") {
			_, dest, ok := strings.Cut(line, "](")
			if !ok || !strings.Contains(dest, ")") || strings.HasSuffix(line, ")") {
				return false
			}
		}
	}
	return true
}
