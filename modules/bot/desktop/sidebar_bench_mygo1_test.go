//go:build mygo1

package botdesktop

import (
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Measure the section provider only, not the tester's frame or the shell renderer.
func BenchmarkBotSidebarSections(b *testing.B) {
	for _, mode := range []string{"updated", "name", "one-change"} {
		b.Run(mode, func(b *testing.B) {
			node := protocol.NodeID{1}
			p := &controller{cfg: defaultConfig(), services: viewapi.Services{
				Node: node, Connected: func() bool { return true },
				OpenRosterEditor: func(protocol.NodeID, string, string) bool { return true },
			}}
			if mode == "name" {
				p.sidebarSort = 2
			}
			for i := range 16 {
				id := strconv.Itoa(i)
				ct := ContactView{Node: node, Kind: "bot", Key: "role:" + id, ID: id, Name: "Bot " + id, Pinned: i%7 == 0, LastActivity: int64(i)}
				for j := range 8 {
					at := int64(1700000000000 + j)
					s := viewapi.Session{ID: protocol.SessionID{byte(i + 1), byte(j + 1)}, Activity: protocol.ActivitySummary{
						Title: "Review task " + strconv.Itoa(j), Run: &protocol.ConversationRun{FinishedMs: &at},
					}}
					ct.Sessions = append(ct.Sessions, s)
				}
				p.contacts = append(p.contacts, ct)
			}
			p.selectedKey = p.contacts[0].Key
			cat := i18n.New(Locales)
			measured := false
			tt := ui.NewTester(func() {
				c := ui.Current()
				if measured {
					return
				}
				measured = true
				i18n.Bind(c, cat)
				p.sidebarSections(c)
				b.ReportAllocs()
				for b.Loop() {
					if mode == "one-change" {
						s := &p.contacts[0].Sessions[0]
						s.Revision++
						s.Activity.Attention.Unread = !s.Activity.Attention.Unread
					}
					p.sidebarSections(c)
				}
			}, 400, 300)
			defer tt.Close()
			tt.Frame()
		})
	}
}
