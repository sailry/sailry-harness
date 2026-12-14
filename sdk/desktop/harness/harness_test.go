//go:build !sailry_no_bot

package harness_test

import (
	"testing"

	"github.com/sailry/sailry-harness/sdk/desktop"
	"github.com/sailry/sailry-harness/sdk/desktop/bot"
	"github.com/sailry/sailry-harness/sdk/desktop/harness"
)

func TestSupplementalModules(t *testing.T) {
	base := desktop.Assemble(harness.SupplementalModules()...)
	if base.DefaultPage != "" {
		t.Fatalf("unexpected default page: %s", base.DefaultPage)
	}
	for _, page := range base.WorkspacePages {
		if page.Page == bot.PageID {
			t.Fatal("supplemental modules installed Bot")
		}
	}
	modules := append([]desktop.Module{bot.Register()}, harness.SupplementalModules()...)
	got, want := desktop.Assemble(modules...), harness.Assembly()
	if want.DefaultPage != bot.PageID || len(want.WorkspacePages) == 0 || want.WorkspacePages[0].Page != bot.PageID {
		t.Fatal("Bot must be the default and first page")
	}
	if len(got.WorkspacePages) != len(want.WorkspacePages) {
		t.Fatalf("got %d pages, want %d", len(got.WorkspacePages), len(want.WorkspacePages))
	}
	for i, page := range got.WorkspacePages {
		if page.Page != want.WorkspacePages[i].Page {
			t.Errorf("page %d: got %s, want %s", i, page.Page, want.WorkspacePages[i].Page)
		}
	}
}
