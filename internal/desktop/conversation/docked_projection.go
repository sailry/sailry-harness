package conversation

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

type dockedFeed interface {
	DockedTextGeneration() (uint64, uint64)
}

// A nonzero revision covers attachment handles and detail readers, within
// the panel that owns file actions. A different panel can show the same ID.
type dockedResources interface {
	DockedResourceRevision() (uint64, string)
}

type dockedIdentity struct {
	scope, fallback  string
	avatar, readonly bool
}

type dockedProjection struct {
	identity                      dockedIdentity
	generation, catalog, resource uint64
}

func (m *sessionMount) dockedPublication() dockedProjection {
	s := m.session
	feed, ok := m.actions.(dockedFeed)
	if !ok || s == nil {
		return dockedProjection{}
	}
	var p dockedProjection
	p.generation, p.catalog = feed.DockedTextGeneration()
	if p.generation == 0 {
		return dockedProjection{}
	}
	if host, ok := feed.(dockedResources); ok {
		p.resource, p.identity.scope = host.DockedResourceRevision()
	}
	if p.resource == 0 {
		return p
	}
	p.identity.readonly = s.ReadOnly
	if s.speakerMode() == SpeakersAlways {
		p.identity.fallback, p.identity.avatar = s.DefaultSpeaker, s.DefaultSpeakerAvatar != nil
	}
	return p
}

func (m *sessionMount) dockedProjection(t *Turn) dockedProjection {
	s, r := m.session, &t.Reply
	if s == nil || s.Loading || s.RenderTurnResult != nil || s.ReplyFooter != nil || len(t.Segments) != 0 || r.Changes != nil {
		return dockedProjection{}
	}
	p := m.dockedPublication()
	if p.generation == 0 {
		return dockedProjection{}
	}
	if p.resource == 0 {
		// With no resource guarantee, retain only named inline text. It
		// uses the speaker catalog and opens links through the latest frame.
		if !s.HideTurnMenus || !s.HideTurnChanges || len(t.Images)+len(t.Files)+len(r.Citations) != 0 ||
			len(r.Blocks) != 1 || r.Blocks[0].Kind != TextBlock || r.Blocks[0].Label == "" {
			return dockedProjection{}
		}
		return p
	}
	if hasAnySpeaker(r.Blocks) {
		p.identity.fallback, p.identity.avatar = "", false
	}
	return p
}

// The caller can change a default avatar without changing its name. Keep
// that callback local to the avatar, apart from the selectable reply.
func (m *sessionMount) dockedAvatar(c *ui.Context, size float32) {
	motion := kit.BotMotionOf(c)
	ui.Dynamic(func() {
		m.revision.Get()
		if s := m.session; s != nil && s.DefaultSpeakerAvatar != nil {
			kit.WithBotMotion(c, motion, func() { s.DefaultSpeakerAvatar(c, size) })
		}
	})
}

// A retained prefix has already been checked. Reclassify a fence only when
// the open line or a new line can introduce a custom renderer.
func (m *sessionMount) dockedFence(text string, prefix []Block) bool {
	if v := m.stream; v != nil && v.shape.resource != 0 {
		previous := v.text.Peek()
		if strings.HasPrefix(text, previous) {
			if text == previous || !strings.ContainsAny(text[strings.LastIndexByte(previous, '\n')+1:], "`~") {
				return false
			}
		}
	} else {
		for i := range prefix {
			if prefix[i].Kind == TextBlock && m.customFence(prefix[i].Text) {
				return true
			}
		}
	}
	return m.customFence(text)
}
