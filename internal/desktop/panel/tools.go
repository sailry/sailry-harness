package panel

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// page is a browser tab's chrome state: the address as typed and the
// addresses visited, with the one shown.
type page struct {
	address string
	history []string
	at      int // the index in history shown, -1 for none
	live    BrowserAddress
}

// Go visits an address: the history after the one shown is dropped, as a
// browser does. An empty address does nothing.
func (b *page) Go(address string) bool {
	address = strings.TrimSpace(address)
	if address == "" {
		return false
	}
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	b.history = append(b.history[:b.at+1], address)
	b.at = len(b.history) - 1
	b.address = address
	return true
}

// Browse opens another browser tab at address, shown, and returns it. A
// sample panel loads nothing: the tab shows the address. A live panel's owner
// loads the page of the tab it is given.
func (s *State) Browse(address string) Tab {
	t := s.AddBrowser(true)
	if t == (Tab{}) {
		return t
	}
	// The tab's history begins at address, not at the dataset's own page.
	b := s.pageOf(t.ID)
	b.history, b.at = nil, -1
	b.Go(address)
	return t
}

// Step goes back (-1) or forward (1) in the history.
func (b *page) Step(d int) {
	if i := b.at + d; i >= 0 && i < len(b.history) {
		b.at, b.address = i, b.history[i]
	}
}

func (s *State) pageOf(id string) *page {
	if s.pagesOf == nil {
		s.pagesOf = map[string]*page{}
	}
	b := s.pagesOf[id]
	if b == nil {
		b = &page{at: -1}
		s.pagesOf[id] = b
		// A dataset with a page of its own opens its browser on it.
		if !s.Live && s.Data != nil {
			b.Go(s.Data.Page.Address)
		}
	}
	return b
}

// PruneBrowserChrome releases chrome of tabs removed outside the mounted
// strip. hasTab must include parked conversations.
func (s *State) PruneBrowserChrome(hasTab func(Tab) bool) {
	for id := range s.pagesOf {
		if !hasTab(Tab{Kind: Browser, ID: id}) {
			delete(s.pagesOf, id)
		}
	}
}

// sample is the dataset's own page when the tab shows its address, nil
// otherwise: the demo's browser shows that one page and loads nothing.
func (s *State) sample(b *page) *viewmodel.WebPage {
	if s.Live || s.Data == nil || s.Data.Page.Address == "" || b.at < 0 {
		return nil
	}
	bare := func(address string) string {
		if _, rest, ok := strings.Cut(address, "://"); ok {
			address = rest
		}
		return strings.TrimRight(address, "/")
	}
	if bare(b.history[b.at]) != bare(s.Data.Page.Address) {
		return nil
	}
	return &s.Data.Page
}

// samples reports whether the dataset has a page of its own, as the demo's:
// its browser then behaves as one, without the preview's toasts.
func (s *State) samples() bool { return !s.Live && s.Data != nil && s.Data.Page.Address != "" }

// RenderBrowserSample shows isolated address and history controls over the
// sample page. ⌘R reloads while the focus is in it. The preview loads
// nothing: going and reloading toast so. The demo opens on its dataset's
// page, drawn here from the dataset, and any other address fails to load, as
// it reaches no network.
func RenderBrowserSample(c *ui.Context, s *State, t Tab) {
	if s.Live {
		empty(c, icons.Web, "unavailable")
		return
	}
	background := func() style.Color { return theme.Of(c).Background }
	b := s.pageOf(t.ID)
	col := ui.Column().Key("browser").Style(style.Grow(1), style.MinHeight(0))
	sampled := s.samples()
	col.OnShortcut(ui.Cmd, ui.KeyR, func() {
		if !sampled {
			notice(c)
		}
	})
	address := ui.NewSignal(b.address)
	current := ui.NewSignal(b.at)
	navigate := func() { address.Set(b.address); current.Set(b.at); s.updates.notify() }
	col.Children(func() {
		toolbar(c, "toolbar", func() {
			kit.Action(c, icons.ArrowLeft, i18n.T(c, "browser_back"), false).Disabled(func() bool { current.Get(); return b.at <= 0 }).OnClick(func() { b.Step(-1); navigate() })
			kit.Action(c, icons.ArrowRight, i18n.T(c, "browser_forward"), false).Disabled(func() bool { current.Get(); return b.at >= len(b.history)-1 }).OnClick(func() { b.Step(1); navigate() })
			kit.Action(c, icons.Reload, i18n.T(c, "browser_reload"), false).Disabled(func() bool { current.Get(); return b.at < 0 }).OnClick(func() {
				if !sampled {
					notice(c)
				}
			})
			label := i18n.T(c, "browser_address")
			input := ui.TextInput(address).Placeholder(label).OnChange(func() { b.address = address.Peek() }).OnSubmit(func() {
				if b.Go(address.Peek()) {
					navigate()
					if !sampled {
						notice(c)
					}
				}
			})
			input.Label(label).Style(style.Grow(1), style.Height(28))
		})
		ui.DynamicOn(current.Get, func(_ int) {
			if sampled {
				if page := s.sample(b); page != nil {
					ui.ScrollView().Key("page").Style(style.Grow(1), style.MinHeight(0), style.Background(background)).Children(func() {
						ui.Column().Style(style.Padding(24), style.Width(style.Fill)).Children(func() {
							kit.Markdown(c, page.Text, kit.MarkdownProps{})
						})
					})
				} else if b.at >= 0 {
					kit.Result(c, kit.ResultProps{Icon: icons.Web, Title: i18n.T(c, "browser_load_failed"), SubTitle: b.history[b.at]}).Style(style.Grow(1), style.Justify(style.Center))
				}
				return
			}
			text := i18n.T(c, "resource_browser_preview")
			if b.at >= 0 {
				text = b.history[b.at] + "\n" + text
			}
			placeholder(c, icons.Web, text, background)
		})
	})
}

// term is a terminal tab's chrome state: its folder and find bar.
type term struct {
	find  bool
	query string
	match int
	cwd   string
}

func (s *State) termOf(id string) *term {
	if s.terms == nil {
		s.terms = map[string]*term{}
	}
	x := s.terms[id]
	if x == nil {
		x = &term{cwd: s.Cwd}
		s.terms[id] = x
	}
	return x
}

// HasTerminalChrome reports whether a terminal has find bar or folder state
// that should follow it if its running shell is reopened.
func (s *State) HasTerminalChrome(id string) bool { return s.terms[id] != nil }
