//go:build mygo1

package plugins

import (
	"encoding/json"
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

type nativeKeyCallbacks struct {
	down, up CallbackRef
}

func (mounted *Mounted) keyInput(handler nativeKeyCallbacks) func(ui.InputEvent) bool {
	if mounted.suspended || mounted.closed {
		return nil
	}
	return func(event ui.InputEvent) bool {
		if mounted.suspended || mounted.closed || event.Kind != ui.InputKeyDown && event.Kind != ui.InputKeyUp {
			return false
		}
		data, _ := json.Marshal(map[string]any{
			"key": nativeKeyName(event.Key), "is_held": event.Repeat,
			"modifiers": map[string]bool{"platform": event.Mods&ui.Super != 0, "control": event.Mods&ui.Ctrl != 0,
				"alt": event.Mods&ui.Alt != 0, "shift": event.Mods&ui.Shift != 0},
		})
		// Returning true stops native propagation at this script handler.
		callback := handler.down
		if event.Kind == ui.InputKeyUp {
			callback = handler.up
		}
		if callback.ID == 0 {
			return false
		}
		stopped, err := mounted.dispatch("dispatchInput", callback, data)
		if err != nil {
			mounted.failure = err
			return true
		}
		return stopped == true
	}
}

func nativeKeyName(key ui.Key) string {
	switch key {
	case ui.KeyEscape:
		return "escape"
	case ui.KeyLeft:
		return "left"
	case ui.KeyRight:
		return "right"
	case ui.KeyUp:
		return "up"
	case ui.KeyDown:
		return "down"
	case ui.KeyUnknown:
		return ""
	}
	return strings.ToLower(kit.KeyName(key))
}

func bindPluginKeys(target ui.Element, send func(ui.InputEvent) bool) {
	target.OnKey(func(k ui.KeyEvent) bool {
		return send(ui.InputEvent{Kind: ui.InputKeyDown, Key: k.Key, Mods: k.Mods, Repeat: k.Repeat})
	}).OnKeyUp(func(k ui.KeyEvent) bool {
		return send(ui.InputEvent{Kind: ui.InputKeyUp, Key: k.Key, Mods: k.Mods, Repeat: k.Repeat})
	})
}
func (mounted *Mounted) nativeFocus(_ *moejs.Realm, _ moejs.Value, arguments []moejs.Value) (moejs.Value, error) {
	id := runtimeUint(arguments, 1)
	switch arguments[0].String() {
	case "focus":
		if target := mounted.focusTargets[id]; target.Valid() {
			target.Focus()
		} else {
			mounted.focus.Set(id)
		}
	case "focused":
		return mounted.engine.FromGo(mounted.focusContext != nil && mounted.focusTargets[id].Focused())
	case "release":
		if mounted.focusTargets[id].Focused() {
			mounted.focus.Set(0)
		}
	}
	return moejs.Undefined(), nil
}
