package settings

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The model library (settings/model_library*): a model page's Available
// tab, with the hub and the query beside the tabs over the page's
// recommended models and the hub's models of the page's kind, each with its
// size and status, its download's progress, its details and its removal.
// The hub's next page loads as the page scrolls to its end.

var libraryHubs = []string{"model_library_huggingface", "model_library_modelscope"}

var libraryHubLabels = []string{"Hugging Face", "ModelScope"}

func libraryHubLabel(source string) string {
	if source == "model_library_modelscope" {
		return "ModelScope"
	}
	return "Hugging Face"
}

// searchDelay is how long the query rests before the hub searches it;
// Enter searches at once.
const searchDelay = 400 * time.Millisecond

// library is the hub, the query as typed and as searched, and the model whose
// details or removal show. It is open while a page's Available tab shows
// (Page clears it each frame), for that page's kind, and counts the
// searches run (LibraryRequest).
type library struct {
	open            bool
	hub             int
	hubManual       bool
	query, searched string
	typed           time.Time // when the query last changed
	end             ScrollEnd
	info, removing  string
	kind            string
	serial          uint64
	// prefixes are an embedding model's prefixes as the details edit them,
	// taken from the model each time it resolves another definition
	// (prefixed).
	prefixes [2]string
	prefixed string
}

func (m *Model) libraryModel(id string) *preview.LibraryModel {
	for i := range m.Library {
		if m.Library[i].ID == id {
			return &m.Library[i]
		}
	}
	return nil
}

// showLibrary opens the library for a page's kind as its Available tab
// shows. Another kind starts empty on the kind's hub (ModelScope for OCR)
// with its first page on the way; the preview keeps its models.
func (m *Model) showLibrary(kind, query string) {
	e := &m.library
	if e.kind != kind {
		*e = library{kind: kind, hub: m.DefaultHub, query: query, searched: strings.TrimSpace(query)}
		m.LibraryLoad = preview.Fetch{}
		if m.Live {
			m.Library, m.LibraryLoad = nil, preview.Fetch{Loading: true}
			m.LibraryMore, m.LibraryFailed = false, false
		}
	} else if !e.hubManual && m.DefaultHubReady && e.hub != m.DefaultHub {
		e.hub = m.DefaultHub
		if !m.Live {
			m.LibraryLoad.Start()
		}
	}
	e.open = true
}

// searchLibrary searches the hub for the query as typed.
func (m *Model) searchLibrary(query string) {
	e := &m.library
	e.searched = strings.TrimSpace(query)
	e.serial++
	if !m.Live {
		m.LibraryLoad.Start()
	}
}

// libraryBar is a model page's Installed and Available tabs; Available
// adds the hub and the query at the end of the row, which filters the recommended models at once
// and searches the hub once it rests or on Enter.
func libraryBar(c *ui.Context, m *Model, kind, title string, tab *int, query *string) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	e := &m.library
	if *tab == 1 {
		m.showLibrary(kind, *query)
		ui.OnCleanup(func() { e.open = false })
	}
	ui.Row().Style(style.Gap(12)).Children(func() {
		kit.Segmented(c, "tabs", bind(tab, m.Refresh), []string{t("knowledge_installed"), t("local_models_available")}, kit.SegmentedProps{}).Label(title)
		if *tab != 1 {
			return
		}
		ui.Spacer()
		Pick(c, "hub", t("model_library_source"), &e.hub, libraryHubLabels, false).Style(style.Width(160)).OnChange(func() {
			defer m.Refresh()
			e.hubManual = true
			if !m.Live {
				m.LibraryLoad.Start()
			}
		})
		value := ui.NewSignal(*query)
		var cancel func()
		submit := func() {
			if cancel != nil {
				cancel()
				cancel = nil
			}
			m.searchLibrary(*query)
			m.Refresh()
		}
		ui.OnCleanup(func() {
			if cancel != nil {
				cancel()
			}
		})
		ui.SearchField(value).OnChange(func() {
			*query = value.Peek()
			if cancel != nil {
				cancel()
			}
			cancel = c.After(searchDelay, submit)
			m.Refresh()
		}).OnSubmit(submit).Key("search").Label(t("model_library_query")).Placeholder(t("model_library_query")).Style(style.Width(260))
	})
}

type hubRow struct {
	ID, Name string
	Status   preview.ModelStatus
	Percent  float64
}

// A page transition changes the result shell, a download changes one row.
// Actions use the model ID so replacing the catalog cannot leave stale targets.
func hubModels(c *ui.Context, m *Model, tab *int, excluded func() map[string]bool) {
	ui.Show(func() bool { m.observe(); return *tab == 1 }, func() {
		type frame struct {
			first, loading, more, failed, hideEmpty bool
		}
		type results struct {
			frame       frame
			rows        []hubRow
			previewTick uint64
		}
		list := ui.NewMemoFunc(func() results {
			rev := m.observe()
			repos := excluded()
			e, load := &m.library, &m.LibraryLoad
			var v results
			if !m.Live {
				if !load.Loaded && !load.Loading {
					load.Start()
				}
				if load.Advance(c.Now()) {
					v.previewTick = rev + 1
				}
			}
			q := strings.ToLower(e.searched)
			v.frame.first = load.Loading && !load.Loaded
			v.frame.loading = load.Loading
			v.frame.more = m.Live && m.LibraryMore
			v.frame.failed = m.Live && m.LibraryFailed
			v.frame.hideEmpty = len(repos) > 0 && q == "" && !v.frame.failed
			for i := range m.Library {
				x := &m.Library[i]
				if repos[x.Repo] {
					continue
				}
				if m.Live || x.Kind == e.kind && x.Source == libraryHubs[e.hub] && (q == "" || strings.Contains(strings.ToLower(x.Name+" "+x.Repo), q)) {
					v.rows = append(v.rows, hubRow{x.ID, x.Name, x.Status, x.Percent})
				}
			}
			return v
		}, func(a, b results) bool {
			return a.previewTick == b.previewTick && a.frame == b.frame && slices.Equal(a.rows, b.rows)
		})
		if !m.Live {
			ui.Dynamic(func() {
				if list.Get().previewTick != 0 {
					ui.OnCleanup(c.After(preview.Tick, m.Refresh))
				}
			})
		}
		rows := func() []hubRow { return list.Get().rows }
		state := ui.NewMemo(func() frame { return list.Get().frame })
		count := ui.NewMemo(func() int { return len(rows()) })
		empty := ui.NewMemo(func() bool { return count.Get() == 0 })
		presentation := ui.NewMemo(func() frame {
			v := state.Get()
			if !empty.Get() {
				v.hideEmpty, v.failed = false, false
			}
			v.loading, v.more = false, false
			return v
		})
		ui.Dynamic(func() {
			v := presentation.Get()
			t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
			kit.Group(c, "hub", "", "", nil, func() {
				if v.first {
					librarySkeleton(c)
					return
				}
				if empty.Get() {
					if v.hideEmpty {
						return
					}
					props := kit.ResultProps{Icon: icons.Search, Title: t("model_library_no_results"), Card: true}
					if v.failed {
						// The failure was the toast; the search runs again from here.
						props.Extra = func() {
							kit.Secondary(c, t("settings_retry")).Key("retry").OnClick(func() { m.searchLibrary(m.library.searched); m.Refresh() })
						}
					}
					kit.Result(c, props)
					return
				}
				ui.Column().Key("found").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
					libraryRows(c, m, rows)
					ui.Dynamic(func() {
						v := state.Get()
						if v.loading && v.more {
							// The next page loads under the rows.
							ui.Row().Key("more").Style(style.Justify(style.Center), style.PaddingY(4)).Busy(true).Children(func() { kit.Loader(c, 16) })
						} else if v.loading {
							// A later search keeps the rows under a spinner.
							ui.Box().Key("library-loading").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Busy(true).Children(func() { kit.Loader(c, 20) })
						}
					})
				})
				moreLibrary(c, m, func() int { state.Get(); return count.Get() })
			})
		})
	})
}

// moreLibrary reads the hub's next page once the page is scrolled near its
// end, or does not fill its height, as the frame laid it out with the rows
// shown: a page whose rows just arrived waits for the next layout.
func moreLibrary(c *ui.Context, m *Model, rows func() int) {
	ui.Effect(func() {
		nearEnd := m.library.end.Reached(c, &m.pageScroll, rows())
		if !nearEnd || !m.Live || !m.LibraryMore || m.LibraryLoad.Loading {
			return
		}
		if m.ModelActions != nil && m.ModelActions.LibraryMore != nil {
			m.ModelActions.LibraryMore()
		}
	})
}

// ScrollEnd checks the scroll extent after MyGo has laid out newly added rows.
// A short page can load its next page without a scroll gesture.
type ScrollEnd struct {
	rows    int
	ready   bool
	laidOut *ui.Signal[bool]
}

func (end *ScrollEnd) Reached(c *ui.Context, scroll *ui.ScrollState, rows int) bool {
	if !end.ready || rows != end.rows {
		*end = ScrollEnd{rows: rows, ready: true, laidOut: ui.NewSignal(false)}
		laidOut := end.laidOut
		c.After(time.Millisecond, func() { laidOut.Set(true) })
	}
	const preloadDistance = 320
	return end.laidOut.Get() && scroll.MaxY()-scroll.Y() <= preloadDistance
}

// libraryRows are the hub's models, with the recommended rows' details
// entry.
func libraryRows(c *ui.Context, m *Model, shown func() []hubRow) {
	e := &m.library
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	p := theme.Of(c)
	kit.Card(c, func() {
		ui.For(shown, func(x hubRow) string { return x.ID }, func(x hubRow) {
			ui.Dynamic(func() {
				kit.Entry(c, x.ID, func() {
					ui.Text(x.Name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"))
				}, func() {
					switch x.Status {
					case preview.ModelDownloading:
						ui.Row().Style(style.Gap(8)).Children(func() {
							ui.ProgressBar(x.Percent/100).Style(style.Width(80), style.Height(4))
							ui.Text(t("knowledge_downloading")).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
						})
					case preview.ModelInstalled:
						kit.Badge(c, t("knowledge_installed"), kit.Positive)
					}
				}, func() {
					kit.Action(c, icons.Info, t("knowledge_model_details"), false).Key("info").OnClick(func() {
						defer m.Refresh()
						e.info, e.prefixed = x.ID, ""
						if m.Live && m.ModelActions != nil {
							m.ModelActions.LibraryDetails(x.ID)
						}
					})
					switch x.Status {
					case preview.ModelMissing:
						kit.Action(c, icons.Download, t("knowledge_install"), false).Key("install").OnClick(func() {
							m.RunModelAction(c, func(a *ModelActions) { a.LibraryInstall(x.ID, nil) })
						})
					case preview.ModelDownloading:
						kit.Action(c, icons.CircleX, t("settings_cancel"), false).Key("cancel").OnClick(func() {
							m.RunModelAction(c, func(a *ModelActions) { a.LibraryCancel(x.ID) })
						})
					default:
						kit.Action(c, icons.Trash, t("knowledge_delete"), false).Key("delete").OnClick(func() { e.removing = x.ID; m.Refresh() })
					}
				})
			})
		})
	})
}

// librarySkeleton holds the results' place before the first page: three
// single-line rows over a badge.
func librarySkeleton(c *ui.Context) {
	kit.Card(c, func() {
		for _, w := range []float32{180, 140, 210} {
			ui.Row().Key(w).Style(style.Width(style.Fill), style.PaddingY(12), style.Gap(12), style.Align(style.Center)).Children(func() {
				kit.Skeleton(c, kit.SkeletonProps{Width: w, Height: 16, Radius: 2})
				ui.Spacer()
				kit.Skeleton(c, kit.SkeletonProps{Width: 48, Height: 24, Secondary: true})
			})
		}
	}).Busy(true)
}

// libraryDialogs are a model's details and its removal. The details show
// the model's source, the version to install, its license and size and an
// embedding model's prefixes, over Install for the version shown.
func libraryDialogs(c *ui.Context, m *Model) {
	// A library refresh may replace the backing slice or change download
	// progress. Neither should discard the selected version or text inputs.
	type dialogs struct {
		info, removing *preview.LibraryModel
	}
	state := ui.NewMemoFunc(func() dialogs {
		m.observe()
		e := &m.library
		if !e.open {
			e.info, e.removing = "", ""
			return dialogs{}
		}
		var next dialogs
		if e.info != "" {
			if x := m.libraryModel(e.info); x != nil {
				info := *x
				info.Percent = 0
				info.Versions = slices.Clone(x.Versions)
				next.info = &info
			}
		}
		if e.removing != "" {
			if x := m.libraryModel(e.removing); x != nil {
				next.removing = &preview.LibraryModel{ID: x.ID, Name: x.Name, Kind: x.Kind}
			}
		}
		return next
	}, func(a, b dialogs) bool { return a == b || reflect.DeepEqual(a, b) })
	ui.Dynamic(func() {
		d := state.Get()
		libraryDialogBody(c, m, d.info, d.removing)
	})
}
func libraryDialogBody(c *ui.Context, m *Model, info, removing *preview.LibraryModel) {
	e := &m.library
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	if x := info; x != nil {
		open := true
		embedding := x.Kind == ModelsEmbedding
		// The prefixes follow the definition shown until the user types.
		if shown := x.ID + "\x00" + fmt.Sprint(x.Version, x.Resolved); e.prefixed != shown {
			e.prefixed, e.prefixes = shown, [2]string{x.QueryPrefix, x.DocumentPrefix}
		}
		resolved := !m.Live || x.Resolved
		current := !m.Live || x.Current
		kit.Dialog(c, bind(&open, func() { e.info = ""; m.Refresh() }), func(panel ui.Element) {
			panel.Key("model-library-details").Style(style.Width(func() float32 { return DialogWidth(c, 480) })).Label(x.Name)
			kit.DialogHeader(c, x.Name)
			rows := [][2]string{{t("model_library_source"), libraryHubLabel(x.Source) + " / " + x.Repo}}
			for _, row := range [][2]string{{t("settings_license"), x.License}, {t("knowledge_model_size"), x.Size}} {
				// A live model's size and license show once the hub resolved it.
				if !m.Live || row[1] != "" {
					rows = append(rows, row)
				}
			}
			facts(c, rows)
			if len(x.Versions) > 0 {
				version := x.Version
				title := t("model_library_version")
				kit.Field(c, "version", title, "", func() {
					Pick(c, "select", title, &version, x.Versions, false).Style(style.Width(style.Fill), style.MinWidth(0)).OnChange(func() {
						if m.ModelActions != nil && m.ModelActions.LibraryVersion != nil {
							m.ModelActions.LibraryVersion(x.ID, version)
						}
					})
				})
			}
			if embedding {
				for i, key := range []string{"model_library_query_prefix", "model_library_document_prefix"} {
					kit.Field(c, key, t(key), "", func() {
						textInput(&e.prefixes[i]).Key("input").Label(t(key)).Style(style.Width(style.Fill))
					})
				}
			}
			kit.DialogFooter(c, func() {
				kit.Secondary(c, t("settings_cancel")).Key("cancel").OnClick(func() { e.info = ""; m.Refresh() })
				label, installed := t("knowledge_install"), current && x.Status == preview.ModelInstalled
				if installed {
					label = t("knowledge_installed")
				}
				busy := current && x.Status == preview.ModelDownloading
				kit.PrimaryBusy(c, label, !resolved || installed, busy).Key("install").OnClick(func() {
					m.RunModelAction(c, func(a *ModelActions) {
						a.LibraryInstall(x.ID, &LibraryChoice{QueryPrefix: e.prefixes[0], DocumentPrefix: e.prefixes[1]})
					})
				})
			})
		})
	}
	if x := removing; x != nil {
		open := true
		title, consequence := t("knowledge_delete"), t("knowledge_delete_model_effect", "name", x.Name)
		if m.Live && x.Kind != ModelsEmbedding {
			// Only an embedding model's removal changes collections; the
			// others name the model, as the reference's prompt does.
			title, consequence = t("knowledge_delete"), x.Name
		}
		Confirm(c, "library-delete", &open, title, consequence, t("knowledge_delete"), func(yes bool) {
			defer m.Refresh()
			e.removing = ""
			if !yes {
				return
			}
			if m.Live {
				// The host deletes the files; its outcome is the toast.
				if m.ModelActions != nil {
					m.ModelActions.LibraryDelete(x.ID)
				}
			} else {
				if current := m.libraryModel(x.ID); current != nil {
					current.Status = preview.ModelMissing
				}
				kit.Toast(c, kit.Done, t("knowledge_deleted"))
			}
		})
	}
}

// modelText is a model row's title and the tags of what the title does
// not say. A model named by its repository shows the model's part over the
// owner rather than the repository twice; the known facts (size, license)
// follow.
func modelText(name, repo string, facts ...string) (string, []string) {
	detail := repo
	if name == "" || name == repo {
		name, detail = repo, ""
		if owner, model, ok := strings.Cut(repo, "/"); ok && owner != "" && model != "" {
			name, detail = model, owner
		}
	}
	parts := make([]string, 0, len(facts)+1)
	for _, part := range append([]string{detail}, facts...) {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return name, parts
}
