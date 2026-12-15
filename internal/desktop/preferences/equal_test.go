package preferences

import (
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func strPtr(v string) *string   { return &v }
func boolPtr(v bool) *bool      { return &v }
func u8Ptr(v uint8) *uint8      { return &v }
func u16Ptr(v uint16) *uint16   { return &v }
func u64Ptr(v uint64) *uint64   { return &v }
func f32Ptr(v float32) *float32 { return &v }
func i32Ptr(v int32) *int32     { return &v }

func populatedData() Data {
	d := Default()
	d.Pairing = "pair-1"
	relays := []string{"https://relay.example"}
	d.IrohRelays = &relays
	devices := map[string]Device{"node-1": {Name: strPtr("Mac"), Execution: true, Platform: strPtr("darwin")}}
	d.Devices = &devices
	d.ThemeEffects = boolPtr(true)
	d.ColorScheme = strPtr("ocean")
	d.CustomBackground = &CustomBackground{File: "custom-abcdef123456.png", AutoDim: boolPtr(true), Dim: f32Ptr(50), Opacity: f32Ptr(90)}
	d.Composer = &Composer{
		Model: &Model{
			Source:   protocol.NodeID{1},
			Provider: protocol.ProviderID{2},
			Model:    "gpt-5",
			Effort:   protocol.Effort{Kind: "budget", Data: i32Ptr(2048)},
			Features: map[string]string{"search": "on"},
		},
		Mode:       "plan",
		Permission: "project",
		Team:       "team-a",
	}
	featurePins := map[string]bool{"page:files": true}
	d.FeaturePins = &featurePins
	featureOrder := []string{"page:conversation", "page:files"}
	d.FeatureOrder = &featureOrder
	d.BrowserPersistent = boolPtr(true)
	d.Surfaces = &Surfaces{Main: 83.5, Sidebar: f32Ptr(70), Blur: f32Ptr(12)}
	shortcuts := map[string]string{"app.search": "secondary-k"}
	d.Shortcuts = &shortcuts
	modelID := protocol.ModelID{3}
	d.Dictation = &Dictation{Microphone: strPtr("Built-in"), Language: "auto", Model: &modelID}
	pins := map[string]Pin{"abc/1": {Pinned: true, Order: u64Ptr(1)}}
	d.Pins = &pins
	drafts := map[string]ArtifactDraft{"a1": {Form: "f1", Fields: []ArtifactField{{Name: "k", Values: []string{"v"}}}}}
	d.ArtifactDrafts = &drafts
	dirs := map[string]Directory{"pkg": {Digest: "d1", InstallRevision: 2, Path: "/tmp/p"}}
	d.PluginDirectories = &dirs
	d.ProviderGroups = []ProviderGroup{{ID: protocol.RequestID{4}, Members: []ProviderMember{{Node: protocol.NodeID{1}, Provider: protocol.ProviderID{2}}}}}
	d.MessageDisplay = strPtr("compact")
	d.SessionOrder = strPtr("created")
	d.MessageTextSize = u8Ptr(15)
	d.FilePicker = &FilePicker{Grid: true, Hidden: false, LastDirectory: "/work"}
	d.Language = strPtr("zh-CN")
	d.UpdateChannel = strPtr("stable")
	d.UpdateMirrors = []string{"first.example", "second.example"}
	d.WelcomeSeen = boolPtr(true)
	d.SidebarMetrics = true
	d.ViewZoom = u16Ptr(110)
	d.WelcomeCompact = boolPtr(true)
	d.MessageSendMode = strPtr("enter_queue")
	dismissedHints := map[string]bool{"ssh_import": true}
	d.DismissedHints = &dismissedHints
	return d
}

func TestEqualDataMatchesDeepEqualAndAllocatesZero(t *testing.T) {
	base := populatedData()
	clone := protocol.Clone(base)
	if !EqualData(&base, &clone) {
		t.Fatal("EqualData reported cloned preferences as unequal")
	}

	// Verify zero allocations on steady-state equal comparison.
	if allocs := testing.AllocsPerRun(100, func() {
		if !EqualData(&base, &clone) {
			t.Fatal("unexpected mismatch")
		}
	}); allocs != 0 {
		t.Fatalf("EqualData allocs = %v, want 0", allocs)
	}

	// Every field on Data must be covered by EqualData.
	mutations := map[string]func(*Data){
		"Version":           func(d *Data) { d.Version++ },
		"Notifications":     func(d *Data) { d.Notifications[0] = !d.Notifications[0] },
		"ToastSeconds":      func(d *Data) { d.ToastSeconds++ },
		"Pairing":           func(d *Data) { d.Pairing = "other" },
		"IrohRelays":        func(d *Data) { (*d.IrohRelays)[0] = "https://other" },
		"Devices":           func(d *Data) { dev := (*d.Devices)["node-1"]; dev.Name = strPtr("Linux"); (*d.Devices)["node-1"] = dev },
		"Terminal":          func(d *Data) { d.Terminal.FontSize++ },
		"Appearance":        func(d *Data) { d.Appearance.Mode = "dark" },
		"ColorScheme":       func(d *Data) { d.ColorScheme = strPtr("nord") },
		"CustomBackground":  func(d *Data) { d.CustomBackground.Dim = f32Ptr(35) },
		"ThemeEffects":      func(d *Data) { d.ThemeEffects = boolPtr(false) },
		"Composer":          func(d *Data) { d.Composer.Model.Effort = protocol.Effort{Kind: "budget", Data: i32Ptr(4096)} },
		"FeaturePins":       func(d *Data) { (*d.FeaturePins)["page:files"] = false },
		"FeatureOrder":      func(d *Data) { (*d.FeatureOrder)[0] = "page:files" },
		"BrowserPersistent": func(d *Data) { d.BrowserPersistent = boolPtr(false) },
		"Surfaces":          func(d *Data) { d.Surfaces.Blur = f32Ptr(24) },
		"Shortcuts":         func(d *Data) { (*d.Shortcuts)["app.search"] = "secondary-p" },
		"Dictation":         func(d *Data) { d.Dictation.Language = "english" },
		"Pins":              func(d *Data) { pin := (*d.Pins)["abc/1"]; pin.Order = u64Ptr(2); (*d.Pins)["abc/1"] = pin },
		"ArtifactDrafts": func(d *Data) {
			draft := (*d.ArtifactDrafts)["a1"]
			draft.Fields[0].Values[0] = "v2"
			(*d.ArtifactDrafts)["a1"] = draft
		},
		"PluginDirectories": func(d *Data) {
			dir := (*d.PluginDirectories)["pkg"]
			dir.InstallRevision++
			(*d.PluginDirectories)["pkg"] = dir
		},
		"ProviderGroups":  func(d *Data) { d.ProviderGroups[0].Members[0].Provider = protocol.ProviderID{9} },
		"MessageDisplay":  func(d *Data) { d.MessageDisplay = strPtr("detailed") },
		"SessionOrder":    func(d *Data) { d.SessionOrder = strPtr("updated") },
		"MessageTextSize": func(d *Data) { d.MessageTextSize = u8Ptr(16) },
		"FilePicker":      func(d *Data) { d.FilePicker.Hidden = true },
		"Language":        func(d *Data) { d.Language = strPtr("en") },
		"UpdateMirrors":   func(d *Data) { d.UpdateMirrors[0] = "other.example" },
		"UpdateChannel":   func(d *Data) { d.UpdateChannel = strPtr("experience") },
		"WelcomeSeen":     func(d *Data) { d.WelcomeSeen = boolPtr(false) },
		"SidebarMetrics":  func(d *Data) { d.SidebarMetrics = false },
		"ViewZoom":        func(d *Data) { d.ViewZoom = u16Ptr(125) },
		"WelcomeCompact":  func(d *Data) { d.WelcomeCompact = boolPtr(false) },
		"LongTaskMode":    func(d *Data) { d.LongTaskMode = true },
		"MessageSendMode": func(d *Data) { d.MessageSendMode = strPtr("tab_queue") },
		"DismissedHints":  func(d *Data) { (*d.DismissedHints)["ssh_import"] = false },
		"DemoMode":        func(d *Data) { d.DemoMode = true },
		"TestMode":        func(d *Data) { d.TestMode = true },
	}
	typ := reflect.TypeOf(Data{})
	if len(mutations) != typ.NumField() {
		t.Fatalf("EqualData test covers %d fields, Data has %d — update EqualData and this test", len(mutations), typ.NumField())
	}
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		mutate, ok := mutations[name]
		if !ok {
			t.Fatalf("missing EqualData test case for Data.%s", name)
		}
		mutated := protocol.Clone(base)
		mutate(&mutated)
		if EqualData(&base, &mutated) {
			t.Errorf("EqualData missed change to Data.%s", name)
		}
		if reflect.DeepEqual(base, mutated) {
			t.Errorf("mutation for Data.%s did not actually change Data", name)
		}
	}
	mutatedDir := protocol.Clone(base)
	mutatedDir.FilePicker.LastDirectory = "/other"
	if EqualData(&base, &mutatedDir) {
		t.Error("EqualData missed change to Data.FilePicker.LastDirectory")
	}
}
