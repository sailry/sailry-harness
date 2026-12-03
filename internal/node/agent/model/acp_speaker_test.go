package model

import (
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (fixture *acpFixture) streamReply(request Request, wantText string) {
	fixture.t.Helper()
	call, err := BuildPluginCall(fixture.model.binding, request)
	if err != nil {
		fixture.t.Fatal(err)
	}
	stream, err := fixture.model.Stream(fixture.t.Context(), call)
	if err != nil {
		fixture.t.Fatal(err)
	}
	var text strings.Builder
	for part := range stream {
		switch part.Type {
		case fantasy.StreamPartTypeError:
			fixture.t.Fatal(part.Error)
		case fantasy.StreamPartTypeTextDelta:
			text.WriteString(part.Delta)
		}
	}
	if text.String() != wantText {
		fixture.t.Fatalf("streamed reply = %q, want %q", text.String(), wantText)
	}
}

func TestACPRecordedReplyIdentity(t *testing.T) {
	t.Parallel()
	const opening = "Review the patch."
	const original = "I found an issue."
	const edited = "The issue is fixed."
	const tag = "[Speaker: Alex]\n"
	const followup = "[Speaker: User]\nWhere is the change?"
	const replay = "[USER]\n" + opening + "\n\n[ASSISTANT]\n"

	alexRole, otherRole := protocol.NewRoleID(), protocol.NewRoleID()
	alex := &canonical.Presentation{Speaker: "Alex", SpeakerRole: &alexRole}
	otherAlex := &canonical.Presentation{Speaker: "Alex", SpeakerRole: &otherRole}
	for _, tc := range []struct {
		name       string
		storedText string
		author     *canonical.Presentation
		sessions   int
		nextPrompt string
	}{
		{"unchanged named reply", original, alex, 1, followup},
		{"edited reply", edited, alex, 2, replay + tag + edited + "\n\n" + followup},
		{"same text and name from another role", original, otherAlex, 2, replay + tag + original + "\n\n" + followup},
		{"literal label in unattributed text", tag + original, nil, 2, replay + tag + original + "\n\n" + followup},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := acpFixtureModel(t, "meta", []acpFixtureReply{
				{Chunks: []string{original}},
				{Chunks: []string{"Done."}},
			}, nil)
			fixture.model.binding.Session = protocol.NewSessionID()
			message := func(turn protocol.TurnID, role canonical.Role, text string) canonical.Record {
				return canonical.NewRecord(turn, "message", canonical.NewMessage(role, canonical.Text(0, text)), time.Time{})
			}

			turn := protocol.NewTurnID()
			first := message(turn, canonical.User, opening)
			fixture.streamReply(Request{Records: []canonical.Record{first}, ReplySpeaker: alex}, original)

			reply := message(turn, canonical.Assistant, tc.storedText)
			source := Scope(fixture.model.binding)
			reply.Metadata.Execution = &canonical.Execution{Source: &source}
			reply.Metadata.Presentation = tc.author
			next := message(protocol.NewTurnID(), canonical.User, followup)
			request := Request{Records: []canonical.Record{first, reply, next}, ReplySpeaker: alex}
			if tc.author != nil {
				request.SpeakerLabels = map[string]SpeakerLabel{reply.ID: {Block: 0, Name: tc.author.Speaker}}
			}
			fixture.streamReply(request, "Done.")

			if got := len(fixture.received("session/new")); got != tc.sessions {
				t.Errorf("agent created %d sessions, want %d", got, tc.sessions)
			}
			if got := fixture.prompt(1); got != tc.nextPrompt {
				t.Errorf("second prompt = %q, want %q", got, tc.nextPrompt)
			}
		})
	}
}

func TestACPSpeakerTagAcrossTextBlocks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		beforeThoughts    []string
		storedFirst, last string
	}{
		{"tag split by reasoning stays literal", []string{"[Spe", "aker: Al"}, "[Speaker: Al", "ex]\nThe result."},
		{"tag split across adjacent text chunks is removed", []string{"[Spe", "aker: Alex]\nFirst."}, "First.", "[Speaker: example]\nLast."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const thought = "Consider the evidence."
			fixture := acpFixtureModel(t, "meta", []acpFixtureReply{
				{BeforeThoughts: tc.beforeThoughts, Thoughts: []string{thought}, Chunks: []string{tc.last}},
				{Chunks: []string{"Done."}},
			}, nil)
			role := protocol.NewRoleID()
			alex := &canonical.Presentation{Speaker: "Alex", SpeakerRole: &role}
			turn := protocol.NewTurnID()
			first := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Review.")), time.Time{})
			fixture.streamReply(Request{Records: []canonical.Record{first}, ReplySpeaker: alex}, strings.Join(tc.beforeThoughts, "")+tc.last)

			reply := canonical.NewRecord(turn, "message", canonical.NewMessage(canonical.Assistant,
				canonical.Text(0, tc.storedFirst),
				canonical.Block{Index: 1, Kind: "thinking", Data: &canonical.Thinking{Text: thought}},
				canonical.Text(2, tc.last),
			), time.Time{})
			source := Scope(fixture.model.binding)
			reply.Metadata.Execution = &canonical.Execution{Source: &source}
			reply.Metadata.Presentation = alex
			next := canonical.NewRecord(protocol.NewTurnID(), "message", canonical.NewMessage(canonical.User, canonical.Text(0, "Continue.")), time.Time{})
			fixture.streamReply(Request{
				Records: []canonical.Record{first, reply, next}, ReplySpeaker: alex,
				SpeakerLabels: map[string]SpeakerLabel{reply.ID: {Block: 0, Name: alex.Speaker}},
			}, "Done.")
			if got := len(fixture.received("session/new")); got != 1 || fixture.prompt(1) != "Continue." {
				t.Fatalf("agent created %d sessions, second prompt = %q", got, fixture.prompt(1))
			}
		})
	}
}
