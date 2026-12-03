//go:build !darwin

package uitest

import "testing"

// Parallel is a no-op because mygo@v0.10.0/ui mutates shared *ui.Bitmap
// downscale caches without synchronization when concurrent headless ui.Tester
// goroutines draw the same cached portrait or asset at multiple sizes.
func Parallel(*testing.T) {}
