//go:build !sailry_no_speech && mygo1

package live

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestVoiceClientPipeline(t *testing.T) {
	for _, scenario := range []string{"chat", "dictate", "edited draft", "unbound", "failed TTS", "legacy TTS", "changed TTS", "wrong response"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { testVoiceClientPipeline(t, scenario) })
		})
	}
}

func testVoiceClientPipeline(t *testing.T, scenario string) {
	x, transport, turn := voiceFixture(t, scenario)
	r, comp := x.r, x.comp
	input := &r.dictation.api
	original := composerFingerprint(comp)
	provider := transport.snapshot.Providers[0]
	base := transport.handle
	calls, transcribed, speech, legacy := 0, 0, 0, 0
	var played string
	input.capture = func(ctx context.Context, emit func([]float32) bool) error {
		calls++
		if calls == 1 {
			emit([]float32{.25, -.25})
		}
		<-ctx.Done()
		return ctx.Err()
	}
	input.play = func(_ context.Context, mime string, data []byte) error {
		if mime != "audio/wav" {
			return errors.New("wrong MIME")
		}
		played += string(data)
		return nil
	}
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		reply := func(kind string, data any) (link.Response, bool) {
			return link.Response{Output: protocol.Output{Kind: kind, Data: data}}, true
		}
		switch req.Command.Kind {
		case "read_ai_settings":
			settings := protocol.AISettings{Revision: 17, Capabilities: []protocol.AICapability{protocol.AITranscription, protocol.AISpeech}, Bindings: map[protocol.AICapability]protocol.AIBinding{
				protocol.AITranscription: {Model: "stt"}, protocol.AISpeech: {Model: "tts"},
			}}
			if scenario == "unbound" {
				delete(settings.Bindings, protocol.AITranscription)
			}
			if scenario == "legacy TTS" || scenario == "changed TTS" || scenario == "wrong response" {
				delete(settings.Bindings, protocol.AISpeech)
			}
			return reply("ai_settings", settings)
		case "run_ai":
			input, _ := detail[protocol.AIRequest](req.Command.Data)
			if input.ExpectedRevision == nil || *input.ExpectedRevision != 17 {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict}}, true
			}
			if input.Capability == protocol.AITranscription {
				if input.MIME != "audio/wav" || len(input.Data) != 48 || binary.LittleEndian.Uint32(input.Data[24:28]) != 16000 {
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest}}, true
				}
				transcribed++
				return reply("ai_result", protocol.AIResult{Text: "voice input"})
			}
			if input.Capability == protocol.AISpeech {
				speech++
				if scenario == "failed TTS" {
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable}}, true
				}
				return reply("ai_result", protocol.AIResult{MIME: "audio/wav", Data: []byte(input.Text)})
			}
		case "read_media_settings":
			return reply("media_settings", protocol.MediaSettings{Revision: 11, Bindings: map[protocol.MediaKind]*protocol.MediaBinding{protocol.MediaKindSpeech: {Provider: provider.ID, Model: "legacy"}}})
		case "synthesize_speech":
			input, _ := detail[protocol.CommandSynthesizeSpeechPayload](req.Command.Data)
			want := protocol.SpeechBindingPin{AIRevision: 17, MediaRevision: 11, Provider: provider.ID, ProviderRevision: provider.Revision, Model: "legacy"}
			if input.Expected == nil || *input.Expected != want || input.Text != "Reply!" {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest}}, true
			}
			legacy++
			if scenario == "changed TTS" {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict}}, true
			}
			model := "legacy"
			if scenario == "wrong response" {
				model = "other"
			}
			return reply("speech", protocol.SpeechAudio{Provider: provider.ID, Model: model, MediaType: "audio/wav", DataBase64: "TGVnYWN5"})
		}
		return base(req)
	}
	var action func()
	tester := uitest.New(func(c *ui.Context) {
		ui.OnFrame(func(ui.Frame) bool {
			x.c = c
			drainRuntimeQueue(r, c)
			if action != nil {
				fn := action
				action = nil
				fn()
			}
			return true
		})
	}, 480, 320, 1, "", ui.TesterOptions{})
	t.Cleanup(tester.Close)
	frame := func(fn func()) { action = fn; tester.Frame(); synctest.Wait() }
	chat := scenario != "dictate" && scenario != "edited draft"
	command := func(cmd composer.DictationCommand) { frame(func() { x.apiDictate(&comp.Dictation, cmd) }) }
	if chat {
		command(composer.StartVoiceChat)
	} else {
		command(composer.StartDictation)
	}
	frame(nil)
	if scenario == "unbound" {
		if calls != 0 || input.active != nil {
			t.Fatal("missing settings opened the microphone")
		}
		return
	}
	if comp.Dictation.Phase != composer.Recording {
		t.Fatalf("capture was not started: %+v calls=%d", comp.Dictation, calls)
	}
	if scenario == "edited draft" {
		comp.Draft = "new keyboard input"
		frame(func() { r.checkVoiceInput(x.c) })
		frame(nil)
		if transcribed != 0 || comp.Draft != "new keyboard input" || input.active != nil {
			t.Fatal("draft edit did not cancel recording")
		}
		return
	}
	command(composer.FinishDictation)
	frame(nil)
	if transcribed != 1 {
		t.Fatalf("transcriptions=%d", transcribed)
	}
	if !chat {
		if comp.Draft != "voice inputunfinished keyboard draft" || comp.Dictation.Phase != composer.Idle {
			t.Fatalf("incorrect insertion: %q", comp.Draft)
		}
		return
	}
	frame(nil)
	node, id := transport.snapshot.Node, transport.snapshot.Sessions[0].ID
	change := func(seq uint64, kind string, data any) {
		transport.history.updates <- protocol.Update{Kind: "conversation_frame", Data: protocol.ConversationFrame{Node: node, Session: id, Sequence: seq, Change: protocol.ConversationChange{Kind: kind, Data: data}}}
		synctest.Wait()
	}
	run := protocol.ConversationRun{Session: id, Turn: turn, Kind: "task", Status: "running", Sequence: 1, Revision: 1}
	change(2, "run", run)
	change(3, "entry", protocol.ConversationEntry{ID: "answer", Turn: turn, Sequence: 1, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Reply!"}}})
	run.Status = protocol.ConversationStatusCompleted
	change(4, "run", run)
	frame(nil)
	if scenario == "failed TTS" {
		if legacy != 0 || speech != 1 || input.active != nil || calls != 1 {
			t.Fatalf("failed TTS switched providers or resumed: %d %d %d", speech, legacy, calls)
		}
		return
	}
	if scenario == "changed TTS" || scenario == "wrong response" {
		if legacy != 1 || speech != 0 || played != "" || input.active != nil || calls != 1 {
			t.Fatalf("changed speech assignment resumed or retried: legacy=%d, speech=%d, played=%q, calls=%d", legacy, speech, played, calls)
		}
		return
	}
	want := "Reply!"
	if scenario == "legacy TTS" {
		want = "Legacy"
	}
	if played != want || calls != 2 || composerFingerprint(comp) != original || comp.Dictation.Chat == nil || comp.Dictation.Chat.Caption != "Reply!" {
		t.Fatalf("voice result %q, captures=%d, display=%+v", played, calls, comp.Dictation)
	}
	command(composer.StopVoiceChat)
	frame(nil)
	if input.active != nil || comp.Dictation.Phase != composer.Idle {
		t.Fatal("voice session did not release")
	}
}
