//go:build mygo1

package conversation_test

import (
	"slices"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// TestReplySpeakerModes checks who heads a reply: a plain conversation run
// as a role shows no name, an addressed one names its speaker, and only
// SpeakersAlways (or a DefaultSpeaker without a mode) falls back to the
// default speaker for an unlabelled reply.
func TestReplySpeakerModes(t *testing.T) {
	labelled := conversation.Reply{Status: conversation.Completed, Blocks: []conversation.Block{{Kind: conversation.TextBlock, Text: "Reviewed the docs", Label: "Maya Chen"}}}
	plain := conversation.Reply{Status: conversation.Completed, Blocks: []conversation.Block{{Kind: conversation.TextBlock, Text: "All set"}}}
	for _, row := range []struct {
		name       string
		sess       conversation.Session
		reply      conversation.Reply
		want, gone string
	}{
		{"off hides a role label", conversation.Session{}, labelled, "", "Maya Chen"},
		{"addressed names the speaker", conversation.Session{Speakers: conversation.SpeakersAddressed}, labelled, "Maya Chen", ""},
		{"addressed has no default", conversation.Session{Speakers: conversation.SpeakersAddressed, DefaultSpeaker: "Sailry"}, plain, "", "Sailry"},
		{"default speaker implies always", conversation.Session{DefaultSpeaker: "Sailry"}, plain, "Sailry", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := conversation.New()
			sess := row.sess
			turns := []conversation.Turn{{ID: "t1", User: "Check the docs", Reply: row.reply}}
			tt := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Dark)
				ui.Column().Style(st.Size(st.Fill)).Children(func() { conversation.View(c, s, "speakers", turns, &sess, &recorder{}) })
			}, 1024, 800)
			tt.Frame()
			tt.Frame()
			texts := tt.Texts()
			if row.want != "" && !slices.Contains(texts, row.want) {
				t.Fatalf("speaker %q not shown in %v", row.want, texts)
			}
			if row.gone != "" && slices.Contains(texts, row.gone) {
				t.Fatalf("speaker %q shown in %v", row.gone, texts)
			}
		})
	}
}
