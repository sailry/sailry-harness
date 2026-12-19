//go:build mygo1

package shell

import (
	"encoding/hex"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
)

// Source is a knowledge citation's identity
// (sailry-knowledge://<collection>/<chunk>?revision=<rev>).
type Source struct {
	Collection, Chunk, Revision, Node string
}

// ParseSource reads a knowledge link, rejecting what the reference rejects:
// another scheme, a user, password or port, a fragment, more path segments,
// and query fields other than revision and an optional storage Node.
func ParseSource(link string) (Source, bool) {
	u, err := url.Parse(link)
	if err != nil || !strings.EqualFold(u.Scheme, "sailry-knowledge") || u.User != nil || u.Port() != "" ||
		u.Fragment != "" || strings.Contains(link, "#") || u.Host == "" {
		return Source{}, false
	}
	chunk := strings.TrimPrefix(u.Path, "/")
	if chunk == "" || strings.Contains(chunk, "/") {
		return Source{}, false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["revision"]) != 1 || q.Get("revision") == "" || len(q) > 2 || len(q["node"]) > 1 || len(q) == 2 && q.Get("node") == "" {
		return Source{}, false
	}
	return Source{Collection: u.Host, Chunk: chunk, Revision: q.Get("revision"), Node: q.Get("node")}, true
}

// CitationView holds a window's current source. The module supplies the dialog.
type CitationView struct {
	Open     bool
	Citation preview.Citation
	Page     int
	Live     *Reading
}

// Reading is one page of a citation read from its Node. The controller owns
// it: it replaces the page and the ends as Previous and Next load.
type Reading struct {
	Node, Collection                  string
	Title, Host, Path, Position, Text string
	First, Last, Pending              bool
	Unavailable                       bool
	Turn                              func(forward bool)
}

// ShowKnowledge opens the viewer on a page read from a Node.
func (a *App) ShowKnowledge(r *Reading) { a.reading = &CitationView{Open: true, Live: r}; a.Notify() }

// CloseKnowledge releases a restricted projection, including text held by a
// callback that still refers to the old page.
func (a *App) CloseKnowledge() {
	if a.reading != nil && a.reading.Live != nil {
		*a.reading.Live = Reading{}
	}
	a.reading = nil
	a.Notify()
}

// Reading is the live page the viewer shows, nil once it is closed.
func (a *App) Reading() *Reading {
	if a.reading == nil || !a.reading.Open {
		return nil
	}
	return a.reading.Live
}

// OpenKnowledge opens a knowledge link of a conversation on its Node.
func (a *App) OpenKnowledge(c *ui.Context, session, link string) {
	node := ""
	if cv := a.Data.Find(session); cv != nil {
		node = cv.Node
	}
	a.openKnowledge(c, node, link)
}

// OpenKnowledgeOn opens a knowledge link on a specific Node in the viewer.
func (a *App) OpenKnowledgeOn(c *ui.Context, node, link string) {
	a.openKnowledge(c, node, link)
}

// openKnowledge opens a knowledge link in the viewer, or tells it is not
// one.
func (a *App) openKnowledge(c *ui.Context, node, link string) {
	if !a.Preview && !a.Demo() {
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "sailry-knowledge" || u.User != nil {
			kit.Toast(c, kit.Failed, i18n.T(c, "knowledge_citation_invalid"))
			return
		}
		target := LinkTarget{Route: LinkRoute{Kind: LinkScheme, Name: u.Scheme}, URL: link}
		if id, err := hex.DecodeString(node); err == nil && len(id) == len(target.Node) {
			copy(target.Node[:], id)
		}
		var active atomic.Bool
		active.Store(true)
		defer active.Store(false)
		var actions LinkActions
		if open := a.Hooks.OpenKnowledge; open != nil {
			actions.OpenKnowledge = func(c *ui.Context, source Source) {
				if active.Load() {
					open(c, node, source)
				}
			}
		}
		if handled, err := a.DispatchLink(c, target, actions); !handled || err != nil {
			kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
		}
		return
	}
	if a.citationRenderer == nil {
		kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
		return
	}
	source, ok := ParseSource(link)
	if !ok {
		kit.Toast(c, kit.Failed, i18n.T(c, "knowledge_citation_invalid"))
		return
	}
	if a.Hooks.OpenKnowledge != nil && !a.Demo() {
		a.Hooks.OpenKnowledge(c, node, source)
		return
	}
	for _, ct := range a.Data.Citations {
		if ct.Link == link {
			a.reading = &CitationView{Open: true, Citation: ct}
			a.Notify()
			return
		}
	}
	kit.Toast(c, kit.Failed, i18n.T(c, "knowledge_citation_invalid"))
}

// overlays are the window-level dialogs and viewers, independent of the page.
func (a *App) overlays(c *ui.Context) {
	// Demo swaps the sidebar. Keep independent overlays mounted, and keep
	// the picker's later position so a nested picker stays above its dialog.
	currentSidebar := func() *sidebar.State { a.Observe(); return a.Sidebar }
	ui.DynamicOn(currentSidebar, func(s *sidebar.State) { sidebar.Dialogs(c, s) })
	a.searchOverlay(c)
	// The controller may update a live page without replacing the reader.
	// Only those values (not a sidebar swap) change the rendered citation.
	type citationPage struct {
		view                                    *CitationView
		live                                    *Reading
		page                                    int
		open, first, last, pending, unavailable bool
		title, host, path, position, text       string
	}
	ui.DynamicOn(func() citationPage {
		a.Observe()
		r := a.reading
		if r == nil || a.citationRenderer == nil {
			return citationPage{}
		}
		p := citationPage{view: r, live: r.Live, page: r.Page, open: r.Open}
		if live := r.Live; live != nil {
			p.first, p.last, p.pending, p.unavailable = live.First, live.Last, live.Pending, live.Unavailable
			p.title, p.host, p.path, p.position, p.text = live.Title, live.Host, live.Path, live.Position, live.Text
		}
		return p
	}, func(p citationPage) {
		r := p.view
		if r == nil {
			return
		}
		if r.Open {
			a.citationRenderer(c, r)
		}
		if !r.Open && a.reading == r {
			a.CloseKnowledge()
		}
	})
	a.downloadDialog(c)
	a.welcome(c)
	a.selectionDialog(c)
	a.closeDialog(c)
	// The file picker opens from other dialogs, so it is built after them.
	ui.DynamicOn(currentSidebar, func(s *sidebar.State) { s.Picker.View(c) })
}
