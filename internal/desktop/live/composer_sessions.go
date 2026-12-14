package live

import (
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Avoid a full sibling list per visited conversation. Small projects keep
// their inline rows; large projects use the picker's dynamic page mechanism.
const inlineSessionLimit = 32

func sessionReferencePage(visible []protocol.Session, id, projectID string, expand bool) (composer.Reference, bool) {
	current, _ := protocol.ParseSessionID(id)
	project, err := protocol.ParseProjectID(projectID)
	eligible := func(s *protocol.Session) bool {
		if s.ID == current || s.Archived {
			return false
		}
		return s.Project == nil && projectID == "" || s.Project != nil && err == nil && *s.Project == project
	}
	page := composer.Reference{ID: "sessions", Kind: composer.Page, Label: "reference_sessions", Key: true, Group: "reference_group_context", Icon: icons.Chat}
	count := 0
	for i := range visible {
		if eligible(&visible[i]) {
			count++
			if !expand && count > inlineSessionLimit {
				return page, true
			}
		}
	}
	if count == 0 {
		return composer.Reference{}, false
	}
	page.Children = make([]composer.Reference, 0, count)
	for i := range visible {
		s := &visible[i]
		if eligible(s) {
			page.Children = append(page.Children, composer.Reference{ID: s.ID.String(), Kind: composer.Session, Label: s.Activity.Title, Icon: icons.Chat})
		}
	}
	return page, true
}

func (r *Runtime) sessionReferenceChildren(id string) func(composer.Reference) ([]composer.Reference, bool) {
	return func(page composer.Reference) ([]composer.Reference, bool) {
		if page.Kind != composer.Page || page.ID != "sessions" || page.Source != "" {
			return nil, false
		}
		// Resolve against this frame, not the page saved when the picker opened.
		// A removal or project change can also shrink the list back to inline.
		catalog := r.composerCatalogs[id]
		if catalog == nil {
			return nil, true
		}
		for i := range catalog.references {
			p := &catalog.references[i]
			if p.Kind == composer.Page && p.ID == "sessions" && p.Source == "" {
				if len(p.Children) != 0 {
					return p.Children, true
				}
				if catalog.sessionRows == nil {
					full, _ := sessionReferencePage(r.visibleSessions(), id, catalog.referencesKey.project, true)
					catalog.sessionRows = full.Children
				}
				return catalog.sessionRows, true
			}
		}
		return nil, true
	}
}
