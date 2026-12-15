package conversation

import (
	"cmp"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Content blocks of a message beyond text and tools (live/messages/*,
// content/files, content/images): file cards, thumbnails and the image
// viewer, visuals, grounding, model retries,
// compaction turns, the changes card and citations.

const (
	previewFiles = 3
	deltaWidth   = 88
	thumbMax     = 240
)

// Kind is a file's kind label (content/files kind): the office formats,
// PDF, notebooks, HTML and Markdown by extension, else its MIME type.
func Kind(c *ui.Context, f File) string {
	base := f.Path[strings.LastIndexByte(f.Path, '/')+1:]
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 {
		return f.Mime
	}
	ext := strings.ToLower(base[dot+1:])
	switch ext {
	case "docx", "doc", "dot", "dotx", "docm", "wps", "wpt":
		return "Word"
	case "rtf":
		return "RTF"
	case "odt", "ott":
		return "OpenDocument Text"
	case "wpd":
		return "WordPerfect"
	case "hwp", "hwpx":
		return "Hangul"
	case "pages":
		return "Pages"
	case "xlsx", "xls", "xlsm", "xlsb", "xltx", "et", "ett":
		return "Excel"
	case "ods", "ots":
		return "OpenDocument Spreadsheet"
	case "numbers":
		return "Numbers"
	case "pptx", "ppt", "pptm", "ppsx", "potx", "dps", "dpt":
		return "PowerPoint"
	case "odp", "otp":
		return "OpenDocument Presentation"
	case "key":
		return "Keynote"
	case "pdf":
		return "PDF"
	case "ofd":
		return "OFD"
	case "epub", "mobi", "azw3", "fb2":
		return "eBook"
	case "eml", "msg":
		return "Email"
	case "xmind":
		return "Mindmap"
	case "chm":
		return "CHM"
	case "ipynb":
		return "Notebook"
	case "html", "htm":
		return "HTML"
	case "md", "markdown", "mdown":
		return i18n.T(c, "content_document")
	}
	return f.Mime
}

// FileIcon is a file's icon by kind.
func FileIcon(f File) *ui.SVG {
	switch f.Kind {
	case CodeFile:
		return icons.FileCode
	case ImageFile:
		return icons.FileImage
	case MarkdownFile, TextFile, DocumentFile:
		return icons.FileText
	}
	return icons.File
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
	card := ui.Column(c.Key(key)).FillWidth().MinWidth(0).Radius(p.Radius2xl()).Border(1, p.Border).
		Background(p.Surface.Alpha(0.8)).Clip()
	card.Children(func() {
		if f.Image != nil && f.Kind != ImageFile && s.resolveImage != nil {
			image := s.resolveImage(s.renderSession, *f.Image)
			f.Image = &image
		}
		if f.Image != nil && f.Image.Source != nil && f.Kind != ImageFile {
			kit.Image(c.Key("thumb"), f.Image.Source, kit.ImageProps{Fill: true, Height: 200, Contain: true, Variant: kit.ImageBorderless,
				Alt: i18n.T(c, "artifact_open"), OnOpen: open}).
				FillWidth().Padding(12).Radius(0).BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
		}
		ui.Row(c).FillWidth().MinWidth(0).Padding(8).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Height(56).Grow(1).MinWidth(0).Gap(12).PaddingX(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(40, 40).Shrink(0).Radius(p.Radius).Background(p.Muted).Center().Children(func() {
					ui.Image(c, icons.FileTypeIcon(cmp.Or(f.Path, f.Name()))).Size(26, 26).Fit(ui.Contain)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, f.Name()).FontSize(size).SingleLine()
					ui.Text(c, Kind(c, f)).FontSize(size).SingleLine().TextColor(p.MutedForeground)
				})
			})
			kit.IconButton(c.Key("open"), icons.ExternalLink, i18n.T(c, "artifact_open"), 28, false).OnClick(open)
			// The menu's open state is kept by this ID: the card's position
			// repeats in every reply, so the file's own ID tells them apart.
			kit.MenuButton(c.Key("more"), "file-"+key+"/"+f.ID, func(b ui.Element) {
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
			}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
		})
	})
}

// files lays file cards out one under another, the gap Kit's lg spacing.
func (s *State) files(c *ui.Context, key string, list []File, actions Actions) {
	ui.Column(c.Key(key)).FillWidth().Gap(12).Children(func() {
		for i, f := range list {
			s.fileCard(c, fmt.Sprintf("%s-%d", key, i), f, actions)
		}
	})
}

// thumbnails are a message's pictures: Kit's Images, rounded, wrapping, a
// mosaic while a reply loads; one opens the image viewer on the gallery of
// them all. A single picture keeps its proportions up to 240 DIPs and is never
// enlarged; several are equal squares, cropped to cover, so mixed sizes form an
// even grid. The user's own picture of unknown size holds a still 48-DIP
// placeholder until its size is known.
func (s *State) thumbnails(c *ui.Context, key string, list []Image, end bool) {
	s.imageList(c, key, list, end, false)
}

func (s *State) imageList(c *ui.Context, key string, list []Image, end, generated bool) {
	// A picture that cannot show is a line of text, not an empty frame.
	resolve, session := s.resolveImage, s.renderSession
	shown := make([]Image, 0, len(list))
	missing := 0
	for _, im := range list {
		if resolve != nil {
			im.thumbnailFactsOnly = true
			im = resolve(session, im)
			im.thumbnailFactsOnly = false
		}
		if im.Missing && im.Source == nil {
			missing++
			continue
		}
		shown = append(shown, im)
	}
	propsFor := func(im Image) kit.ImageProps {
		props := kit.ImageProps{Alt: im.Name, QuietLoading: end, MediaLoading: !end}
		if resolve != nil && im.Source == nil {
			props.SourceInView = func() (ui.ImageSource, *ui.VideoPlayer) {
				tile := resolve(session, im)
				if view := s.views[session]; view != nil && view.Open {
					return tile.Source, nil
				}
				return tile.Source, tile.Animation
			}
			props.OpenWhileLoading = im.OriginalRevision != ""
		}
		return props
	}
	if generated && len(shown) > 1 {
		viewer := s.viewOf(session)
		kit.GeneratedMediaRow(c.Key(key), "image", len(shown), func(c *ui.Context, i int) {
			im := shown[i]
			props := propsFor(im)
			props.Fill = true
			props.OnOpen = func() { viewer.Show(shown, i) }
			w, h := thumbnailSize(im, false)
			kit.Image(c, im.Source, props).FillWidth().MaxWidthPercent(100).AspectRatio(w / h)
		})
	} else {
		row := ui.Row(c.Key(key)).Wrap().Gap(8)
		if end {
			row.Justify(ui.End)
		}
		if len(shown) > 0 {
			kit.ImageGroup(c, row, s.viewOf(session), shown, func(_ int, im Image) (ui.ImageSource, kit.ImageProps) {
				props := propsFor(im)
				switch len(shown) {
				case 1:
					w, h := thumbnailSize(im, end)
					k := min(1, thumbMax/max(w, h))
					props.Width, props.Height = w*k, h*k
				default:
					props.Size = replyTileSize(len(shown))
				}
				return im.Source, props
			})
		}
	}
	for i := range missing {
		ui.Text(c.Key(struct {
			Key   string
			Index int
		}{key, i}), i18n.T(c, "chat_image_missing")).FontSize(textSize(c)).TextColor(theme.Of(c).MutedForeground)
	}
}

func pendingReplyImage(c *ui.Context, label string, count int) {
	kit.Image(c, nil, kit.ImageProps{Size: replyTileSize(count), MediaLoading: true, Alt: label}).MaxWidthPercent(100)
}

func replyTileSize(count int) float32 {
	switch count {
	case 1:
		return thumbMax
	case 2:
		return 160
	default:
		return 112
	}
}

func thumbnailSize(im Image, end bool) (w, h float32) {
	w, h = float32(im.Width), float32(im.Height)
	if (w <= 0 || h <= 0) && im.Source != nil {
		w, h = ui.ImageSize(im.Source)
	}
	if w <= 0 || h <= 0 {
		if end {
			return 48, 48
		}
		return thumbMax, thumbMax
	}
	return w, h
}

// visual is a VisualBlock: the chart or diagram of its Mermaid source in
// place, with no card around it, under the block's title as one muted
// caption line. A source that cannot be drawn shows as code.
func visual(c *ui.Context, key string, v *Visual) {
	if v == nil || v.Mermaid == "" {
		return
	}
	box := ui.Column(c.Key(key)).FillWidth().MinWidth(0)
	kit.Mermaid(c, box, v.Mermaid, v.Title, textSize(c), drawMermaidChart)
}

// grounding is a web search's row: it opens the result over the window,
// the answer, its numbered sources and the provider's suggestions.
func (s *State) grounding(c *ui.Context, key string, b Block) {
	head := Call{Label: i18n.T(c, "chat_search_result"), Icon: "globe"}
	t := rowSize(ui.ButtonBase(c.Key("search-"+key)), textSize(c), false).Gap(8).AlignSelf(ui.Start).MaxWidthPercent(100).
		Justify(ui.Start).Cursor(ui.CursorPointer)
	hovered := t.Hovered() || t.FocusVisible()
	sw := &kit.Sweep{}
	session := s.renderSession
	t.Children(func() { summary(c, head, hovered, false, false, sw) }).OnClick(func() {
		result := b
		s.result, s.resultOf = &result, session
	})
	sw.Frame(t)
}

// webLink reports an http or https address with a host and no credentials:
// the only destinations a search result opens.
func webLink(link string) bool {
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}

// searchResult is the open search result of conversation id: a dialog in
// place of the reference's window, since the transcript has no second
// window. Its links open as a reply's do: a click in the right panel,
// which closes the dialog over it, and with the platform modifier in the
// system browser, the dialog staying.
func (s *State) searchResult(c *ui.Context, id string) {
	if s.result == nil || s.resultOf != id {
		return
	}
	p := theme.Of(c)
	size := textSize(c) // the answer's and its sources', under the dialog's own title
	b := s.result
	open := true
	visit := func(link string) {
		if webLink(link) && s.follow(c, id, link) && !External(c) {
			s.result = nil
		}
	}
	options := markdown.Options{Theme: s.md.Theme, OnLink: visit}
	if s.resultMD == nil {
		s.resultMD = &options
	} else {
		s.resultMD.Theme, s.resultMD.OnLink = options.Theme, options.OnLink
	}
	kit.Dialog(c, &open, func() {
		kit.DialogHeader(c, i18n.T(c, "chat_search_result"))
		ui.Scroll(c.Key("search-answer")).Width(640).MaxWidthPercent(100).MaxHeight(480).Children(func() {
			ui.Column(c).FillWidth().Gap(12).Children(func() {
				if strings.TrimSpace(b.Text) != "" {
					kit.Markdown(c, b.Text, kit.MarkdownProps{Variant: kit.Chat, Options: s.resultMD})
				}
				links := func(key string, list []Citation, numbered bool) {
					ui.Column(c.Key(key)).FillWidth().Gap(4).Children(func() {
						for i, src := range list {
							if !webLink(src.URI) {
								continue
							}
							title := src.Title
							if title == "" {
								title = src.URI
							}
							ui.Row(c.Key(i)).Gap(8).MinWidth(0).Children(func() {
								if numbered {
									ui.Text(c, fmt.Sprint(i+1)).FontSize(size).Shrink(0).TextColor(p.MutedForeground)
								}
								if ui.Link(c, title, "").FontSize(size).SingleLine().Shrink(1).MinWidth(0).Clicked() {
									visit(src.URI)
								}
							})
						}
					})
				}
				links("sources", b.Sources, true)
				if len(b.Suggestions) > 0 {
					ui.Box(c).Height(1).FillWidth().Background(p.Border)
					links("suggestions", b.Suggestions, false)
				}
			})
		})
	})
	if !open {
		s.result = nil
	}
}

// retry is a model request retried: a Network row, shimmering while it
// retries, opening the provider's message.
func (s *State) retry(c *ui.Context, key string, r *Retry, active bool) {
	p := theme.Of(c)
	label := ""
	waitExhausted := r.Stopped && r.Reason == "chat_model_retry_wait_exhausted"
	switch {
	case r.Reason == "chat_model_quota_wait" && active && !r.Stopped:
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
	head := Call{Label: label, Icon: "network", Running: active && !r.Stopped, Warning: r.Exhausted || r.Stopped}
	// Exhausted attempts and waiting limits are already named in the label.
	if r.Reason != "" && r.Reason != "chat_model_quota_wait" && !r.Exhausted && !waitExhausted {
		head.Detail = i18n.T(c, r.Reason)
	}
	if r.Detail == "" {
		plain(c, "retry-"+key, head)
		return
	}
	s.disclosure(c, "retry-"+key, func(hovered, open bool, sw *kit.Sweep) { summary(c, head, hovered, true, open, sw) }, 4, 8, func() {
		box := ui.Scroll(c).MaxHeight(160)
		box.Children(func() {
			ui.Text(c, r.Detail).Selectable().FontSize(textSize(c)).TextColor(p.MutedForeground)
		})
		s.span(box, 0, 0, 0)
	})
}

func markerExplicitLabel(c *ui.Context, m *Marker) string {
	if m == nil {
		return ""
	}
	if s := m.Locales[i18n.Match(c.Locale())]; s != "" {
		return s
	}
	return strings.TrimSpace(m.Label)
}

func markerLabel(c *ui.Context, m *Marker) string {
	if m == nil {
		return ""
	}
	if label := markerExplicitLabel(c, m); label != "" {
		return label
	}
	key := m.FallbackKey
	if key == "" {
		key = "turn_continued"
	}
	return i18n.T(c, key)
}

// markerSummary strips a leading bracketed metadata header (such as
// "[Rework requested for #T-16]") when body text follows and collapses
// whitespace into a single-line preview for collapsed trigger rows.
func markerSummary(detail string) string {
	s := strings.TrimSpace(detail)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") {
		if nl := strings.IndexByte(s, '\n'); nl > 0 {
			head := strings.TrimSpace(s[:nl])
			rest := strings.TrimSpace(s[nl+1:])
			if strings.HasSuffix(head, "]") && rest != "" {
				s = rest
			}
		}
	}
	return strings.Join(strings.Fields(s), " ")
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
		ui.Row(c.Key("marker")).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Row(c.Key("row")).Shrink(0).AlignItems(ui.Center).Gap(6).
				Padding(3, 10).Radius(999).Border(1, p.Border.Alpha(0.55)).Background(p.Foreground.Alpha(0.03)).Children(func() {
				ui.Icon(c.Key("icon"), glyph).FontSize(12).TextColor(glyphTone).Shrink(0)
				ui.Text(c.Key("label"), label).FontSize(size).TextColor(p.MutedForeground).SingleLine()
			})
			ui.Box(c.Key("rule")).Height(1).Grow(1).Background(p.Border.Alpha(0.45))
		})
		return
	}
	// Injected Bot/module guidance rendered in kit.Alert's soft tinted style
	// with Alert's default 14px text sizing and clean in-place expansion.
	accent := p.Primary
	if m.FallbackKey != "turn_origin_module" {
		accent = p.MutedForeground
	}
	card := ui.Row(c.Key("marker")).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Start).
		Padding(10, 12).Radius(p.Radius).FontSize(14).TextColor(p.Foreground).
		Background(p.Background.Mix(accent, 0.05)).InsetShadow(0, 0, 0, 1, accent.Alpha(0.14)).
		Role(ui.RoleStatus)
	expanded := ui.Local(card, "expanded", func() bool { return false })
	chevron := icons.ChevronRight
	if *expanded {
		chevron = icons.ChevronDown
	}
	card.Children(func() {
		ui.Icon(c.Key("icon"), glyph).FontSize(16).TextColor(accent).Margin(2, 0, 0, 0).Shrink(0)
		ui.Column(c.Key("body")).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			head := ui.ButtonBase(c.Key("row")).Label(label).Expanded(*expanded).FillWidth().MinWidth(0).
				Gap(8).Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				OnClick(func() { *expanded = !*expanded })
			head.Children(func() {
				ui.Text(c.Key("label"), label).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(p.Foreground).SingleLine().Ellipsis("…")
				ui.Spacer(c)
				ui.Icon(c.Key("chevron"), chevron).FontSize(14).TextColor(p.MutedForeground).Shrink(0)
			})
			if *expanded {
				ui.Text(c.Key("detail-text"), detail).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(p.Foreground).FillWidth()
			} else if preview != "" {
				prevBtn := ui.ButtonBase(c.Key("preview-btn")).Label(preview).FillWidth().MinWidth(0).
					Justify(ui.Start).Cursor(ui.CursorPointer).OnClick(func() { *expanded = true })
				prevBtn.Children(func() {
					ui.Text(c.Key("preview"), preview).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(p.MutedForeground).FillWidth().MaxLines(2).Ellipsis("…")
				})
			}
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
		ui.Row(c.Key("compaction")).FillWidth().Height(rowHeight(size)).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Height(1).Grow(1).Background(p.Border)
			middle()
			ui.Box(c).Height(1).Grow(1).Background(p.Border)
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
		open := s.opened(id)
		session := s.renderSession
		ui.Column(c.Key(id)).FillWidth().Gap(4).Children(func() {
			rule(func() {
				ui.ButtonBase(c.Key("toggle")).Shrink(0).Expanded(open).Cursor(ui.CursorPointer).TextColor(p.Danger).Children(func() {
					ui.Text(c, label).FontSize(size)
				}).OnClick(func() { s.toggleFor(session, id) })
			})
			if open {
				box := ui.Scroll(c).MaxHeight(160)
				box.Children(func() {
					ui.Text(c, cause).Selectable().FontSize(size).TextColor(p.MutedForeground)
				})
				s.span(box, 0, 0, 0)
			}
		})
	case k.Summary != "":
		rule(func() {
			ui.Icon(c, icons.FileText).FontSize(rowIcon(size)).Shrink(0).TextColor(p.MutedForeground)
			ui.Text(c, label).FontSize(size).Shrink(0).TextColor(p.MutedForeground)
		})
	default:
		tone := p.MutedForeground
		if k.State == CompactionInterrupted {
			tone = p.Danger
		}
		rule(func() {
			if k.State == CompactionRunning || k.State == CompactionQueued {
				kit.Shimmer(c, label, size, p.MutedForeground)
			} else {
				ui.Text(c, label).FontSize(size).Shrink(0).TextColor(tone)
			}
		})
	}
}

func diffBadge(c *ui.Context, added, removed int) {
	p := theme.Of(c)
	size := textSize(c)
	ui.Row(c).Gap(6).Shrink(0).Children(func() {
		if added > 0 || removed == 0 {
			ui.Text(c, fmt.Sprintf("+%d", added)).Font("monospace").FontSize(size).TextColor(p.Success)
		}
		if removed > 0 {
			ui.Text(c, fmt.Sprintf("−%d", removed)).Font("monospace").FontSize(size).TextColor(p.Danger)
		}
	})
}

// changes is the turn's changes card: a FileText tile, "Edited N files" over
// the totals, Undo and Review; then up to three files, each 40 high with its
// directory muted and its counts, Review blocks and Undo showing on hover in
// their place; Show N more toggles the rest.
func (s *State) changes(c *ui.Context, turn string, ch *Changes, actions Actions) {
	p := theme.Of(c)
	if ch == nil || len(ch.Files) == 0 {
		return
	}
	size := textSize(c) // the texts'; the card's tile, rows and buttons keep their sizes
	added, removed := 0, 0
	for _, f := range ch.Files {
		added, removed = added+f.Added, removed+f.Removed
	}
	moreKey := "changes-more-" + turn
	more := s.opened(moreKey)
	session := s.renderSession
	all := ch.Undone[""]
	ui.Column(c.Key("changes")).FillWidth().Radius(p.Radius2xl()).Border(1, p.Border).Background(p.Muted.Alpha(0.2)).Clip().Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Padding(12).Gap(12).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
			ui.Box(c).Size(40, 40).Shrink(0).Radius(p.Radius2xl()).Background(p.MutedForeground.Alpha(0.12)).Center().Children(func() {
				ui.Icon(c, icons.FileText).FontSize(20).TextColor(p.MutedForeground)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, i18n.T(c, "turn_changes_count", "count", len(ch.Files))).FontSize(size)
				diffBadge(c, added, removed)
			})
			undo := i18n.T(c, "turn_changes_undo")
			if all {
				undo = i18n.T(c, "turn_changes_undone")
			}
			kit.GhostLook(c, ui.ButtonBase(c.Key("undo")).Label(undo).Disabled(all), false).Height(28).PaddingX(8).Gap(6).Children(func() {
				ui.Icon(c, icons.Undo).FontSize(14)
				ui.Text(c, undo).FontSize(kit.RowFont)
			}).OnClick(func() { actions.Undo(turn, "") })
			kit.Secondary(c.Key("review"), i18n.T(c, "turn_changes_review")).Height(28).OnClick(func() { actions.Review(turn, "") })
		})
		n := len(ch.Files)
		shown := n
		if !more {
			shown = min(n, previewFiles)
		}
		for i, f := range ch.Files[:shown] {
			row := ui.ButtonBase(c.Key(f.Path)).Label(f.Path).FillWidth().MinWidth(0).Height(40).PaddingX(12).Cursor(ui.CursorPointer)
			kit.Tooltip(c, row, f.Path)
			if i > 0 {
				row.BorderWidth(1, 0, 0, 0).BorderColor(p.Border)
			}
			hovered := row.Hovered() || row.FocusVisible()
			if hovered {
				row.Background(p.ListHover)
			}
			done := all || ch.Undone[f.Path]
			row.Children(func() {
				dir := f.Path[:strings.LastIndexByte(f.Path, '/')+1]
				ui.RichText(c, ui.Span{Text: dir, Color: p.MutedForeground}, ui.Span{Text: f.Path[len(dir):]}).FontSize(size).SingleLine().
					Grow(1).Shrink(1).MinWidth(0)
				ui.Row(c).Width(deltaWidth).Shrink(0).Justify(ui.End).Children(func() {
					if !hovered {
						diffBadge(c, f.Added, f.Removed)
						return
					}
					kit.IconButton(c.Key("hunks"), icons.ListChecks, i18n.T(c, "hunks_review"), 28, false).OnClick(func() { actions.Review(turn, f.Path) })
					label := "turn_changes_undo"
					if done {
						label = "turn_changes_undone"
					}
					kit.IconButton(c.Key("undo"), icons.Undo, i18n.T(c, label), 28, false).Disabled(done).OnClick(func() { actions.Undo(turn, f.Path) })
				})
			}).OnClick(func() {
				// A click reviews the change in the right panel; with the
				// platform modifier the file opens in the system's app.
				if External(c) && s.OpenLink != nil {
					s.follow(c, session, pathLink(f.Path))
					return
				}
				actions.Review(turn, f.Path)
			})
		}
		if n > previewFiles {
			label := i18n.T(c, "turn_changes_more", "count", n-previewFiles)
			if more {
				label = i18n.T(c, "turn_changes_less")
			}
			t := ui.ButtonBase(c.Key("more")).Label(label).Expanded(more).FillWidth().Height(40).PaddingX(12).Gap(8).
				BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Background(p.Muted.Alpha(0.2)).Cursor(ui.CursorPointer).Justify(ui.Start)
			hovered := t.Hovered()
			session := s.renderSession
			t.Children(func() {
				ui.Text(c, label).FontSize(size).TextColor(p.MutedForeground)
				chevron := icons.ChevronRight
				if more {
					chevron = icons.ChevronDown
				}
				ch := ui.Icon(c, chevron).FontSize(caretSize(size)).TextColor(p.MutedForeground)
				if !hovered {
					ch.Opacity(0)
				}
			}).OnClick(func() { s.toggleFor(session, moreKey) })
		}
	})
}

// Cite places the answer's sources: " [n](<uri>)" after the rune at each
// citation's End, in order, and those without an End after the text. The view
// shows the numbers as links.
func Cite(text string, cites []Citation) string {
	if len(cites) == 0 {
		return text
	}
	runes := utf8.RuneCountInString(text)
	at := map[int][]int{} // byte offset → citation numbers
	var order []int
	offset := func(r int) int {
		if r >= runes {
			return len(text)
		}
		n := 0
		for i := range text {
			if n == r {
				return i
			}
			n++
		}
		return len(text)
	}
	for i, ct := range cites {
		pos := len(text)
		if ct.End > 0 {
			pos = offset(ct.End)
		}
		if _, ok := at[pos]; !ok {
			order = append(order, pos)
		}
		at[pos] = append(at[pos], i)
	}
	// Offsets in ascending order.
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && order[j] < order[j-1]; j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	var b strings.Builder
	copied := 0
	for _, pos := range order {
		b.WriteString(text[copied:pos])
		for _, i := range at[pos] {
			uri := strings.NewReplacer("<", "%3C", ">", "%3E", "\\", "%5C", "\n", "%0A", "\r", "%0D").Replace(cites[i].URI)
			fmt.Fprintf(&b, " [%d](<%s>)", i+1, uri)
		}
		copied = pos
	}
	b.WriteString(text[copied:])
	return b.String()
}

// revealKey names the platform's file manager.
func revealKey() string {
	switch runtime.GOOS {
	case "darwin":
		return "files_reveal_finder"
	case "windows":
		return "files_reveal_explorer"
	}
	return "files_reveal_manager"
}
