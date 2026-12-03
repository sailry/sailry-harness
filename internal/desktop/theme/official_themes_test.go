package theme

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOfficialThemePackagesDecodeStrictly(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..", "themes")
	if _, err := os.Stat(filepath.Join(root, "catalog.json")); err != nil {
		t.Skip("official themes checkout not present")
	}
	for _, id := range []string{"great-sage", "holographic-rhythm", "ink-dragon"} {
		snap, err := ReadSnapshot(t.Context(), filepath.Join(root, id))
		if err != nil {
			t.Fatalf("%s failed strict ReadSnapshot: %v", id, err)
		}
		if snap.Package == nil || snap.Package.ID != id {
			t.Fatalf("%s decoded unexpected package: %+v", id, snap.Package)
		}
	}
}
