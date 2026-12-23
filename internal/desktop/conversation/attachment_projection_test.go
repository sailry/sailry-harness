package conversation

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type resourceFeed struct {
	feedActions
	revision uint64
	quote    string
	opened   File
}

func (a *resourceFeed) TranscriptResourceRevision() uint64 { return a.revision }
func (a *resourceFeed) Quote(text string)                  { a.quote = text }
func (a *resourceFeed) OpenFile(file File)                 { a.opened = file }

func TestCompletedResourceSelectionDuringStream(t *testing.T) {
	const selected = "Keep this sentence selected"
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 24)))
	defer bitmap.ReleasePixels()
	s := New()
	a := &resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}
	turns := []Turn{
		{ID: "done", User: "Show me", Images: []Image{{ID: "input", Name: "Input image", Width: 32, Height: 24}}, Reply: Reply{Blocks: []Block{
			{Text: selected + "\n\n```go\nvar answer = 42\n```\n\nRead the [guide](guide.md).\n\n![Plot](plot.png)\n\n| Data | Value |\n| --- | --- |\n| Sample | 17 |"},
			{Kind: ImagesBlock, Images: []Image{{ID: "output", Name: "Output image", Source: bitmap}}},
		}}},
		{ID: "stream", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Streaming"}}}},
	}
	var embeds, facts, loads, releases int
	session := &Session{
		Embed: func(_, _, dest, label string, img bool) (Embed, bool) {
			if img && dest == "plot.png" {
				embeds++
				return Embed{Image: &Image{ID: dest, Name: label, Source: bitmap}}, true
			}
			return Embed{}, false
		},
		ResolveImage: func(_ string, im Image) Image {
			if im.ThumbnailFactsOnly() {
				facts++
			} else if im.ID == "input" {
				loads++
				ui.OnCleanup(func() { releases++ })
				im.Source = bitmap
			}
			return im
		},
	}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "session", turns, session, a)
	}, 960, 1100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	line, ok := tt.Find(selected)
	if !ok || facts < 2 || embeds == 0 || !tt.HasText("Sample") || !tt.HasText("Streaming") {
		t.Fatalf("missing mounted content: facts=%d embeds=%d texts=%q", facts, embeds, tt.Texts())
	}
	for _, label := range []string{"Input image", "Output image", "Plot"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, label); !ok {
			t.Fatalf("missing thumbnail %q", label)
		}
	}
	end := ui.Point{X: line.X + line.W - 1, Y: line.Y + line.H/2}
	tt.Press(ui.Point{X: line.X + 1, Y: end.Y}, 0)
	tt.MoveTo(line.Center())
	// Deliver while the pointer is still held. Replacing the row here
	// loses the drag even if the same words come back on the next frame.
	for range 3 {
		a.generation++
		turns[1].Reply.Blocks[0].Text += " step"
		s.UpdateSession("session", turns, session, a)
		tt.Frame()
	}
	tt.MoveTo(end)
	tt.Frame()
	tt.Release(end)
	tt.Frame()
	tt.Frame()
	quote := i18n.In("en", "message_quote")
	if _, ok := tt.AccessByRole(ui.RoleButton, quote); !ok {
		t.Fatal("drag did not create a selection")
	}
	oldEmbeds, oldFacts := embeds, facts
	oldLoads, oldReleases := loads, releases
	if oldLoads <= oldReleases {
		t.Fatal("the visible input thumbnail did not retain a cache reader")
	}
	for i := range 4 {
		s.NotifySession("session")
		tt.Frame()
		// Deliver a new frame rather than relying on the stream-only shortcut.
		next := *session
		next.Usage = &Usage{Tokens: i + 1}
		session = &next
		a.generation++
		turns[0].Images = slices.Clone(turns[0].Images)
		turns[0].Reply.Blocks = slices.Clone(turns[0].Reply.Blocks)
		turns[0].Reply.Blocks[1].Images = slices.Clone(turns[0].Reply.Blocks[1].Images)
		turns[1].Reply.Blocks[0].Text += " delta"
		s.UpdateSession("session", turns, session, a)
		tt.Frame()
		tt.Frame()
		if loads != oldLoads || releases != oldReleases {
			t.Fatalf("thumbnail cache churn: loads %d -> %d, releases %d -> %d", oldLoads, loads, oldReleases, releases)
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, quote); !ok || embeds != oldEmbeds || facts != oldFacts {
			t.Fatalf("update %d: selection=%t embeds=%d/%d facts=%d/%d", i, ok, embeds, oldEmbeds, facts, oldFacts)
		}
	}
	if !tt.HasText(turns[1].Reply.Blocks[0].Text) {
		t.Fatal("sibling stream stopped updating")
	}
	if err := tt.Click(quote); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.Contains(a.quote, selected) {
		t.Fatalf("quote after refresh = %q", a.quote)
	}
}

func TestCompletedResourceInvalidation(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 24)))
	defer bitmap.ReleasePixels()
	s := New()
	a := &resourceFeed{feedActions: feedActions{generation: 1}, revision: 11}
	turns := []Turn{{ID: "done", User: "Attachments", Reply: Reply{Blocks: []Block{
		{Text: "Read [guide](one.md).\n\n![Plot](plot.png)"},
		{Kind: ImagesBlock, Images: []Image{{ID: "photo", Name: "First", Source: bitmap}}},
		{Kind: FilesBlock, Files: []File{{ID: "file", Path: "data.csv", Image: &Image{ID: "preview", Source: bitmap}}}},
	}}}}
	var link string
	name := "Old plot"
	session := &Session{
		Embed: func(_, _, dest, label string, img bool) (Embed, bool) {
			if img {
				return Embed{Image: &Image{ID: dest, Name: name, Source: bitmap}}, true
			}
			return Embed{}, false
		},
		OpenTurnLink: func(_ *ui.Context, _, _, dest string) bool { link = dest; return true },
	}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "session", turns, session, a)
	}, 960, 1100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	refresh := func(want bool) {
		t.Helper()
		checkRowRefresh(t, tt, want, func() { s.UpdateSession("session", turns, session, a) })
	}
	clickLink := func(want string) {
		t.Helper()
		node, ok := tt.AccessByRole(ui.RoleLink, "guide")
		if !ok {
			t.Fatal("missing link")
		}
		tt.ClickAt(node.Bounds.Center())
		tt.Frame()
		if link != want {
			t.Fatalf("link = %q, want %q", link, want)
		}
	}
	refresh(false)
	checkRowRefresh(t, tt, false, func() { s.NotifySession("session") })
	clickLink("one.md")
	blocks := turns[0].Reply.Blocks
	blocks[0].Text = strings.Replace(blocks[0].Text, "one.md", "two.md", 1)
	refresh(true)
	clickLink("two.md")
	// OpenTurnLink always follows the latest frame, even without remounting.
	next := *session
	next.OpenTurnLink = func(_ *ui.Context, _, _, dest string) bool { link = "new:" + dest; return true }
	session = &next
	refresh(false)
	clickLink("new:two.md")
	blocks[1].Images[0].Name = "Later"
	refresh(true)
	if _, ok := tt.AccessByRole(ui.RoleButton, "Later"); !ok {
		t.Fatal("thumbnail did not use the current descriptor")
	}
	replacement := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 24)))
	defer replacement.ReleasePixels()
	blocks[1].Images[0].Source = replacement
	refresh(true)
	blocks[2].Files[0].Image.OriginalRevision = "new"
	refresh(true)
	preview := *blocks[2].Files[0].Image
	blocks[2].Files[0].Image = &preview
	refresh(false)
	blocks[2].Files[0].Path = "info.csv"
	refresh(true)
	if !tt.HasText("info.csv") {
		t.Fatal("file replacement lost")
	}
	name = "New plot"
	a.revision++
	refresh(true)
	if _, ok := tt.AccessByRole(ui.RoleButton, name); !ok {
		t.Fatal("resource revision failed to refresh embed")
	}
	old := a
	a = &resourceFeed{feedActions: old.feedActions, revision: old.revision}
	refresh(true)
	open, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "artifact_open"))
	if !ok {
		t.Fatal("missing file action")
	}
	tt.ClickAt(open.Bounds.Center())
	tt.Frame()
	if old.opened.ID != "" || a.opened.Path != "info.csv" {
		t.Fatal("file action retained stale owner or file")
	}
	s.OpenSearch("session")
	tt.Frame()
	refresh(false)
}

func TestCompletedResourceGuards(t *testing.T) {
	a := &resourceFeed{feedActions: feedActions{generation: 2}, revision: 1}
	m := &sessionMount{slot: "chat", transcriptFrame: transcriptFrame{id: "chat", state: New(), actions: a, session: &Session{}, turns: []Turn{reviewTurn()}}}
	turn := &m.turns[0]
	turn.Images = []Image{{ID: "input", OriginalRevision: "first"}}
	oldThumbnail := &Image{ID: "preview"}
	turn.Reply.Blocks = append(turn.Reply.Blocks, Block{Kind: FilesBlock, Files: []File{{Path: "report", Image: oldThumbnail}}})
	turn.Reply.Citations = []Citation{{URI: "https://example.test/first"}}
	p := m.completedText(0, nil)
	if p == nil {
		t.Fatal("input attachment or citation not projected")
	}
	bound := *turn
	p.bind(&bound)
	last := len(turn.Reply.Blocks) - 1
	if turn.Reply.Blocks[last].Files[0].Image != oldThumbnail {
		t.Fatal("binding overwrote the host's blocks")
	}
	turn.Reply.Blocks[last].Files[0].Image = &Image{ID: "preview"}
	oldThumbnail.ID = "recycled"
	if m.completedText(0, p) != p || bound.Reply.Blocks[last].Files[0].Image.ID != "preview" {
		t.Fatal("equivalent thumbnail replacement retained the host's pointer")
	}
	changed := func(reason string) {
		t.Helper()
		next := m.completedText(0, p)
		if next == nil || next == p {
			t.Fatalf("stale value after %s", reason)
		}
		p = next
	}
	turn.Images[0].OriginalRevision = "later"
	changed("input replacement")
	turn.Reply.Citations[0].URI = "https://example.test/later"
	changed("citation change")
	m.state.setOpen("chat", "user-more-"+turn.ID, true)
	if m.completedText(0, p) != p {
		t.Fatal("user expansion invalidated the answer")
	}
	m.state.anchorsMD = map[string]string{"chat": "section"}
	changed("heading navigation")
	a.revision = 0
	if m.completedText(0, p) != nil {
		t.Fatal("resources retained without a revision")
	}
	a.revision, a.generation = 2, 0
	if m.completedText(0, p) != nil {
		t.Fatal("resources retained without a stable feed")
	}
	a.generation = 3
	turn.Reply.Blocks[1].Text = "```card\n{}\n```"
	if m.completedText(0, p) != nil {
		t.Fatal("custom renderer retained")
	}
}

func TestStandaloneToolResultsSurviveSiblingEdits(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 24, 24)))
	defer bitmap.ReleasePixels()
	s, actions := New(), &previewCardActions{}
	s.Embed = func(_, _, _ string, _ bool) (Embed, bool) { return Embed{}, false }
	session := &Session{}
	blocks := []Block{
		{Kind: ToolsBlock, Calls: []Call{{ID: "inspect", Label: "Inspect", Output: &Output{Images: []Image{{ID: "shot", Source: bitmap}}}}}},
		{Kind: SearchBlock, Sources: []Citation{{URI: "https://example.test/", Title: "Reference"}}},
		{Kind: FilesBlock, Files: []File{{ID: "old", Path: "report.md", Kind: MarkdownFile}}},
	}
	turns := []Turn{{ID: "result", Reply: Reply{Status: Failed, Blocks: blocks}}, {ID: "next", User: "Continue", Reply: Reply{Status: Running, Blocks: []Block{{Text: "Working"}}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, actions)
	}, 960, 1050)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, session, actions) }
	for range 8 {
		turns[1].Reply.Blocks[0].Text += "."
		checkRowRefresh(t, tt, false, update)
		checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
	}
	open := func(want string) {
		t.Helper()
		if err := tt.Click(i18n.In("en", "artifact_open")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if actions.opened != want {
			t.Fatalf("opened %q, want %q", actions.opened, want)
		}
	}
	open("old")
	blocks[2].Files[0].ID = "next"
	checkRowRefresh(t, tt, true, update)
	open("next")
	blocks[0].Calls[0].Output.Images[0].Name = "Changed shot"
	checkRowRefresh(t, tt, true, update)
	checkRowRefresh(t, tt, false, update)
	session.ResolveImage = func(_ string, im Image) Image { return im }
	checkRowRefresh(t, tt, true, update)
}
