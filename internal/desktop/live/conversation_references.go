package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) conversationReferences(session string, page protocol.ConversationPage, sources ...*conversationResourceSource) map[string][]conversation.Reference {
	resourceSource := optionalResourceSource(sources)
	bound := map[string][]conversation.Reference{}
	fallback := map[protocol.TurnID][]protocol.ConversationReference{}
	for i := range page.Runs {
		run := &page.Runs[i]
		if run.Input != nil && len(run.Input.Message.References) != 0 {
			fallback[run.Turn] = run.Input.Message.References
		}
	}
	typeKeys := map[string]string{
		"file": "directory_file_kind", "directory": "directory_folder_kind", "attachment": "directory_file_kind",
		"session": "reference_sessions", "agent": "teams_roles", "team": "teams_groups",
		"host": "reference_host", "project": "reference_project", "project_ref": "reference_project", "worktree": "reference_worktree",
		"ssh": "reference_ssh", "database": "reference_databases", "plugin": "settings_plugins", "skill": "settings_skills",
	}
	appendReference := func(turn protocol.TurnID, ref protocol.ConversationReference) {
		var refID string
		if ref.Target.Kind == "attachment" {
			id, ok := detail[protocol.AttachmentID](ref.Target.Data)
			if !ok {
				return
			}
			refID = id.String()
		} else {
			value, ok := composerReference(ref)
			if !ok {
				return
			}
			refID = value.ID
		}
		var open func()
		switch ref.Target.Kind {
		case "agent", "team", "project_ref":
			// Mentions for bots, groups, and projects render as non-clickable
			// inline pills rather than opening a raw ID/revision modal.
		default:
			open = func() {
				r.openScopedReference(session, turn, ref, r, resourceSource)
			}
		}
		bound[turn.String()] = append(bound[turn.String()], conversation.Reference{
			ID: refID, Label: ref.Label, TypeKey: typeKeys[ref.Target.Kind], Open: open,
		})
	}
	for _, entry := range page.Entries {
		if entry.Author != "user" {
			continue
		}
		delete(fallback, entry.Turn)
		for _, part := range entry.Parts {
			if part.Kind == "reference" {
				if ref, ok := detail[protocol.ConversationReference](part.Data); ok {
					appendReference(entry.Turn, ref)
				}
			}
		}
	}
	for turn, refs := range fallback {
		for _, ref := range refs {
			appendReference(turn, ref)
		}
	}
	return bound
}

func (r *Runtime) scopedConversationReferences(source *conversationResourceSource, page protocol.ConversationPage) map[string][]conversation.Reference {
	if source == nil {
		return nil
	}
	if source.references != nil && source.refRevision == page.Revision && source.refEntries == len(page.Entries) && source.refRuns == len(page.Runs) {
		return source.references
	}
	source.references = r.conversationReferences(source.session, page, source)
	source.refRevision = page.Revision
	source.refEntries = len(page.Entries)
	source.refRuns = len(page.Runs)
	return source.references
}

func (r *Runtime) openReference(session string, turn protocol.TurnID, ref protocol.ConversationReference, source ...*Runtime) {
	var owner *Runtime
	if len(source) != 0 {
		owner = source[0]
	}
	r.openScopedReference(session, turn, ref, owner, nil)
}

func (r *Runtime) openScopedReference(session string, turn protocol.TurnID, ref protocol.ConversationReference, owner *Runtime, resourceSource *conversationResourceSource) {
	r.enqueue(func(c *ui.Context) {
		resolved := owner
		if resolved == nil {
			if session != "" {
				resolved, _ = r.localRuntime().conversationLinkOwner(session)
				if resolved == nil || r.parent != nil && resolved != r {
					r.reportLink(c, unavailableLink(), "unavailable")
					return
				}
			} else {
				resolved = r
			}
		}
		resolved.dispatchReference(c, session, turn, ref, resourceSource)
	})
}

func (r *Runtime) dispatchReference(c *ui.Context, session string, turn protocol.TurnID, ref protocol.ConversationReference, sources ...*conversationResourceSource) {
	source := optionalResourceSource(sources)
	if source != nil && (!r.resourceSourceAlive(source) || source.session != session) {
		r.reportLink(c, unavailableLink(), "unavailable")
		return
	}
	target := shell.LinkTarget{
		Route: shell.LinkRoute{Kind: shell.LinkReference, Name: ref.Target.Kind}, Node: r.controller.Target(),
		Session: session, Turn: turn, Reference: ref,
	}
	if session != "" {
		current, found := r.session(session)
		if (source == nil && !r.ownsLinkConversation(session)) || !found {
			r.reportLink(c, unavailableLink(), "unavailable")
			return
		}
		target.Worktree = current.Worktree
	}
	if source != nil && ref.Target.Kind == "attachment" {
		id, ok := detail[protocol.AttachmentID](ref.Target.Data)
		if !ok || session == "" {
			r.reportLink(c, unavailableLink(), "unavailable")
			return
		}
		descriptor, ok := r.attachmentDescriptor(session, id.String())
		if !ok || descriptor.attachment == nil {
			r.reportLink(c, unavailableLink(), "unavailable")
			return
		}
		r.openCapturedFilePreview(session, conversation.File{ID: id.String(), Path: descriptor.name}, descriptor, source)
		return
	}
	if r.openFileReference(c, session, turn, ref, source) {
		return
	}
	handled, err := r.dispatchConversationLink(c, r, target, shell.LinkActions{})
	if !handled {
		err = unavailableLink()
	}
	r.reportLink(c, err, "unavailable")
}

func (r *Runtime) bindReferenceLinks() error {
	register := func(kind string, handler shell.LinkHandler) error {
		return r.App.RegisterDefaultLinkHandler(shell.LinkRoute{Kind: shell.LinkReference, Name: kind}, handler)
	}
	if err := register("session", func(_ *ui.Context, target shell.LinkTarget, _ shell.LinkActions) error {
		id, ok := detail[protocol.SessionID](target.Reference.Target.Data)
		if !ok {
			return unavailableLink()
		}
		r.App.OpenConversationOn(target.Node.String(), id.String())
		return nil
	}); err != nil {
		return err
	}
	if err := register("host", func(_ *ui.Context, target shell.LinkTarget, _ shell.LinkActions) error {
		if !r.App.RemoteHostsEnabled() || r.runtimeFor(target.Node.String()) == nil {
			return unavailableLink()
		}
		r.App.Host = target.Node.String()
		r.App.Navigate(shell.HostPage)
		return nil
	}); err != nil {
		return err
	}
	for _, spec := range []struct{ kind, key string }{{"project", "reference_project"}, {"worktree", "reference_worktree"}} {
		if err := register(spec.kind, func(c *ui.Context, target shell.LinkTarget, actions shell.LinkActions) error {
			owner := r.runtimeFor(target.Node.String())
			id, err := protocol.ParseSessionID(target.Session)
			if owner == nil || err != nil || actions.ShowReference == nil {
				return unavailableLink()
			}
			state, found := owner.controller.Conversation(id)
			if !found || state.Removed {
				return unavailableLink()
			}
			name, project, ok := referenceLocation(owner.snapshot(), state, target.Turn)
			if !ok {
				return unavailableLink()
			}
			if spec.kind == "project" {
				name = project.Path
			}
			actions.ShowReference(target.Reference.Label, i18n.T(c, spec.key), name)
			return nil
		}); err != nil {
			return err
		}
	}
	if err := register("entity", func(_ *ui.Context, target shell.LinkTarget, actions shell.LinkActions) error {
		payload, ok := detail[protocol.ConversationReferenceTargetEntityPayload](target.Reference.Target.Data)
		if !ok || actions.ShowReference == nil {
			return unavailableLink()
		}
		detailText := payload.Summary
		if detailText == "" {
			detailText = payload.ID
		}
		actions.ShowReference(target.Reference.Label, payload.Type, detailText)
		return nil
	}); err != nil {
		return err
	}
	return register("attachment", func(_ *ui.Context, target shell.LinkTarget, _ shell.LinkActions) error {
		owner := r.runtimeFor(target.Node.String())
		id, ok := detail[protocol.AttachmentID](target.Reference.Target.Data)
		if owner == nil || !ok || target.Session == "" {
			return unavailableLink()
		}
		descriptor, ok := owner.attachmentDescriptor(target.Session, id.String())
		if !ok || descriptor.attachment == nil {
			return unavailableLink()
		}
		owner.openCapturedFilePreview(target.Session, conversation.File{ID: id.String(), Path: descriptor.name}, descriptor)
		return nil
	})
}

func referenceLocation(snapshot protocol.Snapshot, state client.ConversationState, turn protocol.TurnID) (string, protocol.Project, bool) {
	for _, run := range state.Snapshot.Page.Runs {
		if run.Turn != turn {
			continue
		}
		for _, worktree := range snapshot.Worktrees {
			if worktree.ID != run.Worktree || worktree.Project == nil {
				continue
			}
			for _, project := range snapshot.Projects {
				if project.ID == *worktree.Project {
					return worktree.Path, project, true
				}
			}
		}
	}
	return "", protocol.Project{}, false
}
