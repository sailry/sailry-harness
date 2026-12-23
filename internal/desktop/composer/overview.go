package composer

import (
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Overview supplies the session activity shown in the right panel or the
// compact fallback: how the current turn goes, its task
// progress and subagents, the files the session changed, and its outputs
// and sources, which the Host lists a page at a time.
type Overview struct {
	// Session is false on a draft, which has nothing to list: the button
	// is disabled.
	Session bool
	// Usage is the same window snapshot as the composer meter.
	Usage                          *conversation.ContextStats
	sessionName, model, permission string
	project                        *Project
	// Turn tells there is a current turn: Status is how it goes and Elapsed
	// how long it ran.
	Turn     bool
	Status   conversation.RunStatus
	Elapsed  time.Duration
	Children []OverviewChild
	// Steps is the current turn's task progress, nil for none; Active
	// animates the step in progress.
	Steps  []conversation.Step
	Active bool
	// Changes are the files the session's turns changed, each once.
	Changes []OverviewChange
	// GitChanges are the worktree's live Git totals and recent changed files.
	GitChanges *Changes
	// Output and Sources are the rows read so far. Citations are the
	// current turn's cited pages, after the read sources.
	Output, Sources []OverviewAsset
	Citations       []conversation.Citation
	// Loading is a read under way, Failed its failure (Retry reads the same
	// page again) and More a page still unread.
	Loading, Failed, More bool
	Before                uint64 // Exclusive history cursor, zero while a read is in flight.

	// Opened tells the owner the overview shows or no longer does: it reads
	// the first page when what it holds is behind, and drops a read under
	// way.
	Opened func(open bool)
	// Load reads the next page (more) or the page that failed.
	Load             func(more bool)
	OpenChild        func(id string)
	OpenAsset        func(id string)
	ResolveThumbnail func(id string, detail bool) *conversation.Image
	OpenSource       func(uri string)
	// OpenChange reviews a changed file in the turn that changed it last.
	OpenChange func(turn, path string)

	// Custom module overview overrides (e.g. Bot/Group contact cards).
	Title      string
	Icon       *ui.SVG
	Badge      int
	Attention  bool
	CustomBody func(c *ui.Context, close func())
	// An empty key preserves snapshot renderers that need every publication.
	BodyKey string
}

// OverviewChange is a file the session changed: the lines its turns added
// and removed, and the last turn that changed it.
type OverviewChange struct {
	Turn, Path     string
	Added, Removed int
}

// empty reports whether the overview has nothing to show but its status.
func (o *Overview) empty() bool {
	return len(o.Children)+len(o.Steps)+len(o.Changes)+len(o.Output)+len(o.Sources)+len(o.Citations) == 0 &&
		(o.GitChanges == nil || len(o.GitChanges.Recent) == 0) &&
		!o.Loading && !o.Failed
}

func overviewDiffTotals(o *Overview) (added, removed int) {
	if len(o.Changes) == 0 && o.GitChanges != nil {
		return o.GitChanges.Added, o.GitChanges.Removed
	}
	for _, ch := range o.Changes {
		added += ch.Added
		removed += ch.Removed
	}
	return added, removed
}

// OverviewChild is a subagent of the current turn: Status is an i18n key,
// shown for one that neither runs nor completed.
type OverviewChild struct {
	ID, Name, Status   string
	Running, Completed bool
	// Avatar is the avatar of the role it runs as, "" for its identicon.
	Avatar string
}

// OverviewAsset is an output or a source: Name is its whole name, the row's
// accessible name, and Label what the row shows when it is shorter (a
// source file's last element, with the path as its tooltip).
type OverviewAsset struct {
	ID, Name, Label string
	Picture         bool
	Thumbnail       *conversation.Image
	Time            string
	Icon            *ui.SVG
}

// OverviewState is the overview's own state, as a popover or a column.
type OverviewState struct {
	overviewDetail
	listView, popup    *ui.Signal[bool]
	usageOpen          bool
	groups             []*ui.Signal[bool]
	registering        []overviewGroup
	groupStatus        *ui.Signal[int]
	revision           *ui.Signal[struct{}]
	galleryVersion     *ui.Signal[uint64]
	hasGroups, anyOpen bool
	foldCommand        *bool

	open, was bool
	more      bool // the read that failed was for a further page
	// Docked disclosures survive switching tabs and unmounting the panel.
	disclosures map[string]*ui.Signal[bool]
	// folded hides a section without forgetting whether it was shown whole.
	folded map[string]bool
	// all are the sections shown whole past their first rows.
	all map[string]bool
	// refolded is the section just folded back to its first rows, whose
	// row showing it whole takes the focus and comes into view once.
	refolded string
	// Docked means the conversation has room for the overview column.
	Docked bool
}

// Refresh publishes an in-place change to the mounted overview model.
// Local disclosure, preview and scroll state belong to the overview, not the window.
func (s *OverviewState) Refresh() {
	s.Publish()
}

// Publish rechecks a host snapshot without discarding local interactions.
func (s *OverviewState) Publish() {
	if s.revision != nil {
		s.revision.Notify()
	}
}

func (s *OverviewState) observeOverview() {
	if s.revision == nil {
		// The header and transcript can rebind the shared model as they
		// mount. Notify its existing views without replacing their state.
		s.revision = ui.NewSignal(struct{}{}).OwnedWrite()
	}
	s.revision.Get()
}

func (s *OverviewState) galleryRevision() *ui.Signal[uint64] {
	if s.galleryVersion == nil {
		s.galleryVersion = ui.NewSignal(uint64(0))
	}
	return s.galleryVersion
}

// Open reports whether the popover shows.
func (s *OverviewState) Open() bool { return s.open }

func (s *OverviewState) sync(o *Overview) {
	if s.open == s.was {
		return
	}
	s.was = s.open
	if s.open {
		s.more = false
	}
	if o != nil && o.Opened != nil {
		o.Opened(s.open)
	}
}

// A retained renderer owns its bindings and callbacks until the owner
// changes. A snapshot renderer still receives every published replacement.
func (s *OverviewState) customBody(o *Overview) func() bool {
	type body struct {
		custom bool
		key    string
	}
	current := overviewValue(s, func() body { return body{o.CustomBody != nil, o.BodyKey} })
	return func() bool {
		v := current()
		if v.custom && v.key == "" {
			s.observeOverview()
		}
		return v.custom
	}
}

// OverviewButton keeps activity accessible on hosts without a details panel.
func OverviewButton(c *ui.Context, s *OverviewState, o *Overview, size float32) {
	s.Docked = false
	if !OverviewCardShown(o) {
		s.open = false
	}
	s.sync(o)
	s.popup = ui.NewSignal(s.open)
	ui.Watch(s.popup.Get, func(v, _ bool) { s.open = v; s.sync(o) })
	overviewButton(c, s, o, size, s.popup.Get, func() { s.popup.Set(!s.popup.Peek()) })
}

// OverviewPanelButton shares the overview badge and change totals with the
// compact trigger. The panel owns selection and controls its own visibility.
func OverviewPanelButton(c *ui.Context, s *OverviewState, o *Overview, size float32, shown bool, toggle func()) {
	s.Docked = true
	if s.open {
		s.open = false
		s.sync(o)
	}
	overviewButton(c, s, o, size, func() bool { return shown }, toggle)
}

func overviewButton(c *ui.Context, s *OverviewState, o *Overview, size float32, shown func() bool, toggle func()) {
	// The popup belongs to the trigger. Keep both mounted through clock,
	// progress, badge and worktree updates, including the first change.
	type identity struct {
		title  string
		icon   *ui.SVG
		custom bool
	}
	current := overviewValue(s, func() identity { return identity{o.Title, o.Icon, o.CustomBody != nil} })
	ui.Dynamic(func() {
		v := current()
		title := v.title
		if title == "" {
			title = i18n.T(c, "chat_assets_title")
		}
		icon := v.icon
		if icon == nil {
			icon = icons.Tasks
		}
		type counts struct {
			badge, added, removed int
			attention             bool
		}
		totals := overviewValue(s, func() counts {
			v := counts{badge: o.Badge, attention: o.Attention}
			if git := o.GitChanges; git != nil {
				v.added, v.removed = git.Added, git.Removed
			}
			return v
		})
		wide := func() bool {
			n := totals()
			return n.badge > 0 || n.added > 0 || n.removed > 0
		}
		trigger := kit.GhostLook(c, ui.ButtonBase().Key("overview"), false).Label(title).Disabled(overviewValue(s, func() bool { return !OverviewCardShown(o) })).OnClick(toggle)
		kit.Tooltip(c, trigger, title)
		trigger.Style(style.Height(size), style.Dynamic(func() style.Attr {
			p := theme.Of(c)
			if !wide() {
				if shown() {
					return style.Of(style.Width(size), style.Background(p.SelectionAccent()))
				}
				return style.Width(size)
			}
			shape := style.Of(style.PaddingX(8), style.Gap(6), style.Radius(8))
			if shown() {
				return style.Of(shape, style.Background(p.SelectionAccent()), style.TextColor(p.Foreground))
			}
			return style.Of(shape, style.Background(style.Transparent), style.TextColor(p.MutedForeground), style.Hover(style.Background(p.Hover)))
		}))
		trigger.Description(func() string {
			n := totals()
			if n.added > 0 || n.removed > 0 {
				return fmt.Sprintf("+%d -%d", n.added, n.removed)
			}
			return ""
		})
		trigger.Children(func() {
			ui.Icon(icon).Style(style.FontSize(kit.IconFont), style.When(wide, style.FontSize(14)), style.Shrink(0))
			ui.Dynamic(func() {
				n := totals()
				if n.badge > 0 {
					if n.attention {
						kit.Badge(c, strconv.Itoa(n.badge), kit.Caution)
					} else {
						kit.Tag(c, strconv.Itoa(n.badge)).Style(style.Shrink(0))
					}
				}
				if n.added > 0 || n.removed > 0 {
					ui.Row().Key("diff").Style(style.Gap(6), style.Align(style.Center), style.Shrink(0)).Children(func() {
						ui.Textf("+%d", n.added).Style(style.FontSize(kit.BadgeFont), style.FontFeatures("tnum"), style.SingleLine(true), style.TextColor(func() style.Color { return theme.Of(c).Success }))
						ui.Textf("-%d", n.removed).Style(style.FontSize(kit.BadgeFont), style.FontFeatures("tnum"), style.SingleLine(true), style.TextColor(func() style.Color { return theme.Of(c).Danger }))
					})
				}
			})
			active := overviewValue(s, func() bool { return o.Active || o.Attention })
			ui.Show(func() bool { return !wide() && !shown() && active() }, func() {
				dot := func() style.Color {
					p := theme.Of(c)
					if totals().attention {
						return p.Warning
					}
					return p.Primary
				}
				ui.Box().Key("running").Style(style.Position(style.Absolute), style.Top(size/2-9), style.Right(size/2-9), style.Size(6), style.Radius(3), style.Background(dot)).PassThrough(true)
			})
		})
		if s.Docked {
			return
		}
		trigger.HasPopup(ui.PopupDialog).Expanded(s.popup)
		maxH := func() float32 { return max(c.Size().Get().Height-128, 120) }
		kit.Popover(c, trigger, s.popup, func(panel ui.Element) {
			pad := float32(12)
			if o.CustomBody != nil {
				pad = 0
			}
			panel.Style(style.Padding(pad), style.Width(OverviewWidth)).Label(title).Children(func() {
				if o.CustomBody != nil {
					ui.Column().Key("overview-custom").Style(style.Width(style.Fill), style.MaxHeight(maxH), style.Overflow(style.Clip)).Children(func() {
						custom := s.customBody(o)
						ui.Dynamic(func() {
							if custom() {
								o.CustomBody(c, func() { s.popup.Set(false) })
							}
						})
					})
					return
				}
				ui.ScrollView().Key("overview-body").Style(style.MaxHeight(maxH)).Children(func() {
					ui.Dynamic(func() { s.body(c, o, true) })
				})
			})
		}, ui.Placement{Side: ui.SideBottom, Align: style.End})
	})
}

// OverviewCardShown reports whether the overview is a session's, which has
// a card wherever there is room for one, even before its first activity.
func OverviewCardShown(o *Overview) bool { return o != nil && (o.Session || o.CustomBody != nil) }

// OverviewWidth is the compact popover's width.
const OverviewWidth = 320

// overviewRows is how many rows a long section lists before a row that
// shows it whole.
const overviewRows = 3

// OverviewPanel draws only the content. The owning tab supplies the surface,
// bounds and scrolling contract for a custom body.
func OverviewPanel(c *ui.Context, s *OverviewState, o *Overview) {
	if !OverviewCardShown(o) {
		return
	}
	if !s.was {
		s.was = true
		s.more = false
		if o.Opened != nil {
			o.Opened(true)
		}
	}
	title := overviewValue(s, func() string {
		if o.Title != "" {
			return o.Title
		}
		return i18n.T(c, "chat_assets_title")
	})
	ui.Column().Key("overview-panel").Style(style.Size(style.Fill), style.MinHeight(0), style.MinWidth(0), style.Overflow(style.Clip)).Role(ui.RoleComplementary).Label(title).Children(func() {
		if s.scroll == nil {
			s.scroll = ui.NewScrollState()
		}
		custom := overviewValue(s, func() bool { return o.CustomBody != nil })
		detail := s.detailSelection(o)
		view := ui.NewMemo(func() *ui.ScrollState { return detail.Get().scroll })
		// Only the scrollable branch changes on navigation. The usage
		// disclosure below it is also shared with the picture preview.
		ui.Show(func() bool { return view.Get() != nil }, func() {
			ui.Dynamic(func() {
				if scroll := view.Get(); scroll != nil {
					s.buildGroups(c, func() { s.showDetail(c, o, detail, scroll) })
				}
			})
		}, func() {
			body := s.customBody(o)
			ui.Dynamic(func() {
				s.buildGroups(c, func() {
					if body() {
						o.CustomBody(c, func() {})
						return
					}
					s.detailID, s.originID = "", ""
					ui.ScrollView().Key("overview-body").TrackScroll(s.scroll).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.MinHeight(0), style.PaddingX(OverviewInset)).Scrollbars(false).Children(func() { s.body(c, o, false) })
				})
			})
		})
		ui.Show(func() bool { return !custom() }, func() {
			ui.Column().Key("usage").Style(style.Width(style.Fill), style.Shrink(0), style.PaddingX(OverviewInset)).Children(func() {
				footer := ui.Column().Key("footer").Style(style.Width(style.Fill), style.MinWidth(0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(func() style.Color { return theme.Of(c).Separator() }), style.Padding(12, 0, 22, 0))
				footer.Style(style.When(compactOverview(c), style.Padding(7, 0, 16, 0)))
				footer.Children(func() {
					usage := s.panelUsage(o)
					ui.Dynamic(func() { conversation.ContextMeterDisclosure(c, usage.Get(), &s.usageOpen) })
				})
			})
		})
	})
}

// OverviewClosed tells the owner a column no longer shows, as a popover's
// closing does.
func OverviewClosed(s *OverviewState, o *Overview) {
	if s.was && !s.open {
		s.was = false
		if o != nil && o.Opened != nil {
			o.Opened(false)
		}
	}
}

// The popover keeps the compact run status. The docked panel starts with
// the session identity and lets the transcript own the run status.
func (s *OverviewState) body(c *ui.Context, o *Overview, popover bool) {
	p := theme.Of(c)
	height, gap := float32(37), float32(0)
	if popover {
		height, gap = 30, 8
	}
	body := ui.Column().Key("overview").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(gap))
	contentSize := body.Size()
	body.Children(func() {
		if popover {
			type turn struct {
				exists bool
				status conversation.RunStatus
			}
			current := overviewValue(s, func() turn { return turn{o.Turn, o.Status} })
			ui.Dynamic(func() { current(); s.head(c, o) })
			ui.Show(overviewValue(s, o.empty), func() {
				ui.Dynamic(func() {
					ui.Text(i18n.T(c, "chat_assets_waiting")).Style(style.PaddingX(6), style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
				})
			})
		} else {
			s.identity(c, o)
		}
		sections := map[string]*ui.Signal[uint64]{}
		section := func(key, label string, count func() int, progress func() string, trailing func(), rows func()) {
			revision := ui.NewSignal(uint64(0))
			if !popover && key == "output" {
				revision = s.galleryRevision()
			}
			sections[key] = revision
			visible := func() bool { return count() > 0 }
			if !popover {
				if s.disclosures == nil {
					s.disclosures = make(map[string]*ui.Signal[bool])
				}
				if s.disclosures[key] == nil {
					s.disclosures[key] = ui.NewSignal(key != "sources")
				}
				group := kit.SidebarGroup{Key: key, Open: s.disclosures[key]}
				s.registerGroup(group.Open, visible)
				title := func() string {
					if key == "output" {
						s.observeOverview()
						if o.Status == conversation.Cancelled {
							return i18n.T(c, "chat_assets_generated")
						}
					}
					return i18n.T(c, label)
				}
				var badge func(ui.Element)
				shownCount := count
				if progress != nil {
					shownCount = func() int { return 0 }
					badge = func(button ui.Element) {
						button.Description(progress)
						ui.Dynamic(trailing)
					}
				} else if trailing != nil {
					group.Actions = func(style.Color) {
						if key != "output" || group.Open.Get() {
							trailing()
						}
					}
				}
				if key == "sources" {
					stack := overviewList(s, func() []OverviewAsset { return o.Sources[:min(3, len(o.Sources))] })
					group.Actions = func(style.Color) {
						if !group.Open.Get() {
							stack()
							s.sourceStack(c, o)
						}
					}
				}
				ui.Show(visible, func() {
					ui.Dynamic(func() { drawOverviewSection(c, group, false, title, shownCount, badge, rows) })
				})
				return
			}
			ui.Show(visible, func() {
				ui.Dynamic(func() {
					kit.InspectorDivider(c, key)
					open := ui.NewSignal(!s.folded[key])
					kit.InspectorRows(c, key).Children(func() {
						kit.InspectorHeading(c).Children(func() {
							title := i18n.T(c, label)
							toggle := ui.ButtonBase().Key("title").Label(title).Expanded(open).Style(style.Height(style.Fill), style.Shrink(1), style.MinWidth(0), style.Gap(4), style.Justify(style.Start), style.Cursor(style.CursorPointer), style.TextColor(p.Foreground))
							hovered := ui.NewSignal(false)
							toggle.OnHover(hovered.Set)
							toggle.Children(func() {
								ui.Text(title).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
								ui.Icon(icons.ChevronRight).Style(style.FontSize(14), style.Shrink(0), style.Opacity(0), style.When(hovered, style.Opacity(1)), style.When(open, style.Rotate(90)))
							}).OnClick(func() {
								if s.folded == nil {
									s.folded = map[string]bool{}
								}
								s.folded[key] = open.Peek()
								open.Set(!open.Peek())
							})
							if trailing != nil {
								ui.Dynamic(trailing)
							}
						})
						ui.Show(open, func() {
							ui.Column().Key("rows").Style(style.Width(style.Fill), style.MinWidth(0)).Children(rows)
						})
					})
				})
			})
		}
		ghost := func(key, name string, content func()) ui.Element {
			b := ui.ButtonBase().Key(key).Label(name).Style(style.Cursor(style.CursorPointer), style.Width(style.Fill), style.MinWidth(0), style.Height(height), style.PaddingX(6), style.Gap(9), style.Justify(style.Start), style.Align(style.Center))
			if !popover {
				b.Style(style.PaddingX(0), style.Gap(10))
			}
			return kit.InspectorLabel(c, b).Children(content)
		}
		// A row opens what it names, closing the popover; expand lists a
		// section whole and keeps it open.
		row := func(key, name string, content func(), click func()) ui.Element {
			var b ui.Element
			if popover {
				b = ghost(key, name, content)
			} else {
				b = kit.InspectorButton(c, name).Key(key).Style(style.Height(height), style.Gap(10)).Children(content)
			}
			b.Style(style.TextColor(p.BodyInk()))
			return b.OnClick(func() {
				if popover {
					s.popup.Set(false)
				}
				click()
			})
		}
		expand := func(key, name, section string, content func()) ui.Element {
			return ghost(key, name, content).OnClick(func() {
				if s.all == nil {
					s.all = map[string]bool{}
				}
				s.all[section] = true
				sections[section].Notify()
			})
		}
		name := func(text string) ui.Element {
			return ui.Text(text).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		}
		// capped lists a section's first rows, then a row showing it whole.
		// A foldable section shown whole ends in a row folding it back, so a
		// long list scrolled to its end need not be scrolled back up; the row
		// showing it whole then takes the focus and comes into view.
		outputLimit := func() int {
			if popover || s.galleryList().Get() {
				return overviewRows
			}
			s.galleryRevision().Get()
			return galleryColumns(s.galleryWidth)
		}
		limit := func(key string, n int) int {
			sections[key].Get()
			if s.all[key] {
				return n
			}
			if key == "output" {
				return min(n, outputLimit())
			}
			return min(n, overviewRows)
		}
		capped := func(key string, count func() int, foldable bool) {
			ui.Dynamic(func() {
				n := count()
				shown := limit(key, n)
				refolded := s.refolded == key
				if refolded {
					s.refolded = ""
				}
				switch {
				case shown < n:
					label, count := i18n.T(c, "chat_assets_all"), strconv.Itoa(n)
					if !popover {
						label = i18n.T(c, "chat_assets_show_more")
					}
					b := expand("all-"+key, label+" "+count, key, func() {
						ui.Icon(icons.ChevronDown).Style(style.FontSize(15), style.Shrink(0))
						ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					})
					if refolded {
						b.AutoFocus().ScrollIntoView(ui.ScrollIntoViewOptions{})
					}
				case foldable && s.all[key]:
					fold := i18n.T(c, "chat_assets_fold")
					ghost("fold-"+key, fold, func() {
						ui.Icon(icons.ChevronUp).Style(style.FontSize(15), style.Shrink(0))
						name(fold)
					}).OnClick(func() {
						delete(s.all, key)
						s.refolded = key
						sections[key].Notify()
					})
				}
			})
		}

		type progressState struct {
			done, total int
			success     bool
		}
		progress := overviewValue(s, func() progressState {
			n, done := len(o.Steps), 0
			for _, st := range o.Steps {
				if st.State == conversation.StepCompleted || st.State == conversation.StepSkipped {
					done++
				}
			}
			return progressState{done, n, done == n && o.Status != conversation.Cancelled && o.Status != conversation.Failed}
		})
		tally := func() string { v := progress(); return fmt.Sprintf("%d/%d", v.done, v.total) }
		section("progress", "chat_assets_progress", func() int { return progress().total }, tally, func() {
			tag := kit.Tag(c, tally()).Style(style.FontFeatures("tnum"), style.Shrink(0))
			if !popover && progress().success {
				tag.Style(style.Background(p.Success.Alpha(0.12)), style.TextColor(p.Success), style.Radius(5))
				ui.Spacer()
				ui.Text(i18n.T(c, "activity_completed")).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.Success), style.Shrink(0))
			}
		}, func() {
			ui.Column().Key("steps").Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
				steps := overviewList(s, func() []conversation.Step { return o.Steps })
				type step struct {
					index           int
					item            conversation.Step
					active, stopped bool
				}
				type runState struct{ active, stopped bool }
				run := overviewValue(s, func() runState { return runState{o.Active, o.Status == conversation.Cancelled} })
				ui.For(func() []step {
					items := steps()
					rows := make([]step, len(items))
					for i, item := range items {
						rows[i] = step{index: i, item: item}
						if item.State == conversation.StepInProgress {
							v := run()
							rows[i].active, rows[i].stopped = v.active, v.stopped
						}
					}
					return rows
				}, func(row step) int { return row.index }, func(row step) {
					ui.Dynamic(func() { conversation.QuietSteps(c, []conversation.Step{row.item}, row.active, row.stopped) })
				})
			})
		})
		childCount := overviewValue(s, func() int { return len(o.Children) })
		section("activity", "chat_assets_activity", childCount, nil, nil, func() {
			children := overviewList(s, func() []OverviewChild { return o.Children })
			ui.Show(func() bool { sections["activity"].Get(); return popover && !s.all["activity"] }, func() {
				ui.Dynamic(func() {
					kids := children()
					n := len(kids)
					// One line of their avatars and how many finished, which
					// opens the list.
					done, running := 0, false
					for _, k := range kids {
						// A child that neither runs nor waits has ended,
						// whatever its outcome.
						if k.Completed || !k.Running && k.Status != "turn_queued" {
							done++
						}
						running = running || k.Running
					}
					summary := i18n.T(c, "subagent_count", "completed", done, "total", n)
					expand("children", summary, "activity", func() {
						shown := min(n, 4)
						ui.Box().Key("avatars").Style(style.Width(float32(18+12*(shown-1))), style.Height(18), style.Shrink(0)).Children(func() {
							for i := range shown {
								k := kids[i]
								ui.Box().Key(k.ID).Style(style.Position(style.Absolute), style.Left(float32(12*i)), style.Top(0)).Children(func() {
									kit.ChildAvatarState(c, k.ID, k.Avatar, 18, k.Running)
								})
							}
						})
						kit.Tag(c, fmt.Sprintf("%d/%d", done, n)).Style(style.FontFeatures("tnum"), style.Shrink(0))
						if running {
							kit.BusySized(c, 12)
						}
					})
				})
			}, func() {
				ui.For(children, func(k OverviewChild) string { return k.ID }, func(k OverviewChild) {
					ui.Dynamic(func() {
						label := k.Name
						if label == "" {
							label = i18n.T(c, "chat_child")
						}
						b := row("child-"+k.ID, label, func() {
							kit.ChildAvatarState(c, k.ID, k.Avatar, 16, k.Running)
							name(label)
							if !popover && k.Running && k.Status != "" {
								ui.Text(i18n.T(c, k.Status)).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.Primary), style.Shrink(0))
							} else if k.Completed {
								ui.Icon(icons.Check).Style(style.FontSize(16), style.Shrink(0), style.TextColor(p.Success))
							}
						}, func() {
							if o.OpenChild != nil {
								o.OpenChild(k.ID)
							}
						})
						if k.Status != "" {
							kit.Tooltip(c, b, i18n.T(c, k.Status))
						}
					})
				})
			})
		})
		outputCount := overviewValue(s, func() int { return len(o.Output) })
		if !popover {
			section("output", "chat_assets_output", outputCount, nil, func() { s.galleryActions(c) }, func() {
				ui.Dynamic(func() { s.gallery(c, o, len(o.Output)) })
				s.historyEdge(c, o, func() int {
					if n := outputCount(); limit("output", n) == n {
						return n
					}
					return -1
				})
				capped("output", outputCount, true)
			})
		}
		fileIcon := func(icon *ui.SVG, ink style.Color) {
			if icon == nil {
				icon = icons.File
			}
			ui.Box().Style(style.Size(22), style.Shrink(0), style.Radius(p.Radius), style.Align(style.Center), style.Justify(style.Center), style.Background(ink.Alpha(0.13))).Children(func() {
				ui.Icon(icon).Style(style.FontSize(14), style.TextColor(ink))
			})
		}
		changeCount := overviewValue(s, func() int {
			if len(o.Changes) == 0 && o.GitChanges != nil {
				return len(o.GitChanges.Recent)
			}
			return len(o.Changes)
		})
		type diff struct{ added, removed int }
		totals := overviewValue(s, func() diff { added, removed := overviewDiffTotals(o); return diff{added, removed} })
		cols := ui.NewMemo(func() kit.ChangeColumns { v := totals(); return kit.MeasureChangeColumns(c, v.added, v.removed) })
		section("changes", "chat_assets_changes", changeCount, nil, func() {
			v := totals()
			cols.Get().Draw(c, v.added, v.removed)
		}, func() {
			recent := overviewList(s, func() []ChangedFile {
				if len(o.Changes) == 0 && o.GitChanges != nil {
					return o.GitChanges.Recent
				}
				return nil
			})
			changes := overviewList(s, func() []OverviewChange { return o.Changes })
			ui.ForStore(func() []OverviewChange {
				if files := recent(); len(files) > 0 {
					rows := make([]OverviewChange, limit("changes", len(files)))
					for i := range rows {
						f := files[i]
						rows[i] = OverviewChange{Path: f.Path, Added: f.Added, Removed: f.Removed}
					}
					return rows
				}
				rows := changes()
				return rows[:limit("changes", len(rows))]
			}, func(ch OverviewChange) string { return ch.Path }, func(change *ui.Store[OverviewChange]) {
				ui.Dynamic(func() {
					filePath := change.Peek().Path
					file := overviewFileName(filePath)
					b := row("change-"+filePath, filePath, func() {
						ui.Image(icons.FileTypeIcon(filePath)).Fit(ui.Contain).Style(style.Width(19), style.Height(17), style.Shrink(0))
						name(file)
						if !popover && file != filePath {
							ui.Show(func() bool { return contentSize.Get().Width > 298 }, func() {
								dir := path.Dir(strings.ReplaceAll(filePath, "\\", "/"))
								ui.Text(dir).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(90), style.Shrink(1), style.MinWidth(0), style.TextColor(p.SecondaryInk()))
							})
						}
						ui.Dynamic(func() {
							v := change.Get()
							cols.Get().Draw(c, v.Added, v.Removed)
						})
					}, func() {
						if o.OpenChange != nil {
							o.OpenChange(change.Peek().Turn, filePath)
						}
					})
					if file != filePath {
						kit.Tooltip(c, b, filePath)
					}
				})
			})
			capped("changes", changeCount, true)
		})
		asset := func(a OverviewAsset, ink style.Color) {
			label := a.Label
			if label == "" {
				label = overviewFileName(a.Name)
			}
			b := row("asset-"+a.ID, a.Name, func() {
				if popover {
					fileIcon(a.Icon, ink)
				} else {
					s.overviewThumbnail(c, o, a, ui.Box().Key("source").Style(style.Width(42), style.Height(27), style.Shrink(0), style.Radius(4)))
				}
				name(label)
				ui.Icon(icons.ChevronRight).Style(style.FontSize(14), style.Shrink(0), style.TextColor(p.MutedForeground))
			}, func() {
				if !popover {
					s.openDetail(o, a, true)
				} else if o.OpenAsset != nil {
					o.OpenAsset(a.ID)
				}
			})
			if !popover {
				b.Style(style.Height(44))
				s.restoreAsset(b, a.ID)
			}
			if label != a.Name {
				kit.Tooltip(c, b, a.Name)
			}
		}
		sourceCount := overviewValue(s, func() int { return len(o.Sources) + len(o.Citations) })
		section("sources", "chat_assets_sources", sourceCount, nil, nil, func() {
			sources := overviewList(s, func() []OverviewAsset { return o.Sources[:limit("sources", len(o.Sources))] })
			ui.For(sources, func(a OverviewAsset) string { return a.ID }, func(a OverviewAsset) {
				ui.Dynamic(func() { asset(a, p.MutedForeground) })
			})
			citations := overviewList(s, func() []conversation.Citation {
				n := limit("sources", len(o.Sources)+len(o.Citations))
				return o.Citations[:max(n-len(o.Sources), 0)]
			})
			type citation struct {
				index int
				item  conversation.Citation
			}
			ui.For(func() []citation {
				items := citations()
				rows := make([]citation, len(items))
				for i, item := range items {
					rows[i] = citation{i, item}
				}
				return rows
			}, func(row citation) int { return row.index }, func(entry citation) {
				ui.Dynamic(func() {
					i, source := entry.index, entry.item
					label := source.Title
					if label == "" {
						label = source.URI
					}
					b := row("source-"+strconv.Itoa(i), label, func() {
						fileIcon(icons.Globe, p.Info)
						name(label)
						if host := siteOf(source.URI); host != "" && host != label {
							ui.Text(host).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.MaxWidth(120), style.TextColor(p.SecondaryInk()))
						}
					}, func() {
						if o.OpenSource != nil {
							o.OpenSource(source.URI)
						}
					})
					kit.Tooltip(c, b, source.URI)
				})
			})
			capped("sources", sourceCount, !popover)
		})
		if popover {
			section("output", "chat_assets_output", outputCount, nil, nil, func() {
				output := overviewList(s, func() []OverviewAsset { return o.Output[:limit("output", len(o.Output))] })
				ui.For(output, func(a OverviewAsset) string { return a.ID }, func(a OverviewAsset) { ui.Dynamic(func() { asset(a, p.Success) }) })
				capped("output", outputCount, false)
			})
		}
		if !popover {
			s.historyEdge(c, o, func() int {
				sections["sources"].Get()
				if n := outputCount(); n == 0 || limit("output", n) < n && s.all["sources"] {
					return sourceCount()
				}
				return -1
			})
		}
		// Only the Host's inventory waits for its read; what the transcript
		// holds shows at once. Further pages follow a list shown whole.
		type readState struct{ loading, failed, more bool }
		inventory := overviewValue(s, func() readState {
			v := readState{loading: o.Loading, failed: o.Failed}
			if o.More && !o.Loading && !o.Failed && (popover || o.Before == 0) && (!popover || !o.empty()) {
				sections["output"].Get()
				sections["sources"].Get()
				v.more = s.all["output"] || s.all["sources"] || len(o.Output) <= outputLimit() && len(o.Sources)+len(o.Citations) <= overviewRows
			}
			return v
		})
		ui.Dynamic(func() {
			v := inventory()
			switch {
			case v.loading:
				ui.Row().Key("loading").Style(style.PaddingX(8)).Children(func() { kit.Loader(c, 14) })
			case v.failed:
				ui.Row().Key("retry").Style(style.Width(style.Fill), style.Gap(8), style.PaddingX(8), style.Align(style.Center)).Children(func() {
					ui.Text(i18n.T(c, "chat_assets_failed")).Style(style.FontSize(kit.RowFont), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
					kit.Secondary(c, i18n.T(c, "chat_retry")).Style(style.Height(28)).OnClick(func() {
						if o.Load != nil {
							o.Load(s.more)
						}
					})
				})
			case v.more:
				more := i18n.T(c, "chat_assets_more")
				ui.Column().Key("paging").Style(style.Width(style.Fill)).Children(func() {
					ghost("more", more, func() {
						ui.Icon(icons.ChevronDown).Style(style.FontSize(15), style.Shrink(0))
						name(more)
					}).OnClick(func() {
						s.more = true
						if o.Load != nil {
							o.Load(true)
						}
					})
				})
			}
		})
	})
}

func overviewFileName(name string) string {
	if name == "" || strings.Contains(name, "://") {
		return name
	}
	return path.Base(strings.ReplaceAll(name, `\`, "/"))
}

// head is the overview's quiet first line: the current turn's mark, state
// and the time at the end; or the overview's title before a turn. It stays
// one line so the sections below keep their place while a turn runs.
func (s *OverviewState) head(c *ui.Context, o *Overview) {
	p := theme.Of(c)
	ui.Column().Key("head").Style(style.Width(style.Fill), style.MinWidth(0), style.PaddingX(6)).Children(func() {
		ui.Row().Key("state").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(24), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Box().Key("mark").Style(style.Size(16), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				switch {
				case !o.Turn:
					ui.Icon(icons.Tasks).Style(style.FontSize(15), style.TextColor(p.MutedForeground))
				case o.Status.Active():
					kit.BusySized(c, 14)
				case o.Status == conversation.Completed:
					ui.Icon(icons.CircleCheck).Style(style.FontSize(15), style.TextColor(p.Success))
				case o.Status == conversation.Failed:
					ui.Icon(icons.CircleX).Style(style.FontSize(15), style.TextColor(p.Danger))
				default:
					ui.Box().Style(style.Size(8), style.Radius(4), style.Background(p.MutedForeground))
				}
			})
			state := i18n.T(c, "chat_assets_title")
			if o.Turn {
				state = i18n.T(c, conversation.StatusKey(o.Status))
			}
			ui.Text(state).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			if o.Turn {
				ui.Text(overviewValue(s, func() string {
					if o.Elapsed > 0 {
						return conversation.Elapsed(o.Elapsed)
					}
					return ""
				})).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true), style.Shrink(0), style.TextColor(p.MutedForeground))
			}
		})
	})
}

// siteOf is a page's host without its www., "" for no web address.
func siteOf(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// Mount a fresh marker for each cursor so visibility is measured after
// layout of the appended rows. An old in-view result must not drain history.
func (s *OverviewState) historyEdge(c *ui.Context, o *Overview, rows func() int) {
	type page struct {
		before uint64
		count  int
	}
	current := overviewValue(s, func() page {
		if o.More && !o.Loading && !o.Failed && o.Load != nil && o.Before != 0 {
			if n := rows(); n >= 0 {
				return page{o.Before, n}
			}
		}
		return page{}
	})
	lastCount := -1
	ui.Dynamic(func() {
		next := current()
		if next.before == 0 {
			return
		}
		sent := false
		load := func() {
			if !sent && current() == next {
				sent, s.more, lastCount = true, true, next.count
				o.Load(true)
			}
		}
		// A page may contain only duplicates or files of a different kind.
		// Keep earlier pages reachable without scanning an entire sparse
		// history just because the viewport has not filled.
		if next.count <= lastCount {
			kit.Secondary(c, i18n.T(c, "chat_assets_more")).OnClick(load)
			return
		}
		marker := ui.Box().Key("history-edge").Style(style.Width(style.Fill), style.Height(1), style.Shrink(0))
		near := marker.InView(ui.InViewOptions{Margin: style.Edges{Bottom: 160}})
		ui.Effect(func() {
			if near.Get() {
				load()
			}
		})
	})
}
