package client

import (
	"context"
	"encoding/base64"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// SynthesizeSpeech reads text aloud with the Node's assigned speech model and
// returns the audio bytes with their media type. A nil voice selects the
// Node's default. The Node answers not_configured when no speech model is
// assigned or the assigned one is unavailable.
func (client *Client) SynthesizeSpeech(ctx context.Context, text string, voice *string) (string, []byte, error) {
	return client.SynthesizeSpeechAt(ctx, text, voice, nil)
}

// SynthesizeSpeechAt restricts synthesis to the original read-aloud assignment
// when expected is supplied. A mismatch ends the request without retry.
func (client *Client) SynthesizeSpeechAt(ctx context.Context, text string, voice *string, expected *protocol.SpeechBindingPin) (string, []byte, error) {
	output, err := client.Do(ctx, protocol.Command{Kind: "synthesize_speech", Data: protocol.CommandSynthesizeSpeechPayload{Text: text, Voice: voice, Expected: expected}})
	if err != nil {
		return "", nil, err
	}
	audio, err := payload[protocol.SpeechAudio](output.Data)
	if output.Kind != "speech" || err != nil {
		return "", nil, fault(protocol.ErrorCodeInternal, "speech response expected")
	}
	if expected != nil && (audio.Provider != expected.Provider || audio.Model != expected.Model) {
		return "", nil, fault(protocol.ErrorCodeRevisionConflict, "speech configuration changed")
	}
	data, err := base64.StdEncoding.DecodeString(audio.DataBase64)
	if err != nil {
		return "", nil, fault(protocol.ErrorCodeInternal, "speech response expected")
	}
	return audio.MediaType, data, nil
}
