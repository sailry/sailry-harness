// Package assets embeds the gallery cards from the Flutter package for native
// presentation. Both clients ship the same files, and Node needs no bitmaps.
package assets

import "embed"

//go:embed icons/ow-*.png
var portraits embed.FS

// ReadPortrait returns the gallery card for a canonical portrait ID.
func ReadPortrait(id string) ([]byte, error) {
	return portraits.ReadFile("icons/" + id + ".png")
}
