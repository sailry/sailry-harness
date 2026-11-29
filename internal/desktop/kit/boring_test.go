package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The hash matches Boring Avatars' hashCode, so a name draws the avatar the
// source draws for it (values from the source's JavaScript).
func TestBoringHashMatchesSource(t *testing.T) {
	for name, want := range map[string]int64{
		"Explore":                                355504755,
		"Research":                               286251589,
		"许棠":                                     1135656,
		"体验设计组":                                  1506725048,
		"role:7f3a9c":                            572466539,
		"a-very-long-team-identifier-0123456789": 2112716417,
	} {
		if got := boringHash(name); got != want {
			t.Errorf("boringHash(%q) = %d, want %d", name, got, want)
		}
	}
}

// Every generated picture parses whole: MyGo draws all of its elements.
func TestBoringPicturesParse(t *testing.T) {
	ink := func(string) string { return "#000000" }
	for _, dark := range []bool{false, true} {
		colors := boringColors(dark)
		for _, name := range []string{"Explore", "Research", "许棠", "体验设计组", "", "x"} {
			for kind, source := range map[string]string{"beam": beamSVG(name, colors, ink), "bauhaus": bauhausSVG(name, colors)} {
				picture, err := ui.ParseSVG([]byte(source))
				if err != nil {
					t.Fatalf("%s %q: %v\n%s", kind, name, err, source)
				}
				if missing := picture.Unsupported(); len(missing) > 0 {
					t.Errorf("%s %q leaves out %v", kind, name, missing)
				}
				if strings.Contains(source, "NaN") || strings.Contains(source, "Inf") {
					t.Errorf("%s %q has a bad number:\n%s", kind, name, source)
				}
			}
		}
	}
}

// The same name always draws the same picture, and different names differ.
func TestBoringPicturesAreStable(t *testing.T) {
	colors := boringColors(true)
	ink := func(string) string { return "#000000" }
	if beamSVG("Explore", colors, ink) != beamSVG("Explore", colors, ink) {
		t.Fatal("beam is not deterministic")
	}
	if beamSVG("Explore", colors, ink) == beamSVG("Research", colors, ink) {
		t.Fatal("two roles drew the same beam")
	}
	if bauhausSVG("体验设计组", colors) == bauhausSVG("Explore", colors) {
		t.Fatal("two teams drew the same bauhaus")
	}
}
