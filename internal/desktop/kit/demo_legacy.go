//go:build !mygo1

package kit

import "github.com/egoist/mygo/ui"

type demoKey struct{}

func demoOf(c *ui.Context) *bool {
	return ui.Local(c.Root(), demoKey{}, func() bool { return false })
}

// SetDemo records on the window root whether the frame shows demo data.
func SetDemo(c *ui.Context, on bool) {
	if demo := demoOf(c); demo != nil {
		*demo = on
	}
}

// Demo reports whether the window shows demo data.
func Demo(c *ui.Context) bool {
	demo := demoOf(c)
	return demo != nil && *demo
}
