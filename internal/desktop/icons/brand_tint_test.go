package icons

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPluginTint(t *testing.T) {
	white := ui.RGB(255, 255, 255)
	for _, tc := range []struct {
		name   string
		bottom string
		ok     bool
	}{
		{"ailogo:sentry", "#362d59", true},
		{"ailogo:gitlab", "#fc6d26", true},
		{"ailogo:Gitea", "#609926", true},
		{"ailogo:github", "", false},       // no colored mark
		{"ailogo:figma", "", false},        // a mark of several colors
		{"ailogo:sentry-color", "", false}, // a variant asks for itself
		{"phosphor:plug", "", false},
		{"ailogo:no-such-brand", "", false},
	} {
		top, bottom, ink, ok := PluginTint(tc.name)
		if ok != tc.ok {
			t.Errorf("%s: ok %v, want %v", tc.name, ok, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		if bottom != ui.Hex(tc.bottom) || top == bottom || ink != white {
			t.Errorf("%s: tile %v→%v ink %v, want bottom %s under white", tc.name, top, bottom, ink, tc.bottom)
		}
	}
}
