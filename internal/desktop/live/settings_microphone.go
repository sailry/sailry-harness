//go:build !sailry_no_speech

package live

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/audio"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/speech/capture"
)

type microphonePage struct {
	visible    bool
	permission capture.Permission
	asking     bool // a permission request is with the system
	devices    []capture.Device
	listing    bool
	microphone int // the picker's choice as projected
}

func (r *Runtime) dictationPreferences() *preferences.Dictation {
	d := &r.localRuntime().Preferences.Data
	if d.Dictation == nil {
		d.Dictation = &preferences.Dictation{Language: preferences.DictationLanguages[0]}
	}
	return d.Dictation
}

// requestMicrophone asks the system for the microphone. The system shows
// its prompt once; after a refusal only its settings change the answer.
func (r *Runtime) requestMicrophone() {
	root := r.localRuntime()
	page := &root.dictation.page
	if page.asking {
		return
	}
	page.asking = true
	if !root.async(func() {
		granted, err := capture.Request(root.ctx)
		status := capture.Status()
		root.enqueue(func(c *ui.Context) {
			page.asking, page.permission = false, status
			if err != nil || !granted {
				kit.Toast(c, kit.Failed, i18n.T(c, "dictation_permission"))
			}
		})
	}) {
		page.asking = false
	}
}

// microphoneFrame updates device choices and reports entry into Settings.
func (r *Runtime) microphoneFrame(c *ui.Context) bool {
	root := r.localRuntime()
	state := &root.dictation
	page := &state.page
	m := root.App.Settings
	root.checkVoiceInput(c)
	if root.App.Page != shell.SettingsPage || m.Section != settings.Dictation || root.Preferences == nil {
		page.visible = false
		return false
	}
	entering := !page.visible
	if entering {
		page.visible = true
		root.listMicrophones()
	} else if m.Microphone != page.microphone {
		// The picker moved: its first choice is the system default, and
		// the entry of a stored device that is gone keeps that device.
		switch index := m.Microphone - 1; {
		case index < 0:
			if root.Preferences.Data.Dictation != nil {
				root.dictationPreferences().Microphone = nil
			}
		case index < len(page.devices):
			id := page.devices[index].ID
			root.dictationPreferences().Microphone = &id
		}
	}
	// The access is read again on every frame the page shows, so that a
	// change made in the system's settings shows on return.
	if !page.asking {
		page.permission = capture.Status()
	}
	m.MicrophoneGranted = page.permission.Allowed()
	// The stored device that is not listed stays the choice, named as
	// missing, or as loading until the devices are known.
	label := "dictation_device_missing"
	if page.listing {
		label = "dictation_device_loading"
	}
	m.Microphones, m.Microphone = microphoneChoices(page.devices, root.Preferences.Data.DictationMicrophone(), i18n.T(c, label))
	page.microphone = m.Microphone
	return entering
}

// microphoneChoices are the picker's entries after the system default and
// the stored device's place among all of them. A stored device that is not
// listed is a last entry of its own, named absent.
func microphoneChoices(devices []capture.Device, stored *string, absent string) ([]string, int) {
	names := make([]string, 0, len(devices)+1)
	for _, device := range devices {
		names = append(names, device.Name)
	}
	if stored == nil {
		return names, 0
	}
	index := slices.IndexFunc(devices, func(device capture.Device) bool { return device.ID == *stored })
	if index < 0 {
		names, index = append(names, absent), len(names)
	}
	return names, index + 1
}

// listMicrophones reads the input devices off the UI thread. Without the
// capture library the picker offers the system default alone.
func (r *Runtime) listMicrophones() {
	page := &r.dictation.page
	if page.listing {
		return
	}
	page.listing = true
	if !r.async(func() {
		devices, _ := (audio.Microphone{}).Devices()
		r.enqueue(func(*ui.Context) { page.devices, page.listing = devices, false })
	}) {
		page.listing = false
	}
}
