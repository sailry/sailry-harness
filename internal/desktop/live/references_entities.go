package live

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func entityReferenceRows(source, project string, items []shell.EntityReferenceItem) []composer.Reference {
	rows := make([]composer.Reference, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Label) == "" || project != "" && item.Project != project {
			continue
		}
		row := composer.Reference{Source: source, Label: item.Label, Description: item.Description,
			Badge: item.Badge, Alias: item.Alias, DotColor: item.DotColor, Icon: item.Icon}
		if len(item.Selection) > 0 && project != "" {
			if slices.ContainsFunc(item.Selection, func(member shell.EntityReferenceItem) bool {
				return len(member.Selection) != 0 || member.Project != project || member.Page != "" || member.Current
			}) {
				continue
			}
			row.Kind, row.Key, row.ID = composer.Entity, true, "selection:"+item.Label
			row.Children = entityReferenceRows(source, project, item.Selection)
			if len(row.Children) != len(item.Selection) || slices.ContainsFunc(row.Children, func(child composer.Reference) bool {
				return child.Kind != composer.Entity || child.Insert == "" || child.Key
			}) {
				continue
			}
		} else if item.Page != "" && project != "" {
			row.Kind, row.ID = composer.Page, "page:"+item.Page
		} else {
			if strings.TrimSpace(item.Type) == "" || strings.TrimSpace(item.ID) == "" {
				continue
			}
			encoded, err := json.Marshal(protocol.ConversationReferenceTargetEntityPayload{
				Type: item.Type, ID: item.ID, Project: item.Project, Summary: item.Summary,
			})
			if err != nil {
				continue
			}
			row.Kind, row.ID, row.Insert = composer.Entity, item.Type+":"+item.ID, string(encoded)
			if item.Current {
				row.Label, row.Key, row.Description = "reference_select_current", true, item.Label
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// A composer owns at most the currently open page, including a failed read.
// Going back or dismissing the picker cancels it and permits a fresh read.
type entityReferencePage struct {
	source, id string
	cancel     context.CancelFunc
	rows       []composer.Reference
}

func (catalog *composerCatalog) closeEntityPage() {
	if page := catalog.entityPage; page != nil {
		page.cancel()
		catalog.entityPage = nil
	}
}

func projectEntitySource(node protocol.NodeID, project string) string {
	return "entity:project/" + node.String() + "/" + project + "/"
}

// A draft may survive a location switch. Do not submit context captured for
// a different project or execution Node, or from a disabled provider.
func (r *Runtime) validProjectEntities(cv *viewmodel.Conversation, comp *composer.State, refs []composer.Reference) bool {
	for _, ref := range refs {
		if ref.Kind != composer.Entity || !strings.HasPrefix(ref.Source, "entity:project/") {
			continue
		}
		scope := r.connectionScope(cv, comp)
		if scope.project == nil || scope.resource != nil {
			return false
		}
		prefix := projectEntitySource(r.controller.Target(), scope.project.String())
		if !slices.ContainsFunc(r.App.EntityReferenceProviders(), func(p shell.EntityReferenceProvider) bool {
			return p.ProjectItems != nil && ref.Source == prefix+p.ID
		}) {
			return false
		}
	}
	return true
}

func (r *Runtime) projectEntityReferences(cv *viewmodel.Conversation, comp *composer.State, ctx *composer.Context) {
	ctx.EntityDrop = nil
	providers := r.App.EntityReferenceProviders()
	if !slices.ContainsFunc(providers, func(p shell.EntityReferenceProvider) bool { return p.ProjectItems != nil }) {
		if catalog := r.composerCatalogs[cv.ID]; catalog != nil {
			catalog.closeEntityPage()
		}
		return
	}
	catalog := r.composerCatalog(cv.ID)
	scope := r.connectionScope(cv, comp)
	if ctx.Readonly || scope.project == nil || scope.resource != nil ||
		!slices.ContainsFunc(r.snapshot().Projects, func(p protocol.Project) bool { return p.ID == *scope.project }) {
		catalog.closeEntityPage()
		return
	}
	project := scope.project.String()
	// The source also keys the open picker path: never reinterpret a nested
	// page under a different execution node or project after a draft switch.
	prefix := projectEntitySource(r.controller.Target(), project)
	if p := catalog.entityPage; p != nil && (!strings.HasPrefix(p.source, prefix) || !comp.OnReferencePage(p.source, p.id)) {
		catalog.closeEntityPage()
	}
	var pages []composer.Reference
	for _, provider := range providers {
		if provider.ProjectItems == nil {
			continue
		}
		source := prefix + provider.ID
		group := provider.Group
		if group == "" {
			group = "reference_group_context"
		}
		pages = append(pages, composer.Reference{Source: source, Kind: composer.Page, ID: provider.ID,
			Label: provider.Label, Key: provider.Key, Group: group, Icon: provider.Icon, Alias: provider.Alias})
		comp.AddReferenceChildren(func(page composer.Reference) ([]composer.Reference, bool) {
			if page.Source != source || page.Kind != composer.Page {
				return nil, false
			}
			if p := catalog.entityPage; p != nil && p.source == source && p.id == page.ID {
				return p.rows, true
			}
			catalog.closeEntityPage()
			readCtx, cancel := context.WithCancel(r.ctx)
			p := &entityReferencePage{source: source, id: page.ID, cancel: cancel}
			catalog.entityPage = p
			key := ""
			if page.ID != provider.ID {
				key = strings.TrimPrefix(page.ID, "page:")
			}
			read := provider.ProjectItems(r.App, r.controller.Target(), project, key)
			if read == nil || !r.async(func() {
				defer cancel()
				items, err := read(readCtx, r.controller.Do)
				rows := entityReferenceRows(source, project, items)
				r.enqueue(func(c *ui.Context) {
					if catalog.entityPage != p || !comp.OnReferencePage(source, page.ID) {
						return
					}
					if err != nil {
						r.reportKeys(c, err, "reference_load_failed", "reference_load_failed", "reference_load_failed")
						return
					}
					p.rows = rows
				})
			}) {
				catalog.closeEntityPage()
			}
			return nil, true
		})
	}
	ctx.References = mergeEntityReferences(ctx.References, pages)
	ctx.EntityDrop = ProjectEntityDrop(r.App, r.controller.Target(), project)
}

// ProjectEntityDrop accepts native context from providers registered for this window.
func ProjectEntityDrop(app *shell.App, node protocol.NodeID, project string) func(ui.Element) (composer.Reference, bool) {
	resolve := func(drag shell.EntityReferenceDrag) composer.Reference {
		for _, provider := range app.EntityReferenceProviders() {
			if provider.ProjectItems != nil && provider.ID == drag.Provider {
				page := composer.Reference{Kind: composer.Page, Source: projectEntitySource(node, project) + provider.ID}
				return droppedEntity(app, node, project, []composer.Reference{page}, drag)
			}
		}
		return composer.Reference{}
	}
	return func(surface ui.Element) (composer.Reference, bool) {
		if drop, ok := ui.Drop[shell.EntityReferenceDrag](surface); ok {
			return resolve(drop), false
		}
		if drag, ok := ui.DragOver[shell.EntityReferenceDrag](surface); ok {
			return composer.Reference{}, resolve(drag).Kind == composer.Entity
		}
		return composer.Reference{}, false
	}
}

func droppedEntity(app *shell.App, node protocol.NodeID, project string, pages []composer.Reference, drag shell.EntityReferenceDrag) composer.Reference {
	if app == nil || drag.App != app || node != drag.Node || project == "" || drag.Item.Project != project || drag.Item.Current {
		return composer.Reference{}
	}
	source := projectEntitySource(node, project) + drag.Provider
	if slices.ContainsFunc(pages, func(p composer.Reference) bool { return p.Kind == composer.Page && p.Source == source }) {
		if rows := entityReferenceRows(source, project, []shell.EntityReferenceItem{drag.Item}); len(rows) == 1 && rows[0].Kind == composer.Entity {
			return rows[0]
		}
	}
	return composer.Reference{}
}
