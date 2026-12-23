package conversation

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Resolve in the key, not the builder: a thumbnail can finish while its
// enclosing row stays mounted. The row still renders its fallback offscreen.
func visibleImage(host ui.Element, resolve func() ui.ImageSource, render func(ui.ImageSource)) {
	visible := host.InView(ui.InViewOptions{})
	ui.DynamicOn(func() ui.ImageSource {
		if !visible.Get() {
			return nil
		}
		return resolve()
	}, func(source ui.ImageSource) {
		ui.Dynamic(func() { render(source) })
	})
}

// fileCard is a 2xl-rounded group box, a 40 DIP icon tile, the name over its
// kind, Open and the More menu: Preview, then Show in the file manager for a
// worktree file or Open in the system's app for a published document, Save
// as, and Request edit for an editable file. A file the panel cannot preview, such as an archive, opens
// in the file manager instead. A document with a picture shows it on top.
func (s *State) fileCard(c *ui.Context, key string, f File, actions Actions) {
	p := theme.Of(c)
	size := textSize(c)
	// A click opens the file in the right panel; with the platform
	// modifier, in the system's app, as the menu's item does.
	previewable := f.Kind != OtherFile || f.Document
	demo := kit.Demo(c)
	open := func() {
		switch {
		case External(c):
			actions.FileAction(f, OpenExternal)
		case previewable || demo:
			actions.OpenFile(f)
		default:
			actions.FileAction(f, Reveal)
		}
	}
	card := ui.Column().Key(key).Style(style.Width(style.Fill), style.MinWidth(0), style.Radius(p.Radius2xl()), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Surface.Alpha(0.8)), style.Overflow(style.Clip))
	card.Children(func() {
		if f.Image != nil && f.Kind != ImageFile {
			preview := func(source ui.ImageSource) {
				if source != nil {
					kit.Image(c, source, kit.ImageProps{Fill: true, Height: 200, Contain: true, Variant: kit.ImageBorderless,
						Alt: i18n.T(c, "artifact_open"), OnOpen: open}).Style(style.Width(style.Fill), style.Padding(12), style.Radius(0), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Border))
				}
			}
			if resolve := s.resolveImage; resolve == nil {
				preview(f.Image.Source)
			} else {
				// Actions use the current projection, but a retry must always
				// start from the original descriptor, never a released bitmap.
				image, session, scope := *f.Image, s.renderSession, s.contentScope()
				visible := card.InView(ui.InViewOptions{})
				ui.DynamicOn(func() Image {
					current := image
					if visible.Get() {
						scope(func() { current = resolve(session, image) })
					}
					return current
				}, func(current Image) {
					f.Image = &current
					ui.Dynamic(func() { preview(current.Source) })
				})
			}
		}
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(8), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Height(56), style.Grow(1), style.MinWidth(0), style.Gap(12), style.PaddingX(8), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Size(40), style.Shrink(0), style.Radius(p.Radius), style.Background(p.Muted), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Image(icons.FileTypeIcon(cmp.Or(f.Path, f.Name()))).Fit(ui.Contain).Style(style.Size(26))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
					ui.Text(f.Name()).Style(style.FontSize(size), style.SingleLine(true))
					ui.Text(Kind(c, f)).Style(style.FontSize(size), style.SingleLine(true), style.TextColor(p.MutedForeground))
				})
			})
			kit.IconButton(c, icons.ExternalLink, i18n.T(c, "artifact_open"), 28, false).OnClick(open)
			// The menu's open state is kept by this ID: the card's position
			// repeats in every reply, so the file's own ID tells them apart.
			kit.MenuButton(c, "file-"+key+"/"+f.ID, func(b ui.Element) {
				kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
			}, func(m *kit.Menu) {
				if previewable && m.Item(i18n.T(c, "artifact_preview")).Chosen() {
					actions.OpenFile(f)
				}
				// The demo's files are on no disk: nothing opens, saves or
				// exports them. A published document has no file to show,
				// so it opens in the system's app.
				if !demo && f.Document && m.Item(i18n.T(c, "files_open_system")).Chosen() {
					actions.FileAction(f, OpenExternal)
				}
				if !demo && !f.Document && m.Item(i18n.T(c, revealKey())).Chosen() {
					actions.FileAction(f, Reveal)
				}
				// Save as writes the file; a published document saves as its
				// HTML, and a static one also as a picture. An action the
				// card cannot take is left out rather than disabled.
				switch {
				case demo, f.Document && !f.Exportable:
				case f.Document && !f.Interactive:
					m.Submenu(i18n.T(c, "files_download"), func(m *kit.Menu) {
						if m.Item(i18n.T(c, "conversation_export_html")).Chosen() {
							actions.FileAction(f, ExportDocumentHTML)
						}
						if m.Item(i18n.T(c, "conversation_export_image")).Chosen() {
							actions.FileAction(f, ExportDocumentImage)
						}
					})
				case f.Document:
					if m.Item(i18n.T(c, "files_download")).Chosen() {
						actions.FileAction(f, ExportDocumentHTML)
					}
				default:
					if m.Item(i18n.T(c, "files_download")).Chosen() {
						actions.FileAction(f, Download)
					}
				}
				// Only a worktree text file can be revised from its card.
				if f.Editable && m.Item(i18n.T(c, "artifact_request_edit")).Chosen() {
					actions.FileAction(f, RequestEdit)
				}
			}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
		})
	})
}

// files lays file cards out one under another, the gap Kit's lg spacing.
func (s *State) files(c *ui.Context, key string, list []File, actions Actions) {
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		for i, f := range list {
			s.fileCard(c, fmt.Sprintf("%s-%d", key, i), f, actions)
		}
	})
}

func (s *State) inputThumbnails(c *ui.Context, t *Turn, end bool) {
	if cache := s.cache; cache != nil && cache.mount != nil && cache.mount.slot == cache.mount.id {
		live := cache.binding != nil && cache.binding.previewResource == 0
		if live || t.InputOnly && t.Delivery != NoDelivery {
			s.renderImageList(c, "user-images", t.Images, end, false, cache.mount.inputImageResolver(t.Images))
			return
		}
	}
	s.thumbnails(c, "user-images", t.Images, end)
}

func (s *State) imageList(c *ui.Context, key string, list []Image, end, generated bool) {
	// A picture that cannot show is a line of text, not an empty frame.
	resolve, session, slot := s.resolveImage, s.renderSession, s.renderSlot
	if slot == "" {
		slot = session
	}
	// A streamed paragraph can mount after withSession returns. Capture the
	// slot's resolver now: SourceInView runs outside the rendering scope.
	if l := s.lists[slot]; l != nil && l.frame.id == session {
		resolve = nil
		if l.frame.session != nil {
			resolve = l.frame.session.ResolveImage
		}
	}
	// Unversioned rows keep their tiles across notifications, but
	// their resolver can change independently of the image descriptors.
	if s.cache != nil && s.cache.directImages {
		m := s.cache.mount
		resolve = func(id string, im Image) Image {
			m.revision.Get()
			if m.session != nil && m.session.ResolveImage != nil {
				return m.session.ResolveImage(id, im)
			}
			return im
		}
	}
	s.renderImageList(c, key, list, end, generated, resolve)
}

func (s *State) renderImageList(c *ui.Context, key string, list []Image, end, generated bool, resolve func(string, Image) Image) {
	session, slot := s.renderSession, s.renderSlot
	if slot == "" {
		slot = session
	}
	// Only a missing picture changes the group. Bind dimensions on the tile
	// itself so receiving pixels never recreates its InView subscription.
	facts := make([]*ui.Memo[Image], len(list))
	if resolve != nil {
		for i, original := range list {
			facts[i] = ui.NewMemoFunc(func() Image {
				im := original
				im.thumbnailFactsOnly = true
				im = resolve(session, im)
				im.thumbnailFactsOnly = false
				return im
			}, nil)
		}
	}
	indices := ui.NewMemoFunc(func() []int {
		visible := make([]int, 0, len(list))
		for i, im := range list {
			if v := facts[i]; v != nil {
				im = v.Get()
			}
			if !im.Missing || im.Source != nil {
				visible = append(visible, i)
			}
		}
		return visible
	}, slices.Equal[[]int])
	// Own the membership binding here. This can mount outside a turn,
	// and an unavailable image should never invalidate the parent row.
	ui.Dynamic(func() {
		visible := indices.Get()
		missing := len(list) - len(visible)
		shown := make([]Image, len(visible))
		for j, i := range visible {
			if facts[i] != nil {
				shown[j] = facts[i].Peek()
			} else {
				shown[j] = list[i]
			}
		}
		picture := func(i int) Image {
			if facts[visible[i]] != nil {
				return facts[visible[i]].Get()
			}
			return shown[i]
		}
		viewer := s.viewOf(slot)
		open := func(i int) {
			for j, i := range visible {
				if v := facts[i]; v != nil {
					shown[j] = v.Peek()
				}
			}
			viewer.Show(shown, i)
		}
		propsFor := func(im Image) kit.ImageProps {
			props := kit.ImageProps{Alt: im.Name, QuietLoading: end, MediaLoading: !end}
			if resolve != nil && im.Source == nil {
				props.SourceInView = func() (ui.ImageSource, *ui.VideoPlayer) {
					tile := resolve(session, im)
					if view := s.views[slot]; view != nil && view.IsOpen() {
						return tile.Source, nil
					}
					return tile.Source, tile.Animation
				}
				props.OpenWhileLoading = im.OriginalRevision != ""
			}
			return props
		}
		if generated && len(shown) > 1 {
			kit.GeneratedMediaRow(c, "image", len(shown), func(c *ui.Context, i int) {
				im := shown[i]
				props := propsFor(im)
				props.Fill = true
				props.OnOpen = func() { open(i) }
				kit.Image(c, im.Source, props).Style(style.Width(style.Fill), style.MaxWidth(style.Fill), style.Dynamic(func() style.Attr {
					w, h := thumbnailSize(picture(i), false)
					return style.AspectRatio(w / h)
				}))
			})
		} else {
			row := ui.Row().Key(key).Style(style.Wrap(true), style.Gap(8))
			if end {
				row.Style(style.Justify(style.End))
			}
			row.Children(func() {
				for i, im := range shown {
					props := propsFor(im)
					props.OnOpen = func() { open(i) }
					if len(shown) > 1 {
						props.Size = replyTileSize(len(shown))
						kit.Image(c, im.Source, props).Key(i)
						continue
					}
					props.Fill = true
					kit.Image(c, im.Source, props).Key(i).Style(style.Dynamic(func() style.Attr {
						w, h := thumbnailSize(picture(i), end)
						k := min(1, thumbMax/max(w, h))
						return style.Of(style.Width(w*k), style.Height(h*k))
					}))
				}
			})
		}
		for i := range missing {
			ui.Text(i18n.T(c, "chat_image_missing")).Key(struct {
				Key   string
				Index int
			}{key, i}).Style(style.FontSize(textSize(c)), style.TextColor(theme.Of(c).MutedForeground))
		}
	})
}

func pendingReplyImage(c *ui.Context, label string, count int) {
	kit.Image(c, nil, kit.ImageProps{Size: replyTileSize(count), MediaLoading: true, Alt: label}).Style(style.MaxWidth(style.Fill))
}

// visual is a VisualBlock: the chart or diagram of its Mermaid source in
// place, with no card around it, under the block's title as one muted
// caption line. A source that cannot be drawn shows as code.
func visual(c *ui.Context, key string, v *Visual) {
	if v == nil || v.Mermaid == "" {
		return
	}
	box := ui.Column().Key(key).Style(style.Width(style.Fill), style.MinWidth(0))
	kit.Mermaid(c, box, v.Mermaid, v.Title, textSize(c), drawMermaidChart)
}

// grounding is a web search's row: it opens the result over the window,
// the answer, its numbered sources and the provider's suggestions.
func (s *State) grounding(c *ui.Context, key string, b Block) {
	head := Call{Label: i18n.T(c, "chat_search_result"), Icon: "globe"}
	t := rowSize(ui.ButtonBase().Key("search-"+key), textSize(c), false).Style(style.Gap(8), style.AlignSelf(style.Start), style.MaxWidth(style.Fill), style.Justify(style.Start), style.Cursor(style.CursorPointer))
	session := s.renderSession
	toolHead(t, nil, func(h *toolHeading) { h.summary(c, head) })
	t.OnClick(func() {
		result := b
		s.result, s.resultOf = &result, session
		s.NotifySession(session)
	})
}

// searchResult is the open search result of conversation id: a dialog in
// place of the reference's window, since the transcript has no second
// window. Its links open as a reply's do: a click in the right panel,
// which closes the dialog over it, and with the platform modifier in the
// system browser, the dialog staying.
func (s *State) searchResult(c *ui.Context, id string) {
	// The session owns the dialog, not the virtualized search row.
	b := s.result
	if b == nil || s.resultOf != id {
		return
	}
	p := theme.Of(c)
	size := textSize(c) // the answer's and its sources', under the dialog's own title
	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(now, _ bool) {
		if !now && s.result == b {
			s.result = nil
		}
	})
	visit := func(link string) {
		if webLink(link) && s.follow(c, id, link) && !External(c) {
			open.Set(false)
		}
	}
	options := markdown.Options{Theme: s.md.Theme, OnLink: visit}
	if s.resultMD == nil {
		s.resultMD = &options
	} else {
		s.resultMD.Theme, s.resultMD.OnLink = options.Theme, options.OnLink
	}
	kit.Dialog(c, open, func(panel ui.Element) {
		title := ui.NewMemo(func() string { return i18n.T(c, "chat_search_result") })
		panel.Label(title.Get)
		ui.Dynamic(func() { kit.DialogHeader(c, title.Get()) })
		ui.ScrollView().Key("search-answer").Style(style.Width(640), style.MaxWidth(style.Fill), style.MaxHeight(480)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
				if strings.TrimSpace(b.Text) != "" {
					kit.Markdown(c, b.Text, kit.MarkdownProps{Variant: kit.Chat, Options: s.resultMD})
				}
				links := func(key string, list []Citation, numbered bool) {
					ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						for i, src := range list {
							if !webLink(src.URI) {
								continue
							}
							title := src.Title
							if title == "" {
								title = src.URI
							}
							ui.Row().Key(i).Style(style.Gap(8), style.MinWidth(0)).Children(func() {
								if numbered {
									ui.Text(fmt.Sprint(i+1)).Style(style.FontSize(size), style.Shrink(0), style.TextColor(p.MutedForeground))
								}
								ui.Link(title, "").Style(style.FontSize(size), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).OnClick(func() {
									visit(src.URI)
								})
							})
						}
					})
				}
				links("sources", b.Sources, true)
				if len(b.Suggestions) > 0 {
					ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Border))
					links("suggestions", b.Suggestions, false)
				}
			})
		})
	})
}

type retryView struct {
	Retry
	active bool
}

func (r retryView) head(c *ui.Context) Call {
	active := r.active && !r.Stopped && !r.Exhausted
	label := ""
	waitExhausted := r.Stopped && r.Reason == "chat_model_retry_wait_exhausted"
	switch {
	case r.Reason == "chat_model_quota_wait" && active && r.Progress == "":
		label = i18n.T(c, r.Reason)
	case r.Exhausted:
		label = i18n.T(c, "chat_model_retry_exhausted")
	case waitExhausted:
		label = i18n.T(c, r.Reason)
	case r.Limit > 0:
		label = i18n.T(c, "chat_model_reconnecting", "attempt", r.Attempt, "limit", r.Limit)
	case active:
		label = i18n.T(c, "chat_model_reconnecting_continuously")
	default:
		label = i18n.T(c, "chat_model_connection_retried")
	}
	head := Call{Label: label, Icon: "network", Running: active, Warning: r.Exhausted || r.Stopped, steady: true}
	// Exhausted attempts and waiting limits are already named in the label.
	if r.Progress != "" && !head.Warning {
		head.Detail = i18n.T(c, r.Progress)
	} else if r.Reason != "" && r.Reason != "chat_model_quota_wait" && !r.Exhausted && !waitExhausted {
		head.Detail = i18n.T(c, r.Reason)
	}
	return head
}

func (s *State) retry(c *ui.Context, key string, hasDetail bool, read func() retryView) {
	if !hasDetail {
		boundPlain(c, "retry-"+key, false, func() Call { return read().head(c) })
		return
	}
	p := theme.Of(c)
	s.disclosure(c, "retry-"+key, func(h *toolHeading) { h.summary(c, read().head(c)) }, 4, 8, func() {
		box := ui.ScrollView().Style(style.MaxHeight(160))
		box.Children(func() {
			ui.Text(func() string { return read().Detail }).Selectable().Style(style.FontSize(textSize(c)), style.TextColor(p.MutedForeground))
		})
		s.span(box, 0, 0, 0)
	})
}

// marker renders an injected module/Bot guidance callout or a compact
// continuation divider, keeping automated steering visually distinct from
// user messages and readable at a glance.
func marker(c *ui.Context, m *Marker) {
	if m == nil {
		return
	}
	p := theme.Of(c)
	size := textSize(c)
	label := markerLabel(c, m)
	if !m.Time.IsZero() {
		label = label + " · " + m.Time.Format("15:04")
	}
	glyph := icons.ArrowRight
	glyphTone := p.MutedForeground.Alpha(0.75)
	if m.FallbackKey == "turn_origin_module" {
		glyph = icons.Bot
		glyphTone = p.Primary.Alpha(0.85)
	}
	detail := strings.TrimSpace(m.Detail)
	preview := markerSummary(detail)
	if detail == "" {
		// Compact left-anchored pill + subtle divider hairline rather than an
		// empty full-width bar.
		ui.Row().Key("marker").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
			ui.Row().Key("row").Style(style.Shrink(0), style.Align(style.Center), style.Gap(6), style.Padding(3, 10), style.Radius(999), style.BorderWidth(1), style.BorderColor(p.Border.Alpha(0.55)), style.Background(p.Foreground.Alpha(0.03))).Children(func() {
				ui.Icon(glyph).Key("icon").Style(style.FontSize(12), style.TextColor(glyphTone), style.Shrink(0))
				ui.Text(label).Key("label").Style(style.FontSize(size), style.TextColor(p.MutedForeground), style.SingleLine(true))
			})
			ui.Box().Key("rule").Style(style.Height(1), style.Grow(1), style.Background(p.Border.Alpha(0.45)))
		})
		return
	}
	// Injected Bot/module guidance rendered in kit.Alert's soft tinted style
	// with Alert's default 14px text sizing and clean in-place expansion.
	accent := p.Primary
	if m.FallbackKey != "turn_origin_module" {
		accent = p.MutedForeground
	}
	card := ui.Row().Key("marker").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(10), style.Align(style.Start), style.Padding(10, 12), style.Radius(p.Radius), style.FontSize(14), style.TextColor(p.Foreground), style.Background(p.Background.Mix(accent, 0.05))).Style(style.Shadow(style.BoxShadow{Inset: true, Spread: 1, Color: accent.Alpha(.14)})).Role(ui.RoleStatus)
	expanded := ui.NewSignal(false)
	chevron := func() *ui.SVG {
		if expanded.Get() {
			return icons.ChevronDown
		}
		return icons.ChevronRight
	}
	card.Children(func() {
		ui.Icon(glyph).Key("icon").Style(style.FontSize(16), style.TextColor(accent), style.Margin(2, 0, 0, 0), style.Shrink(0))
		ui.Column().Key("body").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			head := ui.ButtonBase().Key("row").Label(label).Expanded(expanded).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Justify(style.Start), style.Align(style.Center), style.Cursor(style.CursorPointer)).OnClick(func() { expanded.Set(!expanded.Peek()) })
			head.Children(func() {
				ui.Text(label).Key("label").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(p.Foreground), style.SingleLine(true), style.Ellipsis("…"))
				ui.Spacer()
				ui.Icon(chevron).Key("chevron").Style(style.FontSize(14), style.TextColor(p.MutedForeground), style.Shrink(0))
			})
			ui.Show(expanded, func() {
				ui.Text(detail).Key("detail-text").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(p.Foreground), style.Width(style.Fill))
			}, func() {
				if preview == "" {
					return
				}
				prevBtn := ui.ButtonBase().Key("preview-btn").Label(preview).Style(style.Width(style.Fill), style.MinWidth(0), style.Justify(style.Start), style.Cursor(style.CursorPointer)).OnClick(func() { expanded.Set(true) })
				prevBtn.Children(func() {
					ui.Text(preview).Key("preview").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(p.MutedForeground), style.Width(style.Fill), style.MaxLines(2), style.Ellipsis("…"))
				})
			})
		})
	})
}

// compaction is a compaction turn: a centered status between two lines,
// shimmering while it runs, with the failure's cause as its tooltip; a
// finished one opens its summary, a failed one its cause.
func (s *State) compaction(c *ui.Context, t *Turn) {
	p := theme.Of(c)
	size := textSize(c)
	k := t.Compaction
	key := map[CompactionState]string{
		Compacted: "chat_compacted", CompactionRunning: "chat_compacting", CompactionQueued: "chat_compact_queued",
		CompactionFailed: "chat_compact_failed", CompactionCancelled: "chat_compact_cancelled", CompactionUnneeded: "chat_compact_unneeded",
		CompactionInterrupted: "chat_compact_interrupted",
		CompactionUnsynced:    "chat_status_unsynced",
	}[k.State]
	label := i18n.T(c, key)
	// The state and how long the compaction ran, as a run's header.
	if k.Elapsed >= time.Second {
		label += " " + Elapsed(k.Elapsed)
	}
	// One rule across the transcript with the state in its middle, as the
	// reference draws every compaction (live/messages/compaction.rs). A
	// summary is not shown: the row tells that the context was compacted.
	rule := func(middle func()) {
		ui.Row().Key("compaction").Style(style.Width(style.Fill), style.Height(rowHeight(size)), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Height(1), style.Grow(1), style.Background(p.Border))
			middle()
			ui.Box().Style(style.Height(1), style.Grow(1), style.Background(p.Border))
		})
	}
	switch {
	case k.State == CompactionFailed || k.State == CompactionInterrupted && strings.TrimSpace(k.Cause) != "":
		// The failure's label opens its cause under the rule.
		cause := k.Cause
		if strings.TrimSpace(cause) == "" {
			cause = i18n.T(c, "compact_reason_unknown")
		}
		id := "compaction-" + t.ID
		open, toggle := s.disclosureState(id)
		ui.Column().Key(id).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			rule(func() {
				ui.ButtonBase().Key("toggle").Style(style.Shrink(0)).Expanded(open).Style(style.Cursor(style.CursorPointer), style.TextColor(p.Danger)).Children(func() {
					ui.Text(label).Style(style.FontSize(size))
				}).OnClick(toggle)
			})
			ui.Show(open, func() {
				box := ui.ScrollView().Style(style.MaxHeight(160))
				box.Children(func() {
					ui.Text(cause).Selectable().Style(style.FontSize(size), style.TextColor(p.MutedForeground))
				})
				s.span(box, 0, 0, 0)
			})
		})
	case k.Summary != "":
		rule(func() {
			ui.Icon(icons.FileText).Style(style.FontSize(rowIcon(size)), style.Shrink(0), style.TextColor(p.MutedForeground))
			ui.Text(label).Style(style.FontSize(size), style.Shrink(0), style.TextColor(p.MutedForeground))
		})
	default:
		tone := p.MutedForeground
		if k.State == CompactionInterrupted {
			tone = p.Danger
		}
		rule(func() {
			if k.State == CompactionRunning && s.cache != nil && s.cache.elapsed != nil {
				elapsed := s.cache.elapsed
				ui.Dynamic(func() {
					text := i18n.T(c, key)
					if age := elapsed(); age != "" && age != "0s" {
						text += " " + age
					}
					kit.Shimmer(c, text, size, p.MutedForeground)
				})
			} else if k.State == CompactionRunning || k.State == CompactionQueued {
				kit.Shimmer(c, label, size, p.MutedForeground)
			} else {
				ui.Text(label).Style(style.FontSize(size), style.Shrink(0), style.TextColor(tone))
			}
		})
	}
}

func diffBadge(c *ui.Context, added, removed int) {
	p := theme.Of(c)
	size := textSize(c)
	ui.Row().Style(style.Gap(6), style.Shrink(0)).Children(func() {
		if added > 0 || removed == 0 {
			ui.Text(fmt.Sprintf("+%d", added)).Style(style.Font("monospace"), style.FontSize(size), style.TextColor(p.Success))
		}
		if removed > 0 {
			ui.Text(fmt.Sprintf("−%d", removed)).Style(style.Font("monospace"), style.FontSize(size), style.TextColor(p.Danger))
		}
	})
}

// A checkpoint owns a private snapshot for lazy disclosure and callbacks.
// The answer, card and file buttons survive count and undo updates.
func (s *State) changes(c *ui.Context, turn string, initial *Changes, actions Actions) {
	read := func() *Changes { return initial }
	if s.cache != nil && s.cache.changes != nil {
		read = s.cache.changes
	} else if initial == nil {
		return
	}
	var previous *Changes
	value := ui.NewMemo(func() *Changes {
		latest := read()
		if !sameChanges(previous, latest) {
			previous = snapshotChanges(latest)
		}
		return previous
	})
	count := ui.NewMemo(func() int {
		if ch := value.Get(); ch != nil {
			return len(ch.Files)
		}
		return 0
	})
	visible := ui.NewMemo(func() bool { return count.Get() > 0 })
	session := s.renderSession
	scope := s.contentScope()
	ui.Dynamic(func() {
		if visible.Get() {
			scope(func() { s.changesCard(c, session, turn, value.Get, count.Get, actions) })
		}
	})
}

func (s *State) changesCard(c *ui.Context, session, turn string, read func() *Changes, count func() int, actions Actions) {
	p := theme.Of(c)
	size := textSize(c)
	more, toggle := s.disclosureState("changes-more-" + turn)
	all := ui.NewMemo(func() bool { ch := read(); return ch != nil && ch.Undone[""] })
	type totals struct{ added, removed int }
	sum := ui.NewMemo(func() totals {
		var total totals
		if ch := read(); ch != nil {
			for _, f := range ch.Files {
				total.added += f.Added
				total.removed += f.Removed
			}
		}
		return total
	})
	type fileKey struct {
		path       string
		occurrence int
	}
	type files struct {
		keys   []fileKey
		counts map[fileKey]totals
	}
	shown := ui.NewMemoFunc(func() files {
		n := count()
		if !more.Get() {
			n = min(n, previewFiles)
		}
		list := files{keys: make([]fileKey, n), counts: make(map[fileKey]totals, n)}
		occurrences := make(map[string]int, n)
		ch := read()
		for i := range n {
			f := ch.Files[i]
			k := fileKey{f.Path, occurrences[f.Path]}
			occurrences[f.Path]++
			list.keys[i], list.counts[k] = k, totals{f.Added, f.Removed}
		}
		return list
	}, nil)
	order := ui.NewMemoFunc(func() []fileKey { return shown.Get().keys }, slices.Equal[[]fileKey])
	ui.Column().Key("changes").Style(style.Width(style.Fill), style.Radius(p.Radius2xl()), style.BorderWidth(1), style.BorderColor(p.Border), style.Background(p.Muted.Alpha(0.2)), style.Overflow(style.Clip)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(12), style.Gap(12), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Border)).Children(func() {
			ui.Box().Style(style.Size(40), style.Shrink(0), style.Radius(p.Radius2xl()), style.Background(p.MutedForeground.Alpha(0.12)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(icons.FileText).Style(style.FontSize(20), style.TextColor(p.MutedForeground))
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text(func() string { return i18n.T(c, "turn_changes_count", "count", count()) }).Style(style.FontSize(size))
				ui.Dynamic(func() { total := sum.Get(); diffBadge(c, total.added, total.removed) })
			})
			undo := func() string {
				if all.Get() {
					return i18n.T(c, "turn_changes_undone")
				}
				return i18n.T(c, "turn_changes_undo")
			}
			kit.GhostLook(c, ui.ButtonBase().Key("undo").Label(undo).Disabled(all.Get), false).Style(style.Height(28), style.PaddingX(8), style.Gap(6)).Children(func() {
				ui.Icon(icons.Undo).Style(style.FontSize(14))
				ui.Text(undo).Style(style.FontSize(kit.RowFont))
			}).OnClick(func() { actions.Undo(turn, "") })
			kit.Secondary(c, i18n.T(c, "turn_changes_review")).Style(style.Height(28)).OnClick(func() { actions.Review(turn, "") })
		})
		ui.For(order.Get, func(k fileKey) fileKey { return k }, func(k fileKey) {
			path := k.path
			delta := ui.NewMemo(func() totals { return shown.Get().counts[k] })
			row := ui.ButtonBase().Key(path).Label(path).Style(style.Width(style.Fill), style.MinWidth(0), style.Height(40), style.PaddingX(12), style.Cursor(style.CursorPointer))
			kit.Tooltip(c, row, path)
			row.Style(style.Dynamic(func() style.Attr {
				if keys := order.Get(); len(keys) > 0 && keys[0] != k {
					return style.BorderWidth(1, 0, 0, 0)
				}
				return style.BorderWidth(0)
			}), style.BorderColor(p.Border))
			hover := ui.NewSignal(false)
			row.OnHover(hover.Set).Style(style.Hover(style.Background(p.ListHover)), style.FocusVisible(style.Background(p.ListHover)))
			hovered := func() bool { return hover.Get() || row.FocusVisible() || row.FocusWithin() && !row.Focused() }
			done := ui.NewMemo(func() bool { ch := read(); return all.Get() || ch != nil && ch.Undone[path] })
			row.Children(func() {
				dir := path[:strings.LastIndexByte(path, '/')+1]
				ui.Spans([]ui.Span{{Text: dir, Style: style.TextColor(p.MutedForeground)}, {Text: path[len(dir):]}}).Style(style.FontSize(size), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
				ui.Row().Style(style.Width(deltaWidth), style.Shrink(0), style.Justify(style.End)).Children(func() {
					ui.Dynamic(func() {
						if !hovered() {
							d := delta.Get()
							diffBadge(c, d.added, d.removed)
							return
						}
						kit.IconButton(c, icons.ListChecks, i18n.T(c, "hunks_review"), 28, false).OnClick(func() { actions.Review(turn, path) })
						label := "turn_changes_undo"
						if done.Get() {
							label = "turn_changes_undone"
						}
						kit.IconButton(c, icons.Undo, i18n.T(c, label), 28, false).Disabled(done.Get).OnClick(func() { actions.Undo(turn, path) })
					})
				})
			}).OnClick(func() {
				// A click reviews the change in the right panel; with the
				// platform modifier the file opens in the system's app.
				if External(c) && s.OpenLink != nil {
					s.follow(c, session, pathLink(path))
					return
				}
				actions.Review(turn, path)
			})
		})
		ui.Show(func() bool { return count() > previewFiles }, func() {
			label := func() string {
				if more.Get() {
					return i18n.T(c, "turn_changes_less")
				}
				return i18n.T(c, "turn_changes_more", "count", count()-previewFiles)
			}
			t := ui.ButtonBase().Key("more").Label(label).Expanded(more).Style(style.Width(style.Fill), style.Height(40), style.PaddingX(12), style.Gap(8), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Border), style.Background(p.Muted.Alpha(0.2)), style.Cursor(style.CursorPointer), style.Justify(style.Start))
			hover := ui.NewSignal(false)
			t.OnHover(hover.Set).Children(func() {
				ui.Text(label).Style(style.FontSize(size), style.TextColor(p.MutedForeground))
				ui.Icon(func() *ui.SVG {
					if more.Get() {
						return icons.ChevronDown
					}
					return icons.ChevronRight
				}).Style(style.FontSize(caretSize(size)), style.TextColor(p.MutedForeground), style.Opacity(func() float32 {
					if hover.Get() || t.FocusVisible() {
						return 1
					}
					return 0
				}))
			}).OnClick(toggle)
		})
	})
}
