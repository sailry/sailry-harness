package uitest

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// CheckSignals checks the whole lifetime of the window, including its first mount.
func CheckSignals(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StoreWrites())+len(tt.StaticEffects()) != 0 {
		t.Errorf("untracked=%v owned writes=%v store writes=%v static effects=%v", tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects())
	}
}
