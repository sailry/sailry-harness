package mobile

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func modeObject(t *testing.T, value any) Object {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var out Object
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestModeSelectionPreservesSession(t *testing.T) {
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider = protocol.NewProviderID()
	cfg.Mode, cfg.Permission = protocol.WorkModeCode, protocol.PermissionAsk
	cfg.Features["speed"] = "fast"
	source := modeObject(t, cfg)
	// A plugin may store values that exceed the precision of a JSON float.
	const revision = json.Number("9007199254740993")
	ObjectAt(source, "options")["reviewer"] = Object{"revision": revision}

	mode := client.ConversationMode{
		Package:     protocol.PluginReference{Name: "reviewer"},
		Declaration: protocol.DefaultPluginModesDeclaration(),
		Enabled:     true,
	}
	mode.Declaration.ID, mode.Declaration.Option = "review", "mode"
	modes := []Object{modeObject(t, mode)}
	key := mode.Key()
	expect := func(config Object, decl []Object, want string, choices ...string) {
		t.Helper()
		got, offered, err := ModeChoices(config, decl)
		if err != nil || got != want || !slices.Equal(offered, choices) {
			t.Fatalf("mode %q, choices %v, err %v, want %q %v", got, offered, err, want, choices)
		}
	}
	selectMode := func(config Object, key, base string) Object {
		t.Helper()
		selected, err := ChooseMode(config, modes, key)
		if err != nil {
			t.Fatal(err)
		}
		if selected["mode"] != base || selected["permission"] != source["permission"] || ObjectAt(selected, "features")["speed"] != "fast" || ObjectAt(ObjectAt(selected, "options"), "reviewer")["revision"] != revision {
			t.Fatalf("lost mode, permissions or options: %#v", selected)
		}
		return selected
	}
	expect(source, nil, "code")
	expect(source, modes, "code", key)
	review := selectMode(source, key, "plan")
	expect(review, modes, key, key)
	expect(source, modes, "code", key)
	modes[0]["enabled"] = false
	expect(review, modes, key, key)
	expect(source, modes, "code")
	if _, err := ChooseMode(source, modes, key); err == nil {
		t.Fatal("disabled mode was selectable")
	}
	base := selectMode(review, "code", "code")
	expect(base, modes, "code")
	expect(review, modes, key, key)
	modes[0]["enabled"] = true
	ObjectAt(ObjectAt(modes[0], "declaration"), "permissions")["write"] = true
	expect(selectMode(source, key, "code"), modes, key, key)
	if _, err := ChooseMode(source, modes, "missing/review"); err == nil {
		t.Fatal("unknown mode was selectable")
	}
	if _, _, err := ModeChoices(source, []Object{{"declaration": false}}); err == nil {
		t.Fatal("malformed mode was offered")
	}
}
