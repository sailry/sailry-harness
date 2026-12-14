//go:build sailry_with_onnx && !sailry_no_speech && !sailry_no_onnx

package live

import (
	"errors"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/localmodels/assets"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/speech/models"
)

// Settings › Dictation. Its speech models are the controller's: the
// selected one is the dictation.model preference, and no Node lists,
// registers, installs, cancels, deletes or saves a speech model (a Node
// refuses the speech kind). The controller's manager (internal/speech/
// models) owns the recommended model, the registered ones and their
// downloads under the desktop data directory. The microphone's access and
// the input devices are this machine's too.

// dictationPage is what the page last showed.
type dictationPage struct {
	microphonePage
	checking bool
	statuses map[string]models.Status // by row ID, to toast a download's end
}

// speechModels are the page's speech models and the selected one's index,
// -1 when the selected model is not listed. The recommended model has no
// ID and comes first; it is selected while the preference names none.
// Without a manager it is the only row, not installed.
func speechModels(selected *protocol.ModelID, manager *models.Manager) ([]viewmodel.LocalModel, int) {
	rows := []viewmodel.LocalModel{{
		Status:  viewmodel.ModelMissing,
		Repo:    "csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17",
		Version: "2024-07-17",
		License: "FunASR-1.1",
		Size:    "228.5 MiB",
	}}
	if manager != nil {
		if state, known := manager.RecommendedState(); known {
			rows[0].Status, rows[0].Percent = speechStatus(state)
		}
		for _, entry := range manager.Entries() {
			definition := entry.Record.Definition
			// A registered model can be removed; the recommended one cannot.
			row := viewmodel.LocalModel{ID: entry.Record.ID.String(), Name: definition.Name, Repo: definition.Source.Repository,
				Version: definition.Source.Revision, License: definition.License, Size: modelSize(definition.Assets), Removable: true}
			row.Status, row.Percent = speechStatus(entry.State)
			rows = append(rows, row)
		}
	}
	if selected == nil {
		return rows, 0
	}
	id := selected.String()
	return rows, slices.IndexFunc(rows, func(row viewmodel.LocalModel) bool { return row.ID == id })
}

// speechStatus is a row's state: a failed download can be started again.
func speechStatus(state models.State) (viewmodel.ModelStatus, float64) {
	switch state.Status {
	case models.Downloading:
		return viewmodel.ModelDownloading, float64(state.Progress.Percent)
	case models.Installed:
		return viewmodel.ModelInstalled, 0
	}
	return viewmodel.ModelMissing, 0
}

// speechSelection is the dictation.model preference for a row: none for
// the recommended model, and a registered model's ID otherwise.
func speechSelection(id string) (*protocol.ModelID, bool) {
	if id == "" {
		return nil, true
	}
	model, err := protocol.ParseModelID(id)
	if err != nil {
		return nil, false
	}
	return &model, true
}

// dictationPreferences are the stored dictation choices, created on the
// first one that differs from the defaults.
// selectSpeechModel stores the selected speech model in the desktop
// preferences, which the frame then saves. Only an installed model is
// selected.
func (r *Runtime) selectSpeechModel(id string) {
	root := r.localRuntime()
	selected, valid := speechSelection(id)
	rows, _ := speechModels(nil, root.speechManager())
	index := slices.IndexFunc(rows, func(row viewmodel.LocalModel) bool { return row.ID == id })
	if !valid || index < 0 || rows[index].Status != viewmodel.ModelInstalled {
		root.enqueue(func(c *ui.Context) { kit.Message(c, i18n.T(c, "dictation_model_missing")) })
		return
	}
	if selected == nil && root.Preferences.Data.Dictation == nil {
		return
	}
	root.dictationPreferences().Model = selected
}

// installSpeechModel downloads a speech model on the controller.
func (r *Runtime) installSpeechModel(id string) {
	root := r.localRuntime()
	model, valid := speechSelection(id)
	manager := root.speechManager()
	if !valid || manager == nil {
		root.enqueue(func(c *ui.Context) { root.dictationNotice(c, "dictation_storage") })
		return
	}
	if err := manager.Start(model, nil); err != nil {
		key := dictationKey(err)
		root.enqueue(func(c *ui.Context) { kit.Fail(c, kit.Failed, key, err) })
	}
}

// cancelSpeechModel stops a speech model's download.
func (r *Runtime) cancelSpeechModel(id string) {
	if model, valid := speechSelection(id); valid {
		if manager := r.localRuntime().speechManager(); manager != nil {
			manager.Cancel(model)
		}
	}
}

// speechHeld is the controller's registered model of a hub result: the
// same hub and repository, and the same revision where the result names a
// commit. Of several, an installed one comes before a downloading one, and
// that before a missing one.
func speechHeld(entries []models.Entry, item protocol.ModelsItem) (libraryHolding, bool) {
	var best libraryHolding
	found := false
	for _, entry := range entries {
		source := entry.Record.Definition.Source
		if source.Hub != item.Source.Hub || source.Repository != item.Source.Repository ||
			commitRevision(item.Source.Revision) && source.Revision != item.Source.Revision {
			continue
		}
		held := libraryHolding{id: entry.Record.ID.String(), definition: entry.Record.Definition}
		held.status, held.percent = speechStatus(entry.State)
		if !found || held.status > best.status {
			best, found = held, true
		}
	}
	return best, found
}

// addSpeechModel registers a definition a Node resolved with the
// controller and downloads it. The same source with other files is the
// model_library_conflict toast.
func (r *Runtime) addSpeechModel(definition protocol.ModelsDefinition) {
	root := r.localRuntime()
	fail := func(key string) {
		root.enqueue(func(c *ui.Context) { kit.Toast(c, kit.Failed, i18n.T(c, key)) })
	}
	manager := root.speechManager()
	if manager == nil {
		fail("dictation_storage")
		return
	}
	id, err := manager.Register(definition)
	if err == nil {
		err = manager.Start(&id, nil)
	}
	switch {
	case errors.Is(err, models.ErrConflict):
		fail("model_library_conflict")
	case err != nil:
		fail(dictationKey(err))
	}
}

// deleteSpeechModel removes a registered speech model and its files, after
// the confirmation. Dictation then uses the recommended model where it
// used this one.
func (r *Runtime) deleteSpeechModel(id string) {
	root := r.localRuntime()
	model, valid := speechSelection(id)
	manager := root.speechManager()
	if !valid || model == nil || manager == nil {
		return
	}
	if err := manager.Remove(*model); err != nil {
		key := dictationKey(err)
		root.enqueue(func(c *ui.Context) { kit.Fail(c, kit.Failed, key, err) })
		return
	}
	if selected := root.Preferences.Data.DictationModel(); selected != nil && *selected == *model {
		root.dictationPreferences().Model = nil
	}
	root.enqueue(func(c *ui.Context) { kit.Toast(c, kit.Done, i18n.T(c, "knowledge_deleted")) })
}

// updateSpeechModel looks for a newer version of a registered speech model:
// the controller's local Node resolves its source at its head. A version that
// is installed is "Already up to date"; another is registered and
// downloaded.
func (r *Runtime) updateSpeechModel(id string) {
	root := r.localRuntime()
	manager := root.speechManager()
	owner := root.settingsOwner()
	if manager == nil || owner == nil {
		return
	}
	entries := manager.Entries()
	index := slices.IndexFunc(entries, func(entry models.Entry) bool { return entry.Record.ID.String() == id })
	if index < 0 {
		return
	}
	source := entries[index].Record.Definition.Source
	source.Revision = "HEAD"
	owner.async(func() {
		definition, err := owner.resolveModel(protocol.ModelsKindSpeech, source)
		root.enqueue(func(c *ui.Context) {
			if err != nil {
				owner.reportKeys(c, err, "runtime_failed", "runtime_conflict", "runtime_unknown")
				return
			}
			if slices.ContainsFunc(manager.Entries(), func(entry models.Entry) bool {
				return entry.State.Status == models.Installed && entry.Record.Definition.Source == definition.Source
			}) {
				kit.Message(c, i18n.T(c, "knowledge_up_to_date"))
				return
			}
			root.addSpeechModel(definition)
		})
	})
}

func (r *Runtime) dictationFrame(c *ui.Context) {
	root := r.localRuntime()
	if s := root.dictation.active; s != nil {
		s.checkDraft(c)
	}
	root.speechToasts(c)
	if root.microphoneFrame(c) {
		root.checkSpeechModel()
	}
}

// checkSpeechModel verifies the recommended model's files against their
// pinned hashes, so that the page shows what a dictation would find. A
// registered model's state is the index's.
func (r *Runtime) checkSpeechModel() {
	page := &r.dictation.page
	manager := r.speechManager()
	if manager == nil || page.checking {
		return
	}
	lease, err := manager.Capture(nil)
	if err != nil {
		return
	}
	page.checking = true
	if !r.async(func() {
		ready := lease.Ready()
		lease.Release()
		manager.Observe(nil, ready)
		r.enqueue(func(*ui.Context) { page.checking = false })
	}) {
		lease.Release()
		page.checking = false
	}
}

func speechInstallHint(c *ui.Context, p assets.Progress) string {
	switch p.Phase {
	case assets.Downloading:
		return fmt.Sprintf("%s %.0f%%", i18n.T(c, "installation_downloading"), p.Percent)
	case assets.Validating:
		return i18n.T(c, "installation_validating")
	case assets.Installing:
		return i18n.T(c, "installation_installing")
	default:
		return i18n.T(c, "installation_inspecting")
	}
}

// speechToasts reports the downloads that ended since the last frame:
// installed, or the failure. A cancelled download says nothing.
func (r *Runtime) speechToasts(c *ui.Context) {
	state := &r.dictation
	if state.manager == nil {
		return
	}
	current := map[string]models.State{}
	if recommended, known := state.manager.RecommendedState(); known {
		current[""] = recommended
	}
	for _, entry := range state.manager.Entries() {
		current[entry.Record.ID.String()] = entry.State
	}
	page := &state.page
	// An inline install reports progress and errors through its own composer.
	if s := state.active; s != nil && !s.ended && s.view.Phase == composer.PreparingSpeech {
		id := ""
		if s.model != nil {
			id = s.model.String()
		}
		s.view.Preparation = ""
		if now := current[id]; now.Status == models.Downloading {
			s.view.Preparation = speechInstallHint(c, now.Progress)
		}
		delete(current, id)
	}
	for id, now := range current {
		if page.statuses[id] != models.Downloading || now.Status == models.Downloading {
			continue
		}
		switch now.Status {
		case models.Installed:
			kit.Toast(c, kit.Done, i18n.T(c, "knowledge_installed"))
		case models.Failed:
			kit.Toast(c, kit.Failed, i18n.T(c, dictationKey(now.Err)))
		}
	}
	page.statuses = map[string]models.Status{}
	for id, now := range current {
		page.statuses[id] = now.Status
	}
}

func (r *Runtime) waitSpeechDownloads() {
	if r.dictation.manager != nil {
		// A speech download ends with the context and leaves no partial
		// write behind the closed window.
		r.dictation.manager.Wait()
	}
}

func (d *dictationState) held(item protocol.ModelsItem) (libraryHolding, bool) {
	if d.manager == nil {
		return libraryHolding{}, false
	}
	return speechHeld(d.manager.Entries(), item)
}

func (root *Runtime) projectDictation() {
	state := &root.localModels
	m := root.App.Settings
	if m.ModelActions == nil {
		m.ModelActions = root.modelActions()
	}
	m.Speech, m.SpeechModel = speechModels(root.Preferences.Data.DictationModel(), root.speechManager())
	// The library searches and resolves through the controller's local
	// Node; what it installs and removes is the controller's.
	owner := root.settingsOwner()
	if owner != state.shown {
		m.CloseModelDialogs()
	}
	state.shown = owner
	root.libraryFrame(owner)
}
