//go:build !mygo1

package kit

import "github.com/egoist/mygo/ui"

type preferencesKey struct{}

func localPreferences(c *ui.Context) *Preferences {
	return ui.Local(c.Root(), preferencesKey{}, Preferences{}.withDefaults)
}

func setWindowPreferences(c *ui.Context, p Preferences) { *localPreferences(c) = p }

func preferencesOf(c *ui.Context) Preferences { return *localPreferences(c) }
