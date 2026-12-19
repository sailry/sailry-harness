//go:build mygo1

package composer_test

import (
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/uitest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

// Rows of the @ picker come from independent owners: the files, ssh and
// databases pages, the plugins, skills, sessions and agents. Their IDs are
// only unique within their own source, so a files row and a same-named
// plugin can share the bare ID "notes". A row's framework identity covers
// its Source, Kind and ID, so the two never share one state: with a shared
// key the Tester panics on the duplicate, and a running app would leak one
// row's pointer, selection and scrolling to the other.
func TestReferencePickerKeepsSameIDRowsDistinct(t *testing.T) {
	uitest.Parallel(t)
	file := composer.Reference{ID: "notes", Source: "files", Kind: composer.File, Label: "notes", Icon: icons.File}
	plugin := composer.Reference{ID: "notes", Source: "plugins", Kind: composer.Plugin, Label: "Notes plugin", Icon: icons.Puzzle}

	// open draws the composer over the two colliding rows and opens the @
	// picker; reaching a drawn frame already proves the rows took no shared
	// key (the Tester panics on a duplicate).
	open := func(t *testing.T) (*ui.Tester, *composer.State) {
		t.Helper()
		state := composer.New(preview.DemoModel)
		tt := trayOf(state, &owner{}, "en", func() *composer.Context {
			return &composer.Context{References: []composer.Reference{file, plugin}, Activity: composer.Activity{Connected: true}}
		})
		if err := tt.Click(i18n.In("en", "composer")); err != nil {
			t.Fatal(err)
		}
		tt.Type("@")
		tt.Frame()
		return tt, state
	}

	t.Run("both rows show at once", func(t *testing.T) {
		tt, _ := open(t)
		if _, ok := tt.AccessByRole(ui.RoleListItem, "notes"); !ok {
			t.Fatalf("the files row is missing: %q", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleListItem, "Notes plugin"); !ok {
			t.Fatalf("the plugin row is missing: %q", tt.Texts())
		}
		options := 0
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleListItem {
				options++
			}
		}
		if options != 2 {
			t.Fatalf("want two distinct option rows, got %d: %q", options, tt.Texts())
		}
	})

	t.Run("each row is chosen on its own", func(t *testing.T) {
		tt, state := open(t)
		tt.Key(0, ui.KeyEnter) // the selection rests on the first row, the file
		tt.Frame()
		tt.Frame()
		if want := "@notes "; state.Draft != want {
			t.Fatalf("choosing the files row left the draft %q, want %q", state.Draft, want)
		}

		tt, state = open(t)
		tt.Key(0, ui.KeyDown) // move past the files row to the plugin
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if want := "@Notes plugin "; state.Draft != want {
			t.Fatalf("choosing the plugin row left the draft %q, want %q", state.Draft, want)
		}
	})
}

func TestReferencePickerNonContiguousGroupsDoNotCollide(t *testing.T) {
	uitest.Parallel(t)
	refs := []composer.Reference{
		{ID: "context", Kind: composer.Page, Label: "Context", Group: "reference_group_context", Icon: icons.Folder},
		{ID: "skill-1", Kind: composer.Plugin, Label: "Skill", Group: "reference_group_skills", Icon: icons.Puzzle},
		{ID: "tasks", Source: "entity:tasks", Kind: composer.Page, Label: "Tasks", Group: "reference_group_context", Icon: icons.Tasks},
	}
	state := composer.New(preview.DemoModel)
	tt := trayOf(state, &owner{}, "en", func() *composer.Context {
		return &composer.Context{References: refs, Activity: composer.Activity{Connected: true}}
	})
	if err := tt.Click(i18n.In("en", "composer")); err != nil {
		t.Fatal(err)
	}
	tt.Type("@")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "Tasks"); !ok {
		t.Fatalf("tasks row missing after non-contiguous group: %q", tt.Texts())
	}
}

func selectedPickerOption(tt *ui.Tester) (string, bool) {
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleListItem && info.Selected {
			return info.Name, true
		}
	}
	return "", false
}

func TestReferenceAndSlashTriggersWithoutLeadingSpace(t *testing.T) {
	uitest.Parallel(t)
	refs := []composer.Reference{
		{ID: "notes", Source: "files", Kind: composer.File, Label: "notes.md", Icon: icons.File},
		{ID: "guide", Source: "files", Kind: composer.File, Label: "guide.md", Icon: icons.File},
	}
	cmds := []composer.Reference{
		{ID: "review", Kind: composer.Prompt, Label: "/review", Insert: "composer_prompt_review"},
		{ID: "model", Kind: composer.ModelCommand, Label: "/fast", Insert: "fast-model"},
	}
	newComposer := func(t *testing.T) (*ui.Tester, *composer.State) {
		t.Helper()
		state := composer.New(preview.DemoModel)
		tt := trayOf(state, &owner{}, "en", func() *composer.Context {
			return &composer.Context{
				Models:     []composer.Model{{ID: preview.DemoModel}, {ID: "fast-model"}},
				References: refs,
				Commands:   cmds,
				Activity:   composer.Activity{Connected: true},
			}
		})
		if err := tt.Click(i18n.In("en", "composer")); err != nil {
			t.Fatal(err)
		}
		return tt, state
	}

	t.Run("@ immediately after text opens picker and keeps left text", func(t *testing.T) {
		for _, prefix := range []string{"请看", "hello"} {
			tt, state := newComposer(t)
			tt.Type(prefix + "@")
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "notes.md" {
				t.Fatalf("prefix %q: picker did not open on first @ row, got (%q, %v)", prefix, name, ok)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "guide.md" {
				t.Fatalf("prefix %q: Down did not highlight second row, got (%q, %v)", prefix, name, ok)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			tt.Frame()
			if want := prefix + "@guide.md "; state.Draft != want {
				t.Fatalf("prefix %q: draft = %q, want %q", prefix, state.Draft, want)
			}
		}
	})

	t.Run("/ immediately after text opens picker and keeps left text", func(t *testing.T) {
		for _, prefix := range []string{"请看", "hello"} {
			tt, state := newComposer(t)
			tt.Type(prefix + "/")
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "/review" {
				t.Fatalf("prefix %q: picker did not open on first / row, got (%q, %v)", prefix, name, ok)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "/fast" {
				t.Fatalf("prefix %q: Down did not highlight /fast, got (%q, %v)", prefix, name, ok)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			tt.Frame()
			if state.Draft != prefix || state.Model != "fast-model" {
				t.Fatalf("prefix %q: after /fast draft=%q model=%q, want %q and fast-model", prefix, state.Draft, state.Model, prefix)
			}
		}
	})
}

func TestPickerLeadingInsertArrowNavigationAndRightTextPreserved(t *testing.T) {
	uitest.Parallel(t)
	refs := []composer.Reference{
		{ID: "alpha", Source: "files", Kind: composer.File, Label: "alpha.go", Icon: icons.File},
		{ID: "beta", Source: "files", Kind: composer.File, Label: "beta.go", Icon: icons.File},
		{ID: "gamma", Source: "files", Kind: composer.File, Label: "gamma.go", Icon: icons.File},
	}
	cmds := []composer.Reference{
		{ID: "review", Kind: composer.Prompt, Label: "/review", Insert: "composer_prompt_review"},
		{ID: "fast", Kind: composer.ModelCommand, Label: "/fast", Insert: "fast-model"},
		{ID: "model", Kind: composer.Page, Label: "/model", Children: []composer.Reference{
			{ID: "m1", Kind: composer.ModelCommand, Label: "Model One", Insert: "m1"},
			{ID: "m2", Kind: composer.ModelCommand, Label: "Model Two", Insert: "m2"},
		}},
	}
	newComposer := func(t *testing.T) (*ui.Tester, *composer.State) {
		t.Helper()
		state := composer.New(preview.DemoModel)
		tt := trayOf(state, &owner{}, "en", func() *composer.Context {
			return &composer.Context{
				Models:     []composer.Model{{ID: preview.DemoModel}, {ID: "fast-model"}, {ID: "m1"}, {ID: "m2"}},
				References: refs,
				Commands:   cmds,
				Activity:   composer.Activity{Connected: true},
			}
		})
		if err := tt.Click(i18n.In("en", "composer")); err != nil {
			t.Fatal(err)
		}
		return tt, state
	}

	for _, immediate := range []bool{false, true} {
		mode := "after-frame"
		if immediate {
			mode = "immediate-same-frame"
		}
		t.Run("@ inserted at start/"+mode, func(t *testing.T) {
			tt, state := newComposer(t)
			body := "正文内容"
			tt.Type(body)
			tt.Frame()
			for range len([]rune(body)) {
				tt.Key(0, ui.KeyLeft)
			}
			tt.Frame()
			tt.Type("@")
			if !immediate {
				tt.Frame()
				if name, ok := selectedPickerOption(tt); !ok || name != "alpha.go" {
					t.Fatalf("picker did not open on alpha.go, got (%q, %v)", name, ok)
				}
			}
			// Pressing Down must highlight the next candidate, NOT jump the caret to the end.
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "beta.go" {
				t.Fatalf("after Down, selected = (%q, %v), want beta.go", name, ok)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "gamma.go" {
				t.Fatalf("after second Down, selected = (%q, %v), want gamma.go", name, ok)
			}
			tt.Key(0, ui.KeyUp)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "beta.go" {
				t.Fatalf("after Up, selected = (%q, %v), want beta.go", name, ok)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			tt.Frame()
			if want := "@beta.go 正文内容"; state.Draft != want {
				t.Fatalf("draft after choosing @beta.go = %q, want %q", state.Draft, want)
			}
			if name, ok := selectedPickerOption(tt); ok {
				t.Fatalf("picker stayed open on %q after choosing", name)
			}
			// Verify caret is right after "@beta.go " and arrow keys work normally now that the picker is closed.
			tt.Key(0, ui.KeyRight)
			tt.Frame()
			tt.Type("X")
			tt.Frame()
			if want := "@beta.go 正X文内容"; state.Draft != want {
				t.Fatalf("Right arrow after picker closed did not move caret: draft = %q, want %q", state.Draft, want)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			tt.Type("!")
			tt.Frame()
			if want := "@beta.go 正X文内容!"; state.Draft != want {
				t.Fatalf("Down arrow after picker closed did not move caret to end: draft = %q, want %q", state.Draft, want)
			}
		})

		t.Run("/ inserted at start/"+mode, func(t *testing.T) {
			tt, state := newComposer(t)
			body := "正文内容"
			tt.Type(body)
			tt.Frame()
			for range len([]rune(body)) {
				tt.Key(0, ui.KeyLeft)
			}
			tt.Frame()
			tt.Type("/")
			if !immediate {
				tt.Frame()
				if name, ok := selectedPickerOption(tt); !ok || name != "/review" {
					t.Fatalf("slash picker did not open on /review, got (%q, %v)", name, ok)
				}
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "/fast" {
				t.Fatalf("after Down on slash picker, selected = (%q, %v), want /fast", name, ok)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "/model" {
				t.Fatalf("after second Down on slash picker, selected = (%q, %v), want /model", name, ok)
			}
			tt.Key(0, ui.KeyUp)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); !ok || name != "/fast" {
				t.Fatalf("after Up on slash picker, selected = (%q, %v), want /fast", name, ok)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			tt.Frame()
			if state.Draft != body || state.Model != "fast-model" {
				t.Fatalf("after /fast: draft=%q model=%q, want %q and fast-model", state.Draft, state.Model, body)
			}
			if name, ok := selectedPickerOption(tt); ok {
				t.Fatalf("slash picker stayed open on %q after choosing", name)
			}
			// Caret is at 0; verify Right and Down move caret normally after closing.
			tt.Key(0, ui.KeyRight)
			tt.Frame()
			tt.Type("A")
			tt.Frame()
			if want := "正A文内容"; state.Draft != want {
				t.Fatalf("Right arrow after slash picker closed: draft=%q, want %q", state.Draft, want)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			tt.Type("!")
			tt.Frame()
			if want := "正A文内容!"; state.Draft != want {
				t.Fatalf("Down arrow after slash picker closed: draft=%q, want %q", state.Draft, want)
			}
		})
	}

	t.Run("/ subpage and prompt preserve right text", func(t *testing.T) {
		tt, state := newComposer(t)
		tt.Type("保留原文")
		tt.Frame()
		for range 4 {
			tt.Key(0, ui.KeyLeft)
		}
		tt.Frame()
		tt.Type("/")
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		tt.Key(0, ui.KeyEnter) // enter /model subpage
		tt.Frame()
		tt.Frame()
		if name, ok := selectedPickerOption(tt); !ok || name != "Model One" {
			t.Fatalf("/model subpage did not open on Model One, got (%q, %v)", name, ok)
		}
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if name, ok := selectedPickerOption(tt); !ok || name != "Model Two" {
			t.Fatalf("Down in /model subpage did not highlight Model Two, got (%q, %v)", name, ok)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if state.Draft != "保留原文" || state.Model != "m2" {
			t.Fatalf("after /model -> Model Two: draft=%q model=%q, want 保留原文 and m2", state.Draft, state.Model)
		}

		// Now choose Prompt command at start of text.
		tt.Type("/")
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		wantPrompt := i18n.In("en", "composer_prompt_review") + "保留原文"
		if state.Draft != wantPrompt {
			t.Fatalf("after /review prompt: draft=%q, want %q", state.Draft, wantPrompt)
		}
	})

	t.Run("arrow keys move caret across lines after Escape closes @ or / picker", func(t *testing.T) {
		for _, marker := range []string{"@", "/"} {
			tt, state := newComposer(t)
			tt.Type("line1")
			tt.Key(ui.Shift, ui.KeyEnter)
			tt.Type("line2")
			tt.Frame()
			// Move to start of line1.
			tt.Key(0, ui.KeyUp)
			tt.Frame()
			for range 5 {
				tt.Key(0, ui.KeyLeft)
			}
			tt.Frame()
			tt.Type(marker)
			tt.Frame()
			if _, ok := selectedPickerOption(tt); !ok {
				t.Fatalf("marker %q did not open picker", marker)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if name, ok := selectedPickerOption(tt); ok {
				t.Fatalf("marker %q picker stayed open on %q after Escape", marker, name)
			}
			// Down moves to line2, Up returns to line1.
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			tt.Type("Z")
			tt.Frame()
			lines := strings.Split(state.Draft, "\n")
			if len(lines) != 2 || lines[0] != marker+"line1" || !strings.Contains(lines[1], "Z") {
				t.Fatalf("marker %q Down after Escape did not move caret to line2: draft=%q", marker, state.Draft)
			}
			tt.Key(0, ui.KeyUp)
			tt.Frame()
			tt.Type("Y")
			tt.Frame()
			lines = strings.Split(state.Draft, "\n")
			if len(lines) != 2 || !strings.Contains(lines[0], "Y") || !strings.Contains(lines[1], "Z") {
				t.Fatalf("marker %q Up after Escape did not move caret back to line1: draft=%q", marker, state.Draft)
			}
		}
	})

	t.Run("mid-body @ and / without surrounding spaces preserve both sides", func(t *testing.T) {
		tt, state := newComposer(t)
		tt.Type("前文后文")
		tt.Frame()
		tt.Key(0, ui.KeyLeft)
		tt.Key(0, ui.KeyLeft)
		tt.Frame()
		tt.Type("@")
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if name, ok := selectedPickerOption(tt); !ok || name != "beta.go" {
			t.Fatalf("mid-body @ Down selected = (%q, %v), want beta.go", name, ok)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if want := "前文@beta.go 后文"; state.Draft != want {
			t.Fatalf("mid-body @ draft = %q, want %q", state.Draft, want)
		}

		tt, state = newComposer(t)
		tt.Type("前文后文")
		tt.Frame()
		tt.Key(0, ui.KeyLeft)
		tt.Key(0, ui.KeyLeft)
		tt.Frame()
		tt.Type("/")
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if name, ok := selectedPickerOption(tt); !ok || name != "/fast" {
			t.Fatalf("mid-body / Down selected = (%q, %v), want /fast", name, ok)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if state.Draft != "前文后文" || state.Model != "fast-model" {
			t.Fatalf("mid-body / after /fast: draft=%q model=%q, want 前文后文 and fast-model", state.Draft, state.Model)
		}
	})
}

func TestSlashSkillChipAndFullWidthPicker(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New(preview.DemoModel)
	tt := trayOf(state, &owner{}, "en", func() *composer.Context {
		return &composer.Context{
			Models: []composer.Model{{ID: preview.DemoModel}},
			Commands: []composer.Reference{
				{ID: "office:pdf", Kind: composer.Skill, Label: "/PDF", Description: "Read and edit PDF documents", Group: "reference_group_skills", Icon: icons.BookOpen},
			},
			Activity: composer.Activity{Connected: true},
		}
	})
	if err := tt.Click(i18n.In("en", "composer")); err != nil {
		t.Fatal(err)
	}
	tt.Type("/")
	tt.Frame()
	list, ok := tt.AccessByRole(ui.RoleList, i18n.In("en", "composer_commands"))
	if !ok {
		t.Fatalf("slash picker list did not open: %+v", tt.AccessAll())
	}
	if list.Bounds.W <= 460 {
		t.Fatalf("picker width = %.1f, want full composer width (> 460)", list.Bounds.W)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if state.Draft != "/PDF " || len(state.References) != 1 || state.References[0].ID != "office:pdf" || state.References[0].Label != "/PDF" {
		t.Fatalf("choosing /PDF skill left draft=%q refs=%+v", state.Draft, state.References)
	}
	// Moving caret back to the end of /PDF must not re-open the slash picker.
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if _, open := tt.AccessByRole(ui.RoleList, i18n.In("en", "composer_commands")); open {
		t.Fatal("slash picker re-opened on an inserted /PDF chip")
	}
	// Backspace at the end of /PDF deletes the whole chip atomically.
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if state.Draft != " " || len(state.References) != 0 {
		t.Fatalf("backspace on /PDF chip left draft=%q refs=%+v", state.Draft, state.References)
	}
}
