package kit

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSharedControlCatalog(t *testing.T) {
	icon, color := ui.NewSignal("folder"), ui.NewSignal("indigo")
	mounts, diagrams := 0, 0
	tt := uitest.Fast(func(c *ui.Context) {
		mounts++
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.Light)
		ui.Column().Children(func() {
			AppearancePicker(c, icon, color, false)
			SidebarGroup{Key: "projects", TitleKey: "projects", Count: 1, AddProject: func() {}}.Draw(c, func() {
				SidebarProjectRow{Key: "sample", Title: "Sample"}.Draw(c, nil)
			})
			ui.Dynamic(func() {
				diagrams++
				Mermaid(c, mermaidBox(c), "flowchart LR\n One --> Two", "Example", RowFont, nil)
			})
		})
	}, 600, 650, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	if _, ok := tt.AccessByRole(ui.RoleImage, "Example"); !ok {
		t.Fatal("diagram did not mount")
	}
	for _, lang := range []string{"zh-CN", "en"} {
		tt.SetLocale(lang)
		tt.Frame()
		heading := i18n.In(lang, "projects")
		if _, ok := tt.Find(heading + " 1"); !ok || !tt.HasExactText(heading) {
			t.Errorf("missing group heading in %s", lang)
		}
		for _, key := range []string{"project_add", "project_icon_folder", "project_appearance"} {
			if _, ok := tt.Find(i18n.In(lang, key)); !ok {
				t.Errorf("missing %s in %s", key, lang)
			}
		}
	}
	if err := tt.Click(i18n.In("en", "project_appearance")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.SetLocale("zh-CN")
	tt.Frame()
	for _, key := range []string{"project_color_indigo", "project_icon_terminal"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("zh-CN", key)); !ok {
			t.Errorf("picker lost %s", key)
		}
	}
	if mounts != 1 || diagrams != 1 {
		t.Errorf("locale changes mounted the controls %d times and diagram %d times", mounts, diagrams)
	}
}

func TestSharedControlViewerCatalog(t *testing.T) {
	var v Viewer[string]
	v.Show([]string{"one", "two"}, 0)
	photo := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	loads := 0
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.Light)
		ImageViewer(c, &v, func(name string) ViewerItem {
			loads++
			return ViewerItem{Source: photo, Name: name}
		}, nil)
	}, 800, 600, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	for _, lang := range []string{"en", "zh-CN", "en"} {
		tt.SetLocale(lang)
		tt.Advance(time.Second)
		for _, key := range []string{"chat_image_zoom_in", "chat_image_next"} {
			if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In(lang, key)); !ok {
				t.Errorf("missing %s in %s", key, lang)
			}
		}
	}
	button, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "chat_image_zoom_in"))
	if !ok {
		t.Fatal("missing zoom button after locale change")
	}
	tt.MoveTo(button.Bounds.Center())
	tt.Advance(time.Second)
	if !tt.HasExactText(i18n.In("en", "chat_image_zoom_in")) {
		t.Errorf("missing translated tooltip: %q", tt.Texts())
	}
	if loads != 1 {
		t.Errorf("locale changes loaded the picture %d times", loads)
	}
}
