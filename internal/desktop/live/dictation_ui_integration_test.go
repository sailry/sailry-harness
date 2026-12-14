//go:build integration && sailry_with_onnx && !sailry_no_speech && !sailry_no_onnx

package live

import (
	"context"
	"encoding/binary"
	"fmt"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/speech"
	"github.com/sailry/sailry-harness/internal/speech/capture"
	"github.com/sailry/sailry-harness/internal/speech/models"
)

func stageDictationCapture(t *testing.T, stage func(string)) {
	t.Helper()
	stage(filepath.Join(modelsUIEnvironment(t, "SAILRY_CAPTURE_DIR"), capture.LibraryName()))
}

// fixtureWave reads a mono 16-bit PCM WAVE file.
func fixtureWave(t *testing.T, path string) ([]float32, uint32) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(content) < 12 || string(content[:4]) != "RIFF" || string(content[8:12]) != "WAVE" {
		t.Fatalf("%s is not a WAVE file", path)
	}
	var (
		rate    uint32
		samples []float32
	)
	for offset := 12; offset+8 <= len(content); {
		size := int(binary.LittleEndian.Uint32(content[offset+4:]))
		body := content[offset+8 : min(offset+8+size, len(content))]
		switch string(content[offset : offset+4]) {
		case "fmt ":
			if len(body) < 16 || binary.LittleEndian.Uint16(body) != 1 || binary.LittleEndian.Uint16(body[2:]) != 1 || binary.LittleEndian.Uint16(body[14:]) != 16 {
				t.Fatalf("%s is not mono 16-bit PCM", path)
			}
			rate = binary.LittleEndian.Uint32(body[4:])
		case "data":
			for index := 0; index+2 <= len(body); index += 2 {
				samples = append(samples, float32(int16(binary.LittleEndian.Uint16(body[index:])))/32768)
			}
		}
		offset += 8 + size + size%2
	}
	if rate == 0 || len(samples) == 0 {
		t.Fatalf("%s holds no audio", path)
	}
	return samples, rate
}

// fixtureMicrophone stands for the capture device: it delivers the samples
// the test feeds and nothing else. No system microphone is opened.
type fixtureMicrophone struct {
	mu      sync.Mutex
	rate    uint32
	pending []float32
	opened  int
	stopped int
	closed  int
}

func (m *fixtureMicrophone) feed(samples []float32) {
	m.mu.Lock()
	m.pending = append(m.pending, samples...)
	m.mu.Unlock()
}

func (m *fixtureMicrophone) counts() (opened, stopped, closed, pending int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opened, m.stopped, m.closed, len(m.pending)
}

func (m *fixtureMicrophone) open(*string) (dictationSource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opened++
	return dictationSource{
		rate: m.rate, channels: 1,
		read: func(buffer []float32) int {
			m.mu.Lock()
			defer m.mu.Unlock()
			frames := copy(buffer, m.pending)
			m.pending = m.pending[frames:]
			return frames
		},
		failed: func() bool { return false },
		stop:   func() { m.mu.Lock(); m.stopped++; m.mu.Unlock() },
		close:  func() { m.mu.Lock(); m.closed++; m.mu.Unlock() },
	}, nil
}

// TestDictationUI is the acceptance of Settings › Voice input and of the
// composer's microphone button: the recommended speech model installs from
// the hub into the desktop data directory, Select persists, and a dictation
// prepares, records, transcribes and inserts with the real sherpa-onnx
// recognizer. The microphone is the fixture's.
func TestDictationUI(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Second)
	defer cancel()
	desk := newModelsUIDesk(t, ctx)
	hub := desk.hub
	speechDirectory := modelsUIEnvironment(t, "SAILRY_SPEECH_MODEL_DIR")
	source := protocol.ModelsSource{Hub: protocol.ModelsHubHuggingFace, Repository: modelsUISpeechRepository, Revision: modelsUISpeechRevision}
	files := []string{"model.int8.onnx", "tokens.txt"}
	for _, name := range files {
		hub.add(modelsUIHubKey(source, name), filepath.Join(speechDirectory, name))
	}
	samples, rate := fixtureWave(t, filepath.Join(speechDirectory, "test_wavs", "en.wav"))

	// The stored selection names a model that is not registered, so that
	// the recommended model is not the selected one until Select is used.
	path := filepath.Join(desk.profile, "desktop", "preferences.json")
	unknown := protocol.NewModelID()
	seed := preferences.Open(path)
	seed.Data.Dictation = &preferences.Dictation{Language: preferences.DictationLanguages[0], Model: &unknown}
	if err := seed.Save(); err != nil {
		t.Fatal(err)
	}

	window := desk.open()
	defer func() { window.close() }()
	runtime := window.runtime
	app := runtime.App
	if stored := runtime.Preferences.Data.DictationModel(); stored == nil || *stored != unknown {
		t.Fatalf("the launched window read the speech selection %v", stored)
	}
	data := filepath.Dir(runtime.Preferences.Path)
	// The manager is production's except for its transport, which reaches
	// the hub instead of the network.
	manager, err := models.Open(runtime.ctx, models.Options{Directory: data, Transport: hub, Validate: validateSpeechModel, Changed: runtime.wake})
	if err != nil {
		t.Fatal(err)
	}
	runtime.dictation.manager = manager

	// (1) The page lists the recommended model as not installed.
	const recommended = "SenseVoice INT8"
	showSection(window, settings.Dictation)
	settle(window, "the Voice input page", modelsUIWait, func() bool {
		return shown(window, "No installed models") == 1 && len(app.Settings.Speech) == 1 && !runtime.dictation.page.checking
	})
	if row := app.Settings.Speech[0]; row.ID != "" || row.Status != viewmodel.ModelMissing || app.Settings.SpeechModel != -1 {
		t.Fatalf("the speech rows before installation: %+v, selected %d", app.Settings.Speech, app.Settings.SpeechModel)
	}
	press(window, "Available")
	settle(window, "the recommended speech model", modelsUIWait, func() bool { return shown(window, recommended) == 1 })

	// (2) Install downloads both files from the hub into the desktop data
	// directory, shows a percent and validates with the real recognizer.
	// The graph's first response stops half way, so that the percent holds
	// still to be read; Cancel then ends that download and the second
	// Install resumes it.
	graphKey := modelsUIHubKey(source, files[0])
	graphInfo, err := os.Stat(filepath.Join(speechDirectory, files[0]))
	if err != nil {
		t.Fatal(err)
	}
	hub.stall(graphKey, graphInfo.Size()/2)
	clickRow(window, recommended, "Install")
	hub.awaitStall(graphKey)
	percent := ""
	settle(window, "the speech download's percent", modelsUIWait, func() bool {
		if row := app.Settings.Speech[0]; row.Status == viewmodel.ModelDownloading && row.Percent > 0 && row.Percent < 100 {
			percent = fmt.Sprintf("%.0f%%", row.Percent)
		}
		return percent != "" && shown(window, percent) == 1
	})
	clickRow(window, recommended, "Cancel")
	settle(window, "the cancelled speech download", modelsUIWait, func() bool {
		state, known := manager.RecommendedState()
		_, installable := rowAction(window, recommended, "Install")
		return installable && (!known || state.Status != models.Downloading) && app.Settings.Speech[0].Status == viewmodel.ModelMissing
	})
	hub.stall(graphKey, 0)
	notices := shown(window, "Installed")
	clickRow(window, recommended, "Install")
	toasted := false
	settle(window, "the recommended speech model installs", modelsUIInstallWait, func() bool {
		toasted = toasted || shown(window, "Installed") > notices
		state, known := manager.RecommendedState()
		return known && state.Status == models.Installed && toasted && shown(window, recommended) == 0
	})
	if requests := hub.seen(graphKey); len(requests) != 2 || requests[0].ranged != "" || requests[1].ranged == "" {
		t.Fatalf("the resumed speech download asked %+v", requests)
	}
	for _, name := range files {
		requests := hub.seen(modelsUIHubKey(source, name))
		if len(requests) == 0 || slices.ContainsFunc(requests, func(request modelsUIHubRequest) bool { return request.host != "huggingface.co" }) {
			t.Fatalf("requests for %s = %+v", name, requests)
		}
	}
	installed := map[string]string{}
	if err := filepath.WalkDir(data, func(entry string, info fs.DirEntry, err error) error {
		if err == nil && info.Type().IsRegular() && slices.Contains(files, info.Name()) {
			installed[info.Name()] = entry
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if installed[name] == "" || modelsUIDigest(t, installed[name]) != modelsUIDigest(t, filepath.Join(speechDirectory, name)) {
			t.Fatalf("%s is not installed under %s: %v", name, data, installed)
		}
	}
	t.Logf("step 1 passed: Voice input › Available installed %s into %s; the row showed %s, Cancel stopped the download, the second Install resumed it and ended with the Installed toast", recommended, filepath.Dir(installed[files[0]]), percent)

	// (3) Select stores the recommended model, and a new Runtime shows it.
	press(window, "Installed")
	clickRow(window, recommended, "Select")
	settle(window, "the selection is written to the preferences", modelsUIWait, func() bool {
		_, selected := rowAction(window, recommended, "Selected")
		stored := preferences.Open(path).Data
		return selected && app.Settings.SpeechModel == 0 && stored.Dictation != nil && stored.Dictation.Model == nil
	})
	manager.Wait()
	window.close()
	window = desk.open()
	runtime, app = window.runtime, window.runtime.App
	showSection(window, settings.Dictation)
	settle(window, "the relaunched Voice input page", modelsUIWait, func() bool {
		_, selected := rowAction(window, recommended, "Selected")
		return selected && app.Settings.SpeechModel == 0 && len(app.Settings.Speech) == 1 && app.Settings.Speech[0].Status == viewmodel.ModelInstalled
	})
	if runtime.Preferences.Data.DictationModel() != nil {
		t.Fatalf("the relaunched window selects %v", runtime.Preferences.Data.DictationModel())
	}
	t.Log("step 2 passed: Select stored the recommended model and a new Runtime, with its own manager, verified the files and showed it Selected")

	// (4) The composer's microphone button. The recognizer is the system's;
	// the permission answer and the microphone are the fixture's.
	microphone := &fixtureMicrophone{rate: rate}
	permit := make(chan struct{})
	backend := systemDictation()
	backend.permission = func(ctx context.Context) (bool, error) {
		select {
		case <-permit:
			return true, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	backend.open = microphone.open
	// The system's recognizer runs every decode; the test only notes them.
	var (
		decoding sync.Mutex
		lengths  []int
		heard    []string
	)
	system := backend.recognizer
	backend.recognizer = func(graph, tokens string, language speech.Language) (dictationRecognizer, error) {
		recognizer, err := system(graph, tokens, language)
		if err != nil {
			return recognizer, err
		}
		recognize := recognizer.recognize
		recognizer.recognize = func(audio []float32) (string, error) {
			text, err := recognize(audio)
			decoding.Lock()
			lengths, heard = append(lengths, len(audio)), append(heard, text)
			decoding.Unlock()
			return text, err
		}
		return recognizer, nil
	}
	runtime.dictation.backend = backend
	app.Navigate(shell.ConversationPage)
	comp := app.Composer(desk.session.ID.String())
	dictation := &comp.Dictation
	idle := func() bool { return runtime.dictation.active == nil && dictation.Phase == composer.Idle }
	settle(window, "the composer's microphone button", modelsUIWait, func() bool {
		found := window.named(ui.RoleButton, "Voice input")
		return len(found) == 1 && !found[0].Disabled && idle()
	})

	// A click while the model prepares cancels: nothing is recorded.
	press(window, "Voice input")
	settle(window, "the preparing dictation", modelsUIWait, func() bool {
		return dictation.Phase == composer.PreparingSpeech && len(window.named(ui.RoleButton, "Preparing local speech model")) == 1
	})
	press(window, "Preparing local speech model")
	if dictation.Phase != composer.Idle {
		t.Fatalf("a click while preparing left phase %d", dictation.Phase)
	}
	settle(window, "the cancelled dictation's worker", modelsUIWait, idle)
	if opened, _, _, _ := microphone.counts(); opened != 0 || comp.Draft != "" {
		t.Fatalf("a cancelled preparation opened the microphone %d times and left the draft %q", opened, comp.Draft)
	}
	t.Log("step 3 passed: a click while Preparing cancelled the dictation before the microphone opened")

	// Prepare, record, transcribe, insert.
	close(permit)
	press(window, "Voice input")
	settle(window, "the recording dictation", modelsUIInstallWait, func() bool {
		return dictation.Phase == composer.Recording && len(window.named(ui.RoleButton, "Finish recording")) == 1
	})
	// The first two seconds give a partial transcript; the rest follows.
	head := min(2*int(rate), len(samples))
	microphone.feed(samples[:head])
	settle(window, "a partial transcript in the draft", modelsUIWait, func() bool { return comp.Draft != "" && len(dictation.Levels) > 0 })
	partial := comp.Draft
	if partial == modelsUITranscript {
		t.Fatalf("two seconds of the fixture already gave the whole transcript %q", partial)
	}
	microphone.feed(samples[head:])
	settle(window, "the recorded fixture", modelsUIWait, func() bool {
		_, _, _, pending := microphone.counts()
		return pending == 0
	})
	press(window, "Finish recording")
	// The final decode of the short fixture can end within the click's own
	// frame, so Transcribing is noted when it is seen and not required.
	transcribing := dictation.Phase == composer.Transcribing
	settle(window, "the transcribed dictation", modelsUIWait, idle)
	if comp.Draft != modelsUITranscript {
		t.Fatalf("the draft is %q, want %q; partial %q; visible text: %q", comp.Draft, modelsUITranscript, partial, window.tester.Texts())
	}
	// The recording was finished, not cancelled: the microphone was stopped
	// and the last decode heard the whole fixture.
	decoding.Lock()
	decodes, last, final := len(lengths), lengths[len(lengths)-1], heard[len(heard)-1]
	decoding.Unlock()
	if rate != speech.SampleRate || decodes < 2 || last != len(samples) || final != modelsUITranscript {
		t.Fatalf("%d decodes at %d Hz; the last heard %d of %d samples as %q", decodes, rate, last, len(samples), final)
	}
	settle(window, "the transcript in the composer", modelsUIWait, func() bool {
		return slices.ContainsFunc(window.tester.AccessAll(), func(entry ui.AccessInfo) bool { return entry.Value == modelsUITranscript }) ||
			shown(window, modelsUITranscript) > 0
	})
	if opened, stopped, closed, _ := microphone.counts(); opened != 1 || stopped != 1 || closed != 1 {
		t.Fatalf("the microphone was opened %d, stopped %d and closed %d times", opened, stopped, closed)
	}
	for _, failure := range []string{"Local voice input unavailable", "Transcription failed; retry", "No speech recognized", "Draft changed; voice input stopped"} {
		if shown(window, failure) > 0 {
			t.Fatalf("the dictation toasted %q", failure)
		}
	}
	t.Logf("step 4 passed: the button prepared, recorded %d samples at %d Hz, inserted the partial %q and after %d decodes ended with the exact transcript in the draft (Transcribing seen after the click: %v)", len(samples), rate, partial, decodes, transcribing)

	// Repeating a phrase after a pause is intentional. Neither a preview
	// nor the final decode should replace or duplicate the first phrase.
	comp.Draft = ""
	comp.ReplaceDictation(0, 0, "")
	press(window, "Voice input")
	settle(window, "a second recording", modelsUIWait, func() bool { return dictation.Phase == composer.Recording })
	microphone.feed(samples)
	microphone.feed(make([]float32, rate))
	settle(window, "the first phrase", modelsUIWait, func() bool { return comp.Draft == modelsUITranscript })
	microphone.feed(samples[:head])
	settle(window, "a preview after the first phrase", modelsUIWait, func() bool {
		return strings.HasPrefix(comp.Draft, modelsUITranscript+" ")
	})
	microphone.feed(samples[head:])
	press(window, "Finish recording")
	settle(window, "the second transcript", modelsUIWait, idle)
	if want := modelsUITranscript + " " + modelsUITranscript; comp.Draft != want {
		t.Fatalf("two spoken phrases produced %q, want %q", comp.Draft, want)
	}
}
