package preferences

import (
	"maps"
	"reflect"
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// EqualData reports whether two preference snapshots have identical field
// values without reflection allocations on the per-frame preference check.
func EqualData(a, b *Data) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Version == b.Version &&
		a.Notifications == b.Notifications &&
		a.ToastSeconds == b.ToastSeconds &&
		a.Pairing == b.Pairing &&
		equalPtrSlice(a.IrohRelays, b.IrohRelays) &&
		equalDevices(a.Devices, b.Devices) &&
		a.Terminal == b.Terminal &&
		a.Appearance == b.Appearance &&
		equalPtr(a.ColorScheme, b.ColorScheme) &&
		equalCustomBackground(a.CustomBackground, b.CustomBackground) &&
		equalPtr(a.ThemeEffects, b.ThemeEffects) &&
		equalComposer(a.Composer, b.Composer) &&
		equalPtrMap(a.FeaturePins, b.FeaturePins) &&
		equalPtrSlice(a.FeatureOrder, b.FeatureOrder) &&
		equalPtr(a.BrowserPersistent, b.BrowserPersistent) &&
		equalSurfaces(a.Surfaces, b.Surfaces) &&
		equalPtrMap(a.Shortcuts, b.Shortcuts) &&
		equalDictation(a.Dictation, b.Dictation) &&
		equalPins(a.Pins, b.Pins) &&
		equalArtifactDrafts(a.ArtifactDrafts, b.ArtifactDrafts) &&
		equalPtrMap(a.PluginDirectories, b.PluginDirectories) &&
		equalProviderGroups(a.ProviderGroups, b.ProviderGroups) &&
		equalPtr(a.MessageDisplay, b.MessageDisplay) &&
		equalPtr(a.SessionOrder, b.SessionOrder) &&
		equalPtr(a.MessageTextSize, b.MessageTextSize) &&
		equalPtr(a.FilePicker, b.FilePicker) &&
		equalPtr(a.Language, b.Language) &&
		equalPtr(a.UpdateChannel, b.UpdateChannel) &&
		slices.Equal(a.UpdateMirrors, b.UpdateMirrors) &&
		equalPtr(a.WelcomeSeen, b.WelcomeSeen) &&
		a.SidebarMetrics == b.SidebarMetrics &&
		equalPtr(a.ViewZoom, b.ViewZoom) &&
		equalPtr(a.WelcomeCompact, b.WelcomeCompact) &&
		a.LongTaskMode == b.LongTaskMode &&
		equalPtr(a.MessageSendMode, b.MessageSendMode) &&
		equalPtrMap(a.DismissedHints, b.DismissedHints) &&
		a.DemoMode == b.DemoMode &&
		a.TestMode == b.TestMode
}

func equalPtr[T comparable](a, b *T) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func equalCustomBackground(a, b *CustomBackground) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.File == b.File &&
		equalPtr(a.AutoDim, b.AutoDim) &&
		equalPtr(a.Dim, b.Dim) &&
		equalPtr(a.Opacity, b.Opacity)
}

func equalPtrSlice[T comparable](a, b *[]T) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return (*a == nil) == (*b == nil) && slices.Equal(*a, *b)
}

func equalPtrMap[K, V comparable](a, b *map[K]V) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return (*a == nil) == (*b == nil) && maps.Equal(*a, *b)
}

func equalDevices(a, b *map[string]Device) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if (*a == nil) != (*b == nil) {
		return false
	}
	return maps.EqualFunc(*a, *b, func(x, y Device) bool {
		return x.Alias == y.Alias && x.Execution == y.Execution && equalPtr(x.Name, y.Name) && equalPtr(x.Platform, y.Platform)
	})
}

func equalComposer(a, b *Composer) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Mode == b.Mode && a.Permission == b.Permission && a.Team == b.Team && equalModel(a.Model, b.Model)
}

func equalModel(a, b *Model) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Source == b.Source &&
		a.Provider == b.Provider &&
		a.Model == b.Model &&
		equalEffort(a.Effort, b.Effort) &&
		(a.Features == nil) == (b.Features == nil) &&
		maps.Equal(a.Features, b.Features)
}

func equalEffort(a, b protocol.Effort) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Data == nil && b.Data == nil {
		return true
	}
	if a.Data == nil || b.Data == nil {
		return false
	}
	switch x := a.Data.(type) {
	case int32:
		y, ok := b.Data.(int32)
		return ok && x == y
	case *int32:
		y, ok := b.Data.(*int32)
		return ok && equalPtr(x, y)
	default:
		return reflect.DeepEqual(a.Data, b.Data)
	}
}

func equalSurfaces(a, b *Surfaces) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Main == b.Main && equalPtr(a.Sidebar, b.Sidebar) && equalPtr(a.Blur, b.Blur)
}

func equalDictation(a, b *Dictation) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Language == b.Language && equalPtr(a.Microphone, b.Microphone) && equalPtr(a.Model, b.Model)
}

func equalPins(a, b *map[string]Pin) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if (*a == nil) != (*b == nil) {
		return false
	}
	return maps.EqualFunc(*a, *b, func(x, y Pin) bool {
		return x.Pinned == y.Pinned && equalPtr(x.Order, y.Order)
	})
}

func equalArtifactDrafts(a, b *map[string]ArtifactDraft) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if (*a == nil) != (*b == nil) {
		return false
	}
	return maps.EqualFunc(*a, *b, func(x, y ArtifactDraft) bool {
		if x.Form != y.Form || (x.Fields == nil) != (y.Fields == nil) {
			return false
		}
		return slices.EqualFunc(x.Fields, y.Fields, func(fx, fy ArtifactField) bool {
			return fx.Name == fy.Name && (fx.Values == nil) == (fy.Values == nil) && slices.Equal(fx.Values, fy.Values)
		})
	})
}

func equalProviderGroups(a, b []ProviderGroup) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return slices.EqualFunc(a, b, func(x, y ProviderGroup) bool {
		return x.ID == y.ID && (x.Members == nil) == (y.Members == nil) && slices.Equal(x.Members, y.Members)
	})
}
