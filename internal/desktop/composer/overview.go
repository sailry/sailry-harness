package composer

import (
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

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

	// Opened tells the owner the overview shows or no longer does: it reads
	// the first page when what it holds is behind, and drops a read under
	// way.
	Opened func(open bool)
	// Load reads the next page (more) or the page that failed.
	Load       func(more bool)
	OpenChild  func(id string)
	OpenAsset  func(id string)
	OpenSource func(uri string)
	// OpenChange reviews a changed file in the turn that changed it last.
	OpenChange func(turn, path string)

	// Custom module overview overrides (e.g. Bot/Group contact cards).
	Title      string
	Icon       *ui.SVG
	Badge      int
	Attention  bool
	CustomBody func(c *ui.Context, close func())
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
	Icon            *ui.SVG
}

// OverviewState is the overview's own state, as a popover or a column.
type OverviewState struct {
	open, was bool
	more      bool // the read that failed was for a further page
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

// OverviewButton keeps activity accessible on hosts without a details panel.
func OverviewButton(c *ui.Context, s *OverviewState, o *Overview, size float32) {
	s.Docked = false
	if !OverviewCardShown(o) {
		s.open = false
	}
	s.sync(o)
	overviewButton(c, s, o, size, s.open, func() { s.open = !s.open })
}

// OverviewPanelButton shares the overview badge and change totals with the
// compact trigger. The panel owns selection and controls its own visibility.
func OverviewPanelButton(c *ui.Context, s *OverviewState, o *Overview, size float32, shown bool, toggle func()) {
	s.Docked = true
	if s.open {
		s.open = false
		s.sync(o)
	}
	overviewButton(c, s, o, size, shown, toggle)
}

func overviewButton(c *ui.Context, s *OverviewState, o *Overview, size float32, shown bool, toggle func()) {
	available := OverviewCardShown(o)
	title := o.Title
	if title == "" {
		title = i18n.T(c, "chat_assets_title")
	}
	icon := o.Icon
	if icon == nil {
		icon = icons.Tasks
	}
	var trigger ui.Element
	// Header counts belong to the worktree. Session checkpoints only
	// describe the changes section inside the overview.
	var added, removed int
	if git := o.GitChanges; git != nil {
		added, removed = git.Added, git.Removed
	}
	hasDiff := added > 0 || removed > 0
	if o.Badge > 0 || hasDiff {
		p := theme.Of(c)
		bg := ui.Color{}
		fg := p.MutedForeground
		if shown {
			bg = p.SelectionAccent()
			fg = p.Foreground
		}
		btn := ui.ButtonBase(c.Key("overview")).Height(size).PaddingX(8).Gap(6).Radius(8).
			AlignItems(ui.Center).Cursor(ui.CursorPointer).Background(bg).TextColor(fg).
			Label(title).Tooltip(title).Disabled(!available).OnClick(toggle)
		if hasDiff {
			btn.Description(fmt.Sprintf("+%d -%d", added, removed))
		}
		if !shown && btn.Hovered() {
			btn.Background(p.Hover)
		}
		btn.Children(func() {
			ui.Icon(c, icon).FontSize(14).Shrink(0)
			if o.Badge > 0 {
				if o.Attention {
					kit.Badge(c.Key("count"), strconv.Itoa(o.Badge), kit.Caution)
				} else {
					kit.Tag(c.Key("count"), strconv.Itoa(o.Badge)).Shrink(0)
				}
			}
			if hasDiff {
				ui.Row(c.Key("diff")).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Textf(c, "+%d", added).FontSize(kit.BadgeFont).FontFeatures("tnum").SingleLine().TextColor(p.Success)
					ui.Textf(c, "-%d", removed).FontSize(kit.BadgeFont).FontFeatures("tnum").SingleLine().TextColor(p.Danger)
				})
			}
		})
		trigger = btn
	} else {
		trigger = kit.IconButton(c.Key("overview"), icon, title, size, shown).Disabled(!available).OnClick(toggle)
		if (o.Active || o.Attention) && !shown {
			p := theme.Of(c)
			dot := p.Primary
			if o.Attention {
				dot = p.Warning
			}
			trigger.Children(func() {
				ui.Box(c.Key("running")).Absolute().Top(size/2-9).Right(size/2-9).Size(6, 6).Radius(3).Background(dot).PassThrough()
			})
		}
	}
	if s.Docked {
		return
	}
	trigger.HasPopup(ui.PopupDialog)
	_, height := c.Size()
	maxH := max(height-128, 120)
	panel := kit.Popover(c, trigger, &s.open, func() {
		if o.CustomBody != nil {
			ui.Column(c.Key("overview-custom")).FillWidth().MaxHeight(maxH).Clip().Children(func() {
				o.CustomBody(c, func() { s.open = false })
			})
			return
		}
		ui.Scroll(c.Key("overview-body")).MaxHeight(maxH).Children(func() { s.body(c, o, true) })
	})
	if panel != (ui.Element{}) {
		pad := float32(12)
		if o.CustomBody != nil {
			pad = 0
		}
		overviewShadow(c, panel.AttachTo(trigger, ui.AnchorBottomEnd, ui.AnchorTopEnd).Padding(pad).Width(OverviewWidth).Label(title))
	}
}

func overviewShadow(c *ui.Context, el ui.Element) ui.Element {
	if theme.Of(c).Dark {
		return el.NoShadow().Shadow(0, 4, 12, 0, theme.Of(c).Tokens.BgMask.Alpha(0.22))
	}
	return el.NoShadow().Shadow(0, 3, 10, 0, theme.Of(c).Tokens.BgMask.Alpha(0.07))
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
	title := o.Title
	if title == "" {
		title = i18n.T(c, "chat_assets_title")
	}
	ui.Column(c.Key("overview-panel")).Fill().MinHeight(0).MinWidth(0).Clip().
		Role(ui.RoleComplementary).Label(title).Children(func() {
		if o.CustomBody != nil {
			o.CustomBody(c, func() {})
			return
		}
		kit.InspectorScroll(c.Key("overview-body")).
			Children(func() { s.body(c, o, false) })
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
	gap, height := kit.InspectorGap, float32(36)
	if popover {
		gap, height = 8, 30
	}
	ui.Column(c.Key("overview")).FillWidth().MinWidth(0).Gap(gap).Children(func() {
		if popover {
			s.head(c, o)
		} else if o.sessionName != "" {
			o.sessionInfo(c)
		}
		if !popover {
			kit.InspectorDivider(c, "usage")
			if o.Usage != nil && o.Usage.Tokens != nil {
				ui.Column(c.Key("usage")).FillWidth().PaddingX(6).Children(func() {
					conversation.ContextOverview(c, o.Usage)
				})
			} else {
				kit.InspectorHeading(c).Children(func() {
					ui.Text(c, i18n.T(c, "chat_assets_usage")).FontSize(kit.RowFont).TextColor(p.Foreground).MinWidth(0).Shrink(1)
					ui.Text(c, i18n.T(c, "meter_state_unknown")).FontSize(kit.RowFont).TextColor(p.SecondaryInk()).Shrink(0)
				})
			}
		}
		if popover && o.empty() {
			ui.Text(c.Key("empty"), i18n.T(c, "chat_assets_waiting")).PaddingX(6).
				FontSize(kit.RowFont).TextColor(p.MutedForeground)
			return
		}
		section := func(key, label string, trailing func(), rows func()) {
			kit.InspectorDivider(c, key)
			open := !s.folded[key]
			kit.InspectorRows(c, key).Children(func() {
				kit.InspectorHeading(c).Children(func() {
					title := i18n.T(c, label)
					toggle := ui.ButtonBase(c.Key("title")).Label(title).Expanded(open).FillHeight().Shrink(1).MinWidth(0).Gap(4).
						Justify(ui.Start).Cursor(ui.CursorPointer).TextColor(p.Foreground)
					hovered := toggle.Hovered()
					toggle.Children(func() {
						ui.Text(c, title).FontSize(kit.RowFont).SingleLine().Shrink(1).MinWidth(0)
						chevron := icons.ChevronRight
						if open {
							chevron = icons.ChevronDown
						}
						arrow := ui.Icon(c, chevron).FontSize(14).Shrink(0)
						if !hovered {
							arrow.Opacity(0)
						}
					}).OnClick(func() {
						if s.folded == nil {
							s.folded = map[string]bool{}
						}
						s.folded[key] = !s.folded[key]
					})
					if trailing != nil {
						trailing()
					}
				})
				if open {
					ui.Column(c.Key("rows")).FillWidth().MinWidth(0).Children(rows)
				}
			})
		}
		// Keep docked sections in place even before the session has activity.
		// The compact popover only lists populated sections.
		placeholder := func(key, heading, empty string, icon *ui.SVG) {
			if popover {
				return
			}
			section(key, heading, nil, func() {
				ui.Row(c.Key("empty")).FillWidth().MinWidth(0).MinHeight(32).PaddingX(6).Gap(8).AlignItems(ui.Center).TextColor(p.SecondaryInk()).Children(func() {
					ui.Icon(c, icon).FontSize(kit.IconFont).Shrink(0)
					ui.Text(c, i18n.T(c, empty)).FontSize(kit.RowFont).Shrink(1).MinWidth(0)
				})
			})
		}
		ghost := func(key, name string, content func()) ui.Element {
			return kit.Ghost(c.Key(key), name, false).FillWidth().MinWidth(0).Height(height).PaddingX(6).Gap(9).Justify(ui.Start).
				Children(content)
		}
		// A row opens what it names, closing the popover; expand lists a
		// section whole and keeps it open.
		row := func(key, name string, content func(), click func()) ui.Element {
			return ghost(key, name, content).OnClick(func() {
				if popover {
					s.open = false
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
			})
		}
		name := func(text string) ui.Element {
			return ui.Text(c, text).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
		}
		// capped lists a section's first rows, then a row showing it whole.
		// A foldable section shown whole ends in a row folding it back, so a
		// long list scrolled to its end need not be scrolled back up; the row
		// showing it whole then takes the focus and comes into view.
		capped := func(key string, n int, foldable bool, item func(i int)) {
			shown := n
			if n > overviewRows && !s.all[key] {
				shown = overviewRows
			}
			for i := range shown {
				item(i)
			}
			refolded := s.refolded == key
			if refolded {
				s.refolded = ""
			}
			switch {
			case shown < n:
				label, count := i18n.T(c, "chat_assets_all"), strconv.Itoa(n)
				b := expand("all-"+key, label+" "+count, key, func() {
					ui.Icon(c, icons.ChevronDown).FontSize(15).Shrink(0)
					ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Shrink(1).MinWidth(0)
					kit.Tag(c.Key("count"), count).Shrink(0)
				}).TextColor(p.MutedForeground)
				if refolded {
					b.AutoFocus().ScrollIntoView()
				}
			case foldable && n > overviewRows:
				fold := i18n.T(c, "chat_assets_fold")
				ghost("fold-"+key, fold, func() {
					ui.Icon(c, icons.ChevronUp).FontSize(15).Shrink(0)
					name(fold)
				}).TextColor(p.MutedForeground).OnClick(func() {
					delete(s.all, key)
					s.refolded = key
				})
			}
		}
		tally := func(text string) func() {
			return func() {
				kit.Tag(c.Key("count"), text).FontFeatures("tnum").Shrink(0)
			}
		}
		if n := len(o.Steps); n > 0 {
			done := 0
			for _, st := range o.Steps {
				if st.State == conversation.StepCompleted || st.State == conversation.StepSkipped {
					done++
				}
			}
			section("progress", "chat_assets_progress", tally(fmt.Sprintf("%d/%d", done, n)), func() {
				// The steps' marks stand under the heading's text, as the
				// other sections' rows do; the tally tells how far it is.
				ui.Column(c.Key("steps")).FillWidth().MinWidth(0).PaddingX(6).Children(func() {
					conversation.QuietSteps(c, o.Steps, o.Active)
				})
			})
		} else {
			placeholder("progress", "chat_assets_progress", "chat_assets_no_progress", icons.ListChecks)
		}
		if n := len(o.Children); n > 0 {
			section("activity", "chat_assets_activity", nil, func() {
				// One line of their avatars and how many finished, which
				// opens the list.
				if !s.all["activity"] {
					done, running := 0, false
					for _, k := range o.Children {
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
						ui.Box(c.Key("avatars")).Size(float32(18+12*(shown-1)), 18).Shrink(0).Children(func() {
							for i := range shown {
								k := o.Children[i]
								ui.Box(c.Key(k.ID)).Absolute().Left(float32(12 * i)).Top(0).Children(func() {
									kit.ChildAvatarState(c, k.ID, k.Avatar, 18, k.Running)
								})
							}
						})
						kit.Tag(c.Key("count"), fmt.Sprintf("%d/%d", done, n)).FontFeatures("tnum").Shrink(0)
						if running {
							kit.BusySized(c, 12)
						}
					})
					return
				}
				for _, k := range o.Children {
					label := k.Name
					if label == "" {
						label = i18n.T(c, "chat_child")
					}
					b := row("child-"+k.ID, label, func() {
						kit.ChildAvatarState(c, k.ID, k.Avatar, 16, k.Running)
						name(label)
						if k.Completed {
							ui.Icon(c, icons.Check).FontSize(16).Shrink(0).TextColor(p.Success)
						}
					}, func() { o.OpenChild(k.ID) })
					if k.Status != "" {
						kit.Tooltip(c, b, i18n.T(c, k.Status))
					}
				}
			})
		} else {
			placeholder("activity", "chat_assets_activity", "chat_assets_no_activity", icons.Users)
		}
		fileIcon := func(icon *ui.SVG, ink ui.Color) {
			if icon == nil {
				icon = icons.File
			}
			ui.Box(c).Size(22, 22).Shrink(0).Radius(p.Radius).Center().Background(ink.Alpha(0.13)).Children(func() {
				ui.Icon(c, icon).FontSize(14).TextColor(ink)
			})
		}
		changes := o.Changes
		if len(changes) > 0 || o.GitChanges != nil && len(o.GitChanges.Recent) > 0 {
			added, removed := overviewDiffTotals(o)
			n := len(changes)
			if n == 0 {
				n = len(o.GitChanges.Recent)
			}
			cols := kit.MeasureChangeColumns(c, added, removed)
			section("changes", "chat_assets_changes", func() { cols.Draw(c, added, removed) }, func() {
				capped("changes", n, true, func(i int) {
					var ch OverviewChange
					if len(changes) > 0 {
						ch = changes[i]
					} else {
						f := o.GitChanges.Recent[i]
						ch = OverviewChange{Path: f.Path, Added: f.Added, Removed: f.Removed}
					}
					file := overviewFileName(ch.Path)
					b := row("change-"+ch.Path, ch.Path, func() {
						fileIcon(icons.File, p.Primary)
						name(file)
						cols.Draw(c, ch.Added, ch.Removed)
					}, func() {
						if o.OpenChange != nil {
							o.OpenChange(ch.Turn, ch.Path)
						}
					})
					if file != ch.Path {
						kit.Tooltip(c, b, ch.Path)
					}
				})
			})
		} else {
			placeholder("changes", "chat_assets_changes", "git_no_changes", icons.GitBranch)
		}
		asset := func(a OverviewAsset, ink ui.Color) {
			label := a.Label
			if label == "" {
				label = overviewFileName(a.Name)
			}
			b := row("asset-"+a.ID, a.Name, func() {
				fileIcon(a.Icon, ink)
				name(label)
				ui.Icon(c, icons.ChevronRight).FontSize(14).Shrink(0).TextColor(p.MutedForeground)
			}, func() { o.OpenAsset(a.ID) })
			if label != a.Name {
				kit.Tooltip(c, b, a.Name)
			}
		}
		// An unread page can still contain the first source or output.
		inventoryComplete := !o.Loading && !o.Failed && !o.More
		if n := len(o.Sources) + len(o.Citations); n > 0 {
			section("sources", "chat_assets_sources", nil, func() {
				capped("sources", n, false, func(i int) {
					if i < len(o.Sources) {
						asset(o.Sources[i], p.MutedForeground)
						return
					}
					i -= len(o.Sources)
					source := o.Citations[i]
					label := source.Title
					if label == "" {
						label = source.URI
					}
					b := row("source-"+strconv.Itoa(i), label, func() {
						fileIcon(icons.Globe, p.Info)
						name(label)
						if host := siteOf(source.URI); host != "" && host != label {
							ui.Text(c, host).FontSize(kit.RowFont).SingleLine().Shrink(1).MinWidth(0).MaxWidth(120).TextColor(p.MutedForeground)
						}
					}, func() { o.OpenSource(source.URI) })
					kit.Tooltip(c, b, source.URI)
				})
			})
		} else if inventoryComplete {
			placeholder("sources", "chat_assets_sources", "chat_assets_no_sources", icons.Globe)
		}
		if len(o.Output) > 0 {
			section("output", "chat_assets_output", nil, func() {
				capped("output", len(o.Output), false, func(i int) { asset(o.Output[i], p.Success) })
			})
		} else if inventoryComplete {
			placeholder("output", "chat_assets_output", "chat_assets_no_output", icons.Package)
		}
		// Only the Host's inventory waits for its read; what the transcript
		// holds shows at once.
		// The Host's further pages follow a list shown whole.
		switch {
		case o.Loading:
			ui.Row(c.Key("loading")).PaddingX(8).Children(func() { kit.Loader(c, 14) })
		case o.Failed:
			ui.Row(c.Key("retry")).FillWidth().Gap(8).PaddingX(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T(c, "chat_assets_failed")).FontSize(kit.RowFont).Grow(1).Shrink(1).MinWidth(0).TextColor(p.MutedForeground)
				kit.Secondary(c, i18n.T(c, "chat_retry")).Height(28).OnClick(func() { o.Load(s.more) })
			})
		case o.More && s.all["output"] || o.More && s.all["sources"] || o.More && len(o.Output)+len(o.Sources) <= overviewRows:
			more := i18n.T(c, "chat_assets_more")
			ghost("more", more, func() {
				ui.Icon(c, icons.ChevronDown).FontSize(15).Shrink(0)
				name(more)
			}).TextColor(p.MutedForeground).OnClick(func() {
				s.more = true
				o.Load(true)
			})
		}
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
	ui.Column(c.Key("head")).FillWidth().MinWidth(0).PaddingX(6).Children(func() {
		ui.Row(c.Key("state")).FillWidth().MinWidth(0).Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("mark")).Size(16, 16).Shrink(0).Center().Children(func() {
				switch {
				case !o.Turn:
					ui.Icon(c, icons.Tasks).FontSize(15).TextColor(p.MutedForeground)
				case o.Status.Active():
					kit.BusySized(c, 14)
				case o.Status == conversation.Completed:
					ui.Icon(c, icons.CircleCheck).FontSize(15).TextColor(p.Success)
				case o.Status == conversation.Failed:
					ui.Icon(c, icons.CircleX).FontSize(15).TextColor(p.Danger)
				default:
					ui.Box(c).Size(8, 8).Radius(4).Background(p.MutedForeground)
				}
			})
			state := i18n.T(c, "chat_assets_title")
			if o.Turn {
				state = i18n.T(c, conversation.StatusKey(o.Status))
			}
			ui.Text(c, state).FontSize(kit.RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if o.Turn && o.Elapsed > 0 {
				ui.Text(c, conversation.Elapsed(o.Elapsed)).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().Shrink(0).
					TextColor(p.MutedForeground)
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
