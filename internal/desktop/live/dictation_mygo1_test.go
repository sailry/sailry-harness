//go:build sailry_with_onnx && !sailry_no_speech && !sailry_no_onnx && mygo1

package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/speech"
	"github.com/sailry/sailry-harness/internal/speech/capture"
	"github.com/sailry/sailry-harness/internal/speech/models"
)

// dictationFake is the microphone and the recognizer of a test: the frames
// the test feeds, and decodes the test may hold.
type dictationFake struct {
	mu        sync.Mutex
	granted   bool
	permit    chan struct{} // closed to let the permission answer
	stubborn  bool          // the permission ignores a cancellation
	opening   error
	loading   error
	pending   int
	amplitude float32
	broken    bool
	stopped   int
	closed    int
	released  int
	decodes   [][]float32
	decode    func(audio []float32) (string, error)
}

func (f *dictationFake) feed(frames int) {
	f.mu.Lock()
	f.pending += frames
	f.mu.Unlock()
}

func (f *dictationFake) count(read func() int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return read()
}

func (f *dictationFake) backend() dictationBackend {
	return dictationBackend{
		permission: func(ctx context.Context) (bool, error) {
			f.mu.Lock()
			permit, stubborn, granted := f.permit, f.stubborn, f.granted
			f.mu.Unlock()
			if permit != nil {
				if stubborn {
					<-permit
				} else {
					select {
					case <-permit:
					case <-ctx.Done():
						return false, ctx.Err()
					}
				}
			}
			return granted, nil
		},
		recognizer: func(string, string, speech.Language) (dictationRecognizer, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.loading != nil {
				return dictationRecognizer{}, f.loading
			}
			return dictationRecognizer{
				recognize: func(audio []float32) (string, error) {
					f.mu.Lock()
					f.decodes = append(f.decodes, slices.Clone(audio))
					decode := f.decode
					f.mu.Unlock()
					return decode(audio)
				},
				close: func() { f.mu.Lock(); f.released++; f.mu.Unlock() },
			}, nil
		},
		open: func(*string) (dictationSource, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.opening != nil {
				return dictationSource{}, f.opening
			}
			return dictationSource{
				rate: 32_000, channels: 2,
				read: func(buffer []float32) int {
					f.mu.Lock()
					defer f.mu.Unlock()
					frames := min(f.pending, len(buffer)/2)
					for index := range frames * 2 {
						buffer[index] = f.amplitude
					}
					f.pending -= frames
					return frames
				},
				failed: func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.broken },
				stop:   func() { f.mu.Lock(); f.stopped++; f.mu.Unlock() },
				close:  func() { f.mu.Lock(); f.closed++; f.mu.Unlock() },
			}, nil
		},
	}
}

// checkDictation walks the composer's voice input through preparing,
// recording, transcribing and the insertion, cancels it in each state and
// fails it at each step, with a fake microphone and recognizer.
func checkDictation(t *testing.T) {
	// The worker polls the microphone and spaces its partial transcripts on
	// the clock; the bubble's clock runs them without waiting.
	synctest.Test(t, walkDictation)
	t.Run("close waits for a download", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			var ended atomic.Bool
			manager, err := models.Open(ctx, models.Options{Directory: t.TempDir(), Transport: roundTrip(func(request *http.Request) (*http.Response, error) {
				<-request.Context().Done()
				time.Sleep(time.Second) // the download's unwinding, on the bubble's clock
				ended.Store(true)
				return nil, request.Context().Err()
			})})
			if err != nil {
				t.Fatal(err)
			}
			closing := &Runtime{ctx: ctx, cancel: cancel, App: shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})}
			closing.dictation.manager = manager
			if err := manager.Start(nil, nil); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if err := closing.Close(); err != nil || !ended.Load() {
				t.Fatalf("Close returned %v before the download ended (%v)", err, ended.Load())
			}
		})
	})
}

func walkDictation(t *testing.T) {
	node := protocol.NodeID{7}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = node
	controller := client.New(&conversationTestTransport{snapshot: snapshot})
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	const draft = "draft/dictation"
	cv := &viewmodel.Conversation{ID: draft, Node: node.String()}
	data := &viewmodel.Data{
		Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{{ID: node.String(), Local: true}}},
		Projects:  []*viewmodel.Project{{ID: "project", Host: node.String(), Conversations: []*viewmodel.Conversation{cv}}},
	}

	// An installed registered model stands for the downloaded one: the
	// recommended model's pinned files are too large for a test.
	directory := filepath.Join(t.TempDir(), "desktop")
	id := protocol.NewModelID()
	source := protocol.ModelsSource{Hub: protocol.ModelsHubHuggingFace, Repository: "org/voice", Revision: "0123456789abcdef0123456789abcdef01234567"}
	installed := models.Record{ID: id, Installed: true, Definition: protocol.ModelsDefinition{
		Source: source, Name: "Voice", License: "mit", Format: protocol.ModelsFormat{Kind: "sense_voice", Data: &protocol.ModelsFormatSenseVoicePayload{}}}}
	if err := os.MkdirAll(filepath.Join(directory, "models", "speech", id.String()), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"model.onnx", "tokens.txt"} {
		content := []byte("fixture " + name)
		sum := sha256.Sum256(content)
		installed.Definition.Assets = append(installed.Definition.Assets, protocol.ModelsAsset{Source: source, Path: name, Name: name, Bytes: uint64(len(content)), Sha256: hex.EncodeToString(sum[:])})
		if err := os.WriteFile(filepath.Join(directory, "models", "speech", id.String(), name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	index, err := json.Marshal([]models.Record{installed})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "models", "speech.json"), index, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	r := &Runtime{ctx: ctx, cancel: cancel, controller: controller, App: shell.NewLive(data),
		Preferences: preferences.Open(filepath.Join(directory, "preferences.json"))}
	defer func() { cancel(); r.workers.Wait() }()
	r.Preferences.Data.Dictation = &preferences.Dictation{Language: "english", Model: &id}
	fake := &dictationFake{granted: true, amplitude: 0.1}
	r.dictation.backend = fake.backend()
	state := &r.dictation

	var (
		c      *ui.Context
		toasts []string
		click  func() // a click, which runs inside a frame as in the window
	)
	tester := uitest.New(func(view *ui.Context) {
		ui.ToastViewportBase(func(ui.Element) {}, func(toast ui.ToastParts) {
			toasts = append(toasts, toast.Title)
			ui.OnCleanup(func() {
				if i := slices.Index(toasts, toast.Title); i >= 0 {
					toasts = slices.Delete(toasts, i, i+1)
				}
			})
		})
		ui.OnFrame(func(ui.Frame) bool {
			c = view
			if click != nil {
				click()
				click = nil
			}
			drainRuntimeQueue(r, view)
			r.dictationFrame(view)
			return true
		})
	}, 640, 400, 1, "en", ui.TesterOptions{})
	t.Cleanup(tester.Close)
	tester.Frame()
	await := func(what string, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for tester.Frame(); !done(); tester.Frame() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	told := func(key string) bool { tester.Frame(); return slices.Contains(toasts, i18n.In("en", key)) }
	comp := composer.New("model")
	d := &comp.Dictation
	dictate := func(command composer.DictationCommand) {
		click = func() { (&conversationActions{r: r, c: c, cv: cv, comp: comp}).Dictate(d, command) }
		tester.Frame()
	}
	idle := func() bool { return state.active == nil && d.Phase == composer.Idle }
	start := func() {
		t.Helper()
		dictate(composer.StartDictation)
		if d.Phase != composer.PreparingSpeech || state.active == nil {
			t.Fatalf("started dictation is in phase %d", d.Phase)
		}
	}
	record := func() {
		t.Helper()
		start()
		await("recording", func() bool { return d.Phase == composer.Recording })
	}
	reset := func() {
		fake.mu.Lock()
		fake.granted, fake.permit, fake.stubborn, fake.opening, fake.loading = true, nil, false, nil, nil
		fake.pending, fake.amplitude, fake.broken, fake.decodes = 0, 0.1, false, nil
		fake.stopped, fake.closed, fake.released = 0, 0, 0
		fake.decode = func([]float32) (string, error) { return "", nil }
		fake.mu.Unlock()
		comp.Draft = ""
		comp.ReplaceDictation(0, 0, "")
	}

	// Prepare, record, transcribe, insert. The transcript goes to the
	// caret; each later hypothesis replaces the one before it.
	reset()
	comp.Draft = "Say  now"
	comp.ReplaceDictation(4, 4, "")
	permit := make(chan struct{})
	fake.permit = permit
	fake.decode = func(audio []float32) (string, error) { return "one", nil }
	start()
	dictate(composer.StartDictation)
	if d.Phase != composer.PreparingSpeech || fake.count(func() int { return fake.closed }) != 0 {
		t.Fatal("a second click while preparing started again")
	}
	close(permit)
	await("recording", func() bool { return d.Phase == composer.Recording })
	fake.feed(32_000)
	await("levels", func() bool { return len(d.Levels) > 0 })
	if level := d.Levels[len(d.Levels)-1]; level < 0.6 || level > 0.7 {
		t.Fatalf("level of a 0.1 signal = %v", level)
	}
	await("partial transcript", func() bool { return comp.Draft == "Say one now" })
	final := make(chan struct{})
	fake.mu.Lock()
	fake.decode = func([]float32) (string, error) { <-final; return "one two three", nil }
	fake.mu.Unlock()
	fake.feed(16_000)
	await("the fed audio", func() bool { return fake.count(func() int { return fake.pending }) == 0 })
	dictate(composer.FinishDictation)
	if d.Phase != composer.Transcribing || d.Levels != nil {
		t.Fatalf("finished recording is in phase %d", d.Phase)
	}
	await("final decode", func() bool { return fake.count(func() int { return len(fake.decodes) }) == 2 })
	if d.Phase != composer.Transcribing || comp.Draft != "Say one now" {
		t.Fatalf("while transcribing: phase %d, draft %q", d.Phase, comp.Draft)
	}
	close(final)
	await("idle", idle)
	if comp.Draft != "Say one two three now" || comp.DictationCaret() != 17 {
		t.Fatalf("draft = %q, caret %d", comp.Draft, comp.DictationCaret())
	}
	// 48 000 stereo frames at 32 kHz are 1.5 s of mono audio at 16 kHz.
	if last := fake.decodes[1]; len(last) != 24_000 || last[0] != 0.1 || last[len(last)-1] != 0.1 {
		t.Fatalf("final decode saw %d samples", len(last))
	}
	if fake.stopped != 1 || fake.closed != 1 || fake.released != 1 || len(toasts) != 0 {
		t.Fatalf("stopped %d, closed %d, recognizer closed %d, toasts %v", fake.stopped, fake.closed, fake.released, toasts)
	}

	// A slow preview must not block the recorder or survive a switch away.
	reset()
	wait := make(chan struct{})
	fake.decode = func([]float32) (string, error) { <-wait; return "late", nil }
	record()
	fake.feed(32_000)
	await("preview in flight", func() bool { return fake.count(func() int { return len(fake.decodes) }) == 1 })
	fake.feed(96_000)
	await("microphone drained while decoding", func() bool { return fake.count(func() int { return fake.pending }) == 0 })
	r.App.Navigate(shell.SettingsPage)
	await("microphone closed on navigation", func() bool { return fake.count(func() int { return fake.closed }) == 1 })
	close(wait)
	await("released after navigation", idle)
	if comp.Draft != "" {
		t.Fatalf("a late preview wrote %q after leaving the composer", comp.Draft)
	}
	r.App.Navigate(shell.ConversationPage)

	// Cancel while preparing. The worker still holds the model until it
	// returns, and another dictation is refused meanwhile.
	reset()
	permit = make(chan struct{})
	fake.permit, fake.stubborn = permit, true
	start()
	// The worker is asking for the permission before the cancellation: one
	// cancelled before it ran would return at once and release the model.
	synctest.Wait()
	tester.Frame()
	synctest.Wait()
	dictate(composer.CancelDictation)
	if d.Phase != composer.Idle || state.active == nil {
		t.Fatal("cancelling while preparing left the button busy or released the owner early")
	}
	dictate(composer.StartDictation)
	if d.Phase != composer.Idle || !told("dictation_busy") {
		t.Fatalf("a dictation started over a running worker: %v", toasts)
	}
	if err := state.manager.Remove(id); !errors.Is(err, models.ErrBusy) {
		t.Fatalf("removing the model of a running worker: %v", err)
	}
	close(permit)
	await("idle", idle)
	if comp.Draft != "" || fake.closed != 0 {
		t.Fatal("a cancelled preparation recorded")
	}

	// Cancel while recording.
	reset()
	fake.decode = func([]float32) (string, error) { return "never", nil }
	record()
	fake.feed(3_200)
	await("levels", func() bool { return len(d.Levels) > 0 })
	dictate(composer.CancelDictation)
	if d.Phase != composer.Idle || d.Levels != nil {
		t.Fatal("cancelling a recording left the meter")
	}
	await("idle", idle)
	if comp.Draft != "" || fake.closed != 1 || fake.released != 1 || len(fake.decodes) != 0 {
		t.Fatalf("cancelled recording: draft %q, closed %d, decodes %d", comp.Draft, fake.closed, len(fake.decodes))
	}

	// Cancel while transcribing: the late transcript is dropped.
	reset()
	final = make(chan struct{})
	fake.decode = func([]float32) (string, error) { <-final; return "late", nil }
	record()
	fake.feed(6_400)
	await("the fed audio", func() bool { return fake.count(func() int { return fake.pending }) == 0 })
	dictate(composer.FinishDictation)
	await("final decode", func() bool { return fake.count(func() int { return len(fake.decodes) }) == 1 })
	dictate(composer.CancelDictation)
	if d.Phase != composer.Idle || state.active == nil {
		t.Fatal("cancelling a transcription")
	}
	close(final)
	await("idle", idle)
	if comp.Draft != "" {
		t.Fatalf("a cancelled transcript was inserted: %q", comp.Draft)
	}

	// Pauses seal spoken phrases, including intentional repetitions. A
	// final decode with no new samples must not rewrite a moved caret.
	reset()
	comp.Draft = "好🙂!"
	comp.ReplaceDictation(2, 2, "")
	fake.decode = func(audio []float32) (string, error) {
		if len(audio) > 2*speech.SampleRate {
			return "overwrote both", nil
		}
		return "你好。", nil
	}
	record()
	fake.feed(32_000)
	await("first phrase", func() bool { return comp.Draft == "好🙂你好。!" })
	fake.mu.Lock()
	fake.amplitude = 0
	fake.mu.Unlock()
	fake.feed(32_000)
	await("pause", func() bool { return fake.count(func() int { return len(fake.decodes) }) == 2 })
	fake.mu.Lock()
	fake.amplitude = 0.1
	fake.mu.Unlock()
	fake.feed(32_000)
	await("second phrase", func() bool { return comp.Draft == "好🙂你好。你好。!" })
	comp.ReplaceDictation(1, 1, "")
	dictate(composer.FinishDictation)
	await("two phrases complete", idle)
	if comp.DictationCaret() != 1 || len(fake.decodes) != 3 || comp.Draft != "好🙂你好。你好。!" {
		t.Fatalf("draft %q, caret %d, decodes %d", comp.Draft, comp.DictationCaret(), len(fake.decodes))
	}

	// A draft edited under the partial transcript stops the dictation.
	reset()
	fake.decode = func([]float32) (string, error) { return "partial", nil }
	record()
	fake.feed(32_000)
	await("partial transcript", func() bool { return comp.Draft == "partial" })
	comp.Draft = "parted"
	fake.feed(32_000)
	await("idle", idle)
	if comp.Draft != "parted" || !told("dictation_draft_changed") {
		t.Fatalf("edited draft = %q, %v", comp.Draft, toasts)
	}

	// Setup and recording failures keep the user in the conversation.
	for _, failure := range []struct {
		key     string
		arrange func()
		feed    int
	}{
		{"dictation_permission", func() { fake.granted = false }, 0},
		{"dictation_unavailable", func() { fake.loading = speech.ErrUnavailable }, 0},
		{"dictation_model_invalid", func() { fake.loading = speech.ErrInvalidModel }, 0},
		{"dictation_microphone", func() { fake.opening = errors.New("no device") }, 0},
		{"dictation_no_audio", nil, 0},
		{"dictation_silent", func() { fake.amplitude = 0 }, 6_400},
		{"dictation_empty", nil, 6_400},
		{"dictation_failed", func() { fake.decode = func([]float32) (string, error) { return "", speech.ErrRecognition } }, 6_400},
	} {
		reset()
		r.App.Navigate(shell.ConversationPage)
		comp.Draft = "kept"
		if failure.arrange != nil {
			fake.mu.Lock()
			failure.arrange()
			fake.mu.Unlock()
		}
		start()
		await(failure.key, func() bool {
			if d.Phase == composer.Recording {
				if failure.feed > 0 {
					fake.feed(failure.feed)
					failure.feed = 0
				}
				if fake.count(func() int { return fake.pending }) == 0 {
					dictate(composer.FinishDictation)
				}
			}
			return idle()
		})
		if comp.Draft != "kept" || !told(failure.key) {
			t.Fatalf("%s: draft %q, toasts %v", failure.key, comp.Draft, toasts)
		}
		if r.App.Page != shell.ConversationPage {
			t.Fatalf("%s navigated away from chat", failure.key)
		}
	}
	reset()
	record()
	fake.mu.Lock()
	fake.broken = true
	fake.mu.Unlock()
	await("idle", idle)
	// The window shows its latest toasts; the last one before was the
	// failed transcription's.
	if tester.Frame(); toasts[len(toasts)-1] != i18n.In("en", "dictation_microphone") || fake.closed != 1 {
		t.Fatalf("a microphone that stopped: %v", toasts)
	}

	// A conversation that cannot be written to does not dictate.
	reset()
	click = func() {
		foreign := &viewmodel.Conversation{ID: draft, Node: (protocol.NodeID{9}).String()}
		(&conversationActions{r: r, c: c, cv: foreign, comp: comp}).Dictate(d, composer.StartDictation)
	}
	tester.Frame()
	if d.Phase != composer.Idle || state.active != nil {
		t.Fatal("a read-only conversation started a dictation")
	}

	// The settings rows: the recommended model first, then the registered
	// ones; only an installed model is selected.
	rows, chosen := speechModels(&id, state.manager)
	if len(rows) != 2 || rows[0].ID != "" || rows[0].Status != viewmodel.ModelMissing || chosen != 1 ||
		rows[1].ID != id.String() || rows[1].Name != "Voice" || rows[1].Repo != "org/voice" || rows[1].Status != viewmodel.ModelInstalled {
		t.Fatalf("speech rows = %+v, selected %d", rows, chosen)
	}
	if status, percent := speechStatus(models.State{Status: models.Downloading}); status != viewmodel.ModelDownloading || percent != 0 {
		t.Fatalf("downloading row = %v, %v", status, percent)
	}
	if status, _ := speechStatus(models.State{Status: models.Failed, Err: errors.New("failed")}); status != viewmodel.ModelMissing {
		t.Fatalf("failed row = %v", status)
	}
	r.selectSpeechModel("")
	if r.Preferences.Data.DictationModel() == nil || !told("dictation_model_missing") {
		t.Fatal("a model that is not installed was selected")
	}

	// The same manager handles automatic setup, joining and cancellation.
	reset()
	var gets atomic.Int32
	release := make(chan struct{})
	manager, err := models.Open(ctx, models.Options{Directory: directory, Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodHead {
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		}
		gets.Add(1)
		if !strings.Contains(req.URL.Path, "org/voice/") {
			return nil, errors.New("fixture offline")
		}
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-release:
		}
		content := "fixture model.onnx"
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(content)), ContentLength: int64(len(content))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	state.manager = manager
	comp.Draft = "kept"
	r.Preferences.Data.Dictation.Model = nil
	start()
	await("automatic download failure", idle)
	if gets.Load() != 2 || r.App.Page != shell.ConversationPage || comp.Draft != "kept" || !told("dictation_download") {
		t.Fatalf("automatic fallback: requests=%d page=%v draft=%q toasts=%v", gets.Load(), r.App.Page, comp.Draft, toasts)
	}
	// Repair the selected model, keep the download alive across a cancelled
	// wait, and join it from the original draft without a second transfer.
	if err := os.Remove(filepath.Join(directory, "models", "speech", id.String(), "model.onnx")); err != nil {
		t.Fatal(err)
	}
	r.Preferences.Data.Dictation.Model = &id
	start()
	await("download progress", func() bool { return gets.Load() == 3 && strings.Contains(d.Preparation, "%") })
	if d.Phase != composer.PreparingSpeech || r.App.Page != shell.ConversationPage {
		t.Fatal("download left composer")
	}
	dictate(composer.CancelDictation)
	await("cancelled wait", idle)
	start()
	await("shared download", func() bool { return d.Preparation != "" })
	r.App.Navigate(shell.SettingsPage)
	await("left draft", idle)
	r.App.Navigate(shell.ConversationPage)
	start()
	close(release)
	await("automatic recording", func() bool { return d.Phase == composer.Recording })
	if gets.Load() != 3 || d.Preparation != "" || comp.Draft != "kept" || r.App.Page != shell.ConversationPage {
		t.Fatalf("automatic recording: %d %+v draft=%q", gets.Load(), d, comp.Draft)
	}
	dictate(composer.CancelDictation)
	await("stopped recording", idle)
	manager.Wait()
	unknown := protocol.NewModelID()
	r.Preferences.Data.Dictation.Model = &unknown
	start()
	await("unknown model", idle)
	if r.App.Page != shell.ConversationPage || gets.Load() != 3 || !told("dictation_model_missing") {
		t.Fatal("an unregistered model switched model or navigated away")
	}

	// The microphone picker: the system default, the devices, and a
	// stored device that is gone as an entry of its own.
	devices := []capture.Device{{ID: "a1", Name: "Built-in", Default: true}, {ID: "b2", Name: "USB"}}
	stored, gone := "b2", "c3"
	if names, at := microphoneChoices(devices, nil, "absent"); len(names) != 2 || at != 0 {
		t.Fatalf("default microphone = %v at %d", names, at)
	}
	if names, at := microphoneChoices(devices, &stored, "absent"); len(names) != 2 || names[1] != "USB" || at != 2 {
		t.Fatalf("stored microphone = %v at %d", names, at)
	}
	if names, at := microphoneChoices(devices, &gone, "absent"); len(names) != 3 || names[2] != "absent" || at != 3 {
		t.Fatalf("absent microphone = %v at %d", names, at)
	}
	for err, key := range map[error]string{
		capture.ErrUnavailable: "dictation_unavailable", models.ErrBusy: "dictation_busy", models.ErrStorage: "dictation_storage",
		models.ErrMissing: "dictation_model_missing", errors.New("other"): "dictation_failed",
	} {
		if got := dictationKey(err); got != key {
			t.Fatalf("%v is reported as %s", err, got)
		}
	}

}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestSpeechPreferences(t *testing.T) {
	stored := preferences.Default()
	if stored.DictationModel() != nil || stored.DictationLanguage() != "auto" || stored.DictationMicrophone() != nil {
		t.Fatalf("default dictation preferences = %+v", stored.Dictation)
	}
	speech, chosen := speechModels(stored.DictationModel(), nil)
	if len(speech) != 1 || speech[0].ID != "" || chosen != 0 {
		t.Fatalf("speech models = %+v, selected %d", speech, chosen)
	}
	id, microphone := protocol.NewModelID(), "usb"
	picked, valid := speechSelection(id.String())
	if !valid || picked == nil || *picked != id {
		t.Fatalf("speech selection = %v, %v", picked, valid)
	}
	if none, valid := speechSelection(""); !valid || none != nil {
		t.Fatalf("recommended speech selection = %v, %v", none, valid)
	}
	if _, valid := speechSelection("s1"); valid {
		t.Fatal("a Node model ID is taken for a speech model")
	}
	stored.Dictation = &preferences.Dictation{Microphone: &microphone, Language: "chinese", Model: picked}
	if _, chosen := speechModels(stored.DictationModel(), nil); chosen != -1 {
		t.Fatalf("an unlisted speech model is selected at %d", chosen)
	}
	if stored.DictationLanguage() != "chinese" || *stored.DictationMicrophone() != "usb" || *stored.DictationModel() != id {
		t.Fatalf("dictation preferences = %+v", stored.Dictation)
	}
	encoded, err := json.Marshal(stored.Dictation)
	if err != nil || string(encoded) != `{"microphone":"usb","language":"chinese","model":"`+id.String()+`"}` {
		t.Fatalf("dictation preferences encode as %s, %v", encoded, err)
	}

}

// checkSpeechLibrary covers the library's speech models, which the
// controller holds: a hub result takes the state of the registered model
// from its source, a definition with other files for a registered source is
// refused, and a removal deletes the files and gives dictation back the
// recommended model.
func checkSpeechLibrary(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "desktop")
	id := protocol.NewModelID()
	source := protocol.ModelsSource{Hub: protocol.ModelsHubHuggingFace, Repository: "org/voice", Revision: "0123456789abcdef0123456789abcdef01234567"}
	definition := protocol.ModelsDefinition{Source: source, Name: "Voice", License: "mit", Format: protocol.ModelsFormat{Kind: "sense_voice", Data: &protocol.ModelsFormatSenseVoicePayload{}}}
	files := filepath.Join(directory, "models", "speech", id.String())
	if err := os.MkdirAll(files, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"model.onnx", "tokens.txt"} {
		content := []byte("fixture " + name)
		sum := sha256.Sum256(content)
		definition.Assets = append(definition.Assets, protocol.ModelsAsset{Source: source, Path: name, Name: name, Bytes: uint64(len(content)), Sha256: hex.EncodeToString(sum[:])})
		if err := os.WriteFile(filepath.Join(files, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	index, err := json.Marshal([]models.Record{{ID: id, Installed: true, Definition: definition}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "models", "speech.json"), index, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	manager, err := models.Open(ctx, models.Options{Directory: directory, Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("no network in tests")
	})})
	if err != nil {
		t.Fatal(err)
	}
	r := &Runtime{ctx: ctx, cancel: cancel, App: shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, desktop.Harness()),
		Preferences: preferences.Open(filepath.Join(directory, "preferences.json"))}
	r.dictation.manager = manager
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}()
	r.Preferences.Data.Dictation = &preferences.Dictation{Language: "english", Model: &id}

	item := protocol.ModelsItem{Source: protocol.ModelsSource{Hub: source.Hub, Repository: source.Repository, Revision: "main"}, Name: "Voice", Format: definition.Format}
	held := r.libraryHeld(r)
	holding, registered := held(item)
	if !registered || holding.id != id.String() || holding.status != viewmodel.ModelInstalled {
		t.Fatalf("held speech model = %+v, %v", holding, registered)
	}
	other := item
	other.Source.Revision = "fedcba9876543210fedcba9876543210fedcba98"
	if _, registered := held(other); registered {
		t.Fatal("another commit counts as the registered model")
	}
	rows := libraryRows([]protocol.ModelsItem{item}, nil, nil, held)
	if rows[0].Status != viewmodel.ModelInstalled || rows[0].License != "mit" || !rows[0].Current || rows[0].Kind != settings.ModelsSpeech {
		t.Fatalf("speech library row = %+v", rows[0])
	}
	managed, selected := speechModels(&id, manager)
	if len(managed) != 2 || selected != 1 || managed[0].Removable || !managed[1].Removable || managed[1].Version != source.Revision || managed[1].License != "mit" {
		t.Fatalf("speech rows = %+v, selected %d", managed, selected)
	}

	// The same source with other files is refused and registers nothing.
	conflict := definition
	conflict.Assets = slices.Clone(definition.Assets)
	conflict.Assets[0].Bytes++
	r.addSpeechModel(conflict)
	if entries := manager.Entries(); len(entries) != 1 {
		t.Fatalf("a conflicting definition left %d models", len(entries))
	}

	r.deleteSpeechModel(id.String())
	if entries := manager.Entries(); len(entries) != 0 {
		t.Fatalf("the removal left %+v", entries)
	}
	if _, err := os.Stat(files); !os.IsNotExist(err) {
		t.Fatalf("the removal left the files: %v", err)
	}
	if r.Preferences.Data.DictationModel() != nil {
		t.Fatal("dictation still names the removed model")
	}
	if _, registered := r.libraryHeld(r)(item); registered {
		t.Fatal("the removed model is still held")
	}
}
