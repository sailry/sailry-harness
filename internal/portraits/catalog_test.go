package portraits

import (
	"slices"
	"testing"
)

func TestLegacyAliasResolvesWithoutChangingTheSelectableGallery(t *testing.T) {
	const alias, target = "ow-previous-contact", "ow-bear-red-panda"
	before := Choices()
	if err := RegisterLegacyAlias(alias, target); err != nil {
		t.Fatal(err)
	}
	if err := RegisterLegacyAlias(alias, target); err != nil {
		t.Fatal(err)
	}
	if preset, ok := Lookup(alias); !ok || preset.ID != target || !slices.Equal(before, Choices()) {
		t.Fatalf("alias resolved to %+v, present=%t", preset, ok)
	}
	for _, pair := range [][2]string{{alias, "ow-fox-orange"}, {target, "ow-fox-orange"}, {"ow-other", "ow-invented"}, {"bot-unrecognized", target}} {
		if err := RegisterLegacyAlias(pair[0], pair[1]); err == nil {
			t.Fatalf("accepted invalid alias %q for %q", pair[0], pair[1])
		}
	}
}
