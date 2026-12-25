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

// An opening page can own a scoped preview before a live feed exists.
// Its revision is meaningful only in that panel, never as a live revision.
type dockedPreview interface {
	DockedPreviewRevision() (uint64, string)
}

// Window mounts bind their own result cards and refresh secondary metadata
// separately from the stream. Other hosts may pass opaque draw callbacks.
type dockedDetails interface {
	ObserveDockedDetails()
}

func (m *sessionMount) opaqueTurnDetails(s *Session) bool {
	if s.RenderTurnResult == nil && s.ReplyFooter == nil {
		return false
	}
	_, bound := m.actions.(dockedDetails)
	return m.slot == m.id || !bound
}

type dockedIdentity struct {
	scope, fallback  string
	avatar, readonly bool
	footer, results  bool
}

type dockedProjection struct {
	identity                      dockedIdentity
	generation, catalog, resource uint64
}

func (m *sessionMount) dockedPublication(allowPreview bool) dockedProjection {
	s := m.session
	feed, ok := m.actions.(dockedFeed)
	if !ok || s == nil {
		return dockedProjection{}
	}
	var p dockedProjection
	p.generation, p.catalog = feed.DockedTextGeneration()
	if p.generation == 0 {
		if host, ok := feed.(dockedPreview); ok && allowPreview {
			p.resource, p.identity.scope = host.DockedPreviewRevision()
		}
	} else if host, ok := feed.(dockedResources); ok {
		p.resource, p.identity.scope = host.DockedResourceRevision()
	}
	p.identity.footer, p.identity.results = s.ReplyFooter != nil, s.RenderTurnResult != nil
	if p.resource == 0 {
		return p
	}
	// Window hosts publish link and file changes through the resource
	// revision. Their speaker catalog belongs to the avatar binding alone.
	if _, local := feed.(dockedDetails); local {
		p.catalog = 0
	}
	p.identity.readonly = s.ReadOnly
	if s.speakerMode() == SpeakersAlways {
		p.identity.fallback, p.identity.avatar = s.DefaultSpeaker, s.DefaultSpeakerAvatar != nil
	}
	return p
}

func (m *sessionMount) panelInputBound(t *Turn) bool {
	if _, ok := m.actions.(dockedDetails); !ok || len(t.Images) != 0 || t.ExternalSender != nil {
		return false
	}
	for _, segment := range t.Segments {
		for _, input := range segment.Inputs {
			if input.ExternalSender != nil {
				return false
			}
		}
	}
	return true
}

func (m *sessionMount) dockedProjection(t *Turn) dockedProjection {
	s, r := m.session, &t.Reply
	if s == nil || s.Loading || m.opaqueTurnDetails(s) || len(t.Segments) != 0 || r.Changes != nil {
		return dockedProjection{}
	}
	p := m.dockedPublication(false)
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
	key := ui.NewMemo(func() string {
		m.revision.Get()
		if s := m.session; s != nil {
			return s.DefaultSpeakerAvatarKey
		}
		return ""
	})
	ui.Dynamic(func() {
		if key.Get() == "" {
			if host, ok := m.actions.(dockedDetails); ok {
				host.ObserveDockedDetails()
			} else {
				m.revision.Get()
			}
		}
		if s := m.session; s != nil && s.DefaultSpeakerAvatar != nil {
			kit.WithBotMotion(c, motion, func() { s.DefaultSpeakerAvatar(c, size) })
		}
	})
}

func (m *sessionMount) dockedFooter(c *ui.Context, id string, finished bool) {
	ui.Dynamic(func() {
		if host, ok := m.actions.(dockedDetails); ok {
			host.ObserveDockedDetails()
		}
		if s := m.session; s != nil && s.ReplyFooter != nil {
			s.ReplyFooter(c, id, finished)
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
