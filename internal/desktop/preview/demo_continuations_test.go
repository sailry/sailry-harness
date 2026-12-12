package preview

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
)

func TestDemoContinuations(t *testing.T) {
	for _, row := range []struct{ locale, marker string }{
		{"en", "Continue task"},
		{"zh-CN", "继续任务"},
	} {
		t.Run("in pursuit "+row.locale, func(t *testing.T) {
			c := Demo(row.locale, "local").Find("lumen-web/pursuit")
			if c == nil || c.Status != Running || len(c.Turns) != 3 {
				t.Fatalf("the running conversation is %+v", c)
			}
			// The user's turn has the objective; the turns after it have the
			// marker and no user text.
			if c.Turns[0].Marker != nil || c.Turns[0].User == "" {
				t.Fatalf("the first turn is %+v", c.Turns[0])
			}
			for _, turn := range c.Turns[1:] {
				if turn.Marker == nil || turn.User != "" {
					t.Fatalf("a continuation shows %q under %+v", turn.User, turn.Marker)
				}
				label := turn.Marker.Label
				if translated := turn.Marker.Locales[row.locale]; translated != "" {
					label = translated
				}
				if label != row.marker {
					t.Fatalf("the marker reads %q, want %q", label, row.marker)
				}
			}
			if c.Turns[2].Reply.Status != conversation.Running {
				t.Fatalf("the last continuation is %v", c.Turns[2].Reply.Status)
			}
		})
	}
}
