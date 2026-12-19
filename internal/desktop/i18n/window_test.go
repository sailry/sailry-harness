//go:build !mygo1

package i18n

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBindUsesWindowAssembly(t *testing.T) {
	bound := windowTestCatalog()
	var first, second, fallback, sharedCopy string
	a := ui.NewTester(func(c *ui.Context) {
		Bind(c, bound)
		first = T(c, "module_title", "name", "Sailry")
		fallback = T(c, "module_status")
		sharedCopy = T(c, "settings")
	}, 100, 100)
	a.SetLocale("zh-CN")
	b := ui.NewTester(func(c *ui.Context) {
		second = T(c, "module_title", "name", "Sailry")
	}, 100, 100)
	a.Frame()
	b.Frame()
	if first != "Sailry的模块" || fallback != "Ready" || sharedCopy != In("zh-CN", "settings") {
		t.Fatalf("assembled window: title=%q, fallback=%q, shared=%q", first, fallback, sharedCopy)
	}
	if value := In("zh-CN", "module_title"); second != "module_title" || value != "module_title" {
		t.Fatalf("unassembled window: %q, shared lookup: %q", second, value)
	}
	bound = nil
	a.Frame()
	if first != "module_title" {
		t.Fatalf("clearing the assembly retained %q", first)
	}
}
