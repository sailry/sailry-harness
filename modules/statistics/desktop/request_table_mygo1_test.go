//go:build mygo1

package statisticsdesktop

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type requestTableHost struct {
	usagePageHost
	projects bool
	copied   string
	page     int
}

func (h *requestTableHost) ProjectsEnabled() bool        { return h.projects }
func (h *requestTableHost) WriteClipboard(v string) bool { h.copied = v; return true }
func (h *requestTableHost) TurnPage(page int)            { h.page = page }

func TestRequestTableInteractions(t *testing.T) {
	tr := testT(t, "en")
	now := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)
	st := newUsagePageState(protocol.NodeID{}, func() time.Time { return now })
	title := "Working session"
	data := &usageData{requests: protocol.UsagePage{HasMore: true, Items: []protocol.UsageRequest{{
		Position: protocol.UsagePosition{TimestampMs: now.UnixMilli(), Sequence: 1},
		Model:    "First model", ScopeName: "Example project", ProviderName: "Demo provider", SessionTitle: &title,
		Tokens:     protocol.ConversationUsage{Input: 5000, CachedInput: 4000, Output: 301, Reasoning: 123},
		CacheWrite: u64(45), FirstTokenUs: u64(1_000_000), ElapsedUs: u64(3_000_000), UsdMicros: u64(123456),
	}, {
		Position: protocol.UsagePosition{TimestampMs: now.UnixMilli(), Sequence: 2},
		Model:    "Second model", Tokens: protocol.ConversationUsage{Input: 10, Output: 86}, CachedInputReported: true,
	}}}}
	st.view = &usageViewState{report: data, connected: true}
	host := &requestTableHost{projects: true}
	r := newUsagePageRenderer()
	cat := i18n.New(Locales)
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, cat)
		size := c.Size()
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			ui.Dynamic(func() {
				r.revision.Get()
				r.contentWidth = size.Get().Width
				r.renderRequestTable(c, host, st, data, tr)
			})
		})
	}, 1040, 520, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	tester.Frame()
	tester.Frame()
	for _, text := range []string{"Example project", "$0.12", tr("usage_missing_price"), "1,000", "301", "4.0k", "3.00 s", "1.00 s"} {
		if !tester.HasText(text) {
			t.Fatalf("request row missing %q", text)
		}
	}
	// The output follows the input's intrinsic width, not a fixed subcolumn.
	gap := func(input, output string) float32 {
		t.Helper()
		left, ok1 := tester.Find(input)
		right, ok2 := tester.Find(output)
		if !ok1 || !ok2 || left.Y != right.Y {
			t.Fatalf("expected %s and %s on one line", input, output)
		}
		return right.X - left.X - left.W
	}
	if a, b := gap("1,000", "301"), gap("10", "86"); a < 8 || a-b > 1 || b-a > 1 {
		t.Fatalf("uneven token gaps: %v and %v", a, b)
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	click("First model")
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Frame()
	if !strings.Contains(host.copied, "First model") || !strings.HasSuffix(host.copied, "\t0.123456") || strings.Contains(host.copied, "Second model") {
		t.Fatalf("selected TSV = %q", host.copied)
	}
	tokenButton := tr("usage_detail_tokens")
	rect, ok := tester.Find(tokenButton)
	if !ok {
		t.Fatalf("missing %q button", tokenButton)
	}
	tester.MoveTo(rect.Center())
	tester.Frame()
	if !tester.HasText("5,301") || !tester.HasText("5,000") || !tester.HasText("4,000") || !tester.HasText("45") || tester.HasText("≈ 150.0 tok/s") {
		t.Fatal("hover did not open the first request's token breakdown alone")
	}
	click(tokenButton)
	tester.MoveTo(ui.Point{X: 8, Y: 8})
	tester.Frame()
	if !tester.HasText("5,301") {
		t.Fatal("click did not pin token details")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if tester.HasText("5,301") {
		t.Fatal("Escape left token details open")
	}
	click(tr("usage_detail_latency"))
	if !tester.HasText("≈ 150.0 tok/s") || !tester.HasText("100.3 tok/s") || !tester.HasText("80.0%") || tester.HasText("5,301") {
		t.Fatal("timing button did not open its own request's latency details")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	click(tr("usage_next"))
	if host.page != 2 {
		t.Fatalf("next page = %d", host.page)
	}
	for _, width := range []int{760, 420, 1040} {
		tester.Resize(float32(width), 520)
		tester.Frame()
		tester.Frame()
		for _, label := range []string{"First model", "$0.12", "3.00 s", "1.00 s", tokenButton, tr("usage_detail_latency"), tr("usage_next")} {
			bounds, ok := tester.Find(label)
			if !ok || bounds.X < 0 || bounds.X+bounds.W > float32(width) || bounds.W == 0 {
				t.Fatalf("at width %d, %q is outside the viewport: %+v", width, label, bounds)
			}
		}
		click(tokenButton)
		if !tester.HasText("5,301") || tester.HasText("≈ 150.0 tok/s") {
			t.Fatalf("token details at width %d", width)
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		click(tr("usage_detail_latency"))
		if !tester.HasText("≈ 150.0 tok/s") || tester.HasText("5,301") {
			t.Fatalf("timing details at width %d", width)
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
	}
	host.projects = false
	r.publish()
	tester.Frame()
	if !tester.HasText(title) || tester.HasText("Example project") {
		t.Fatal("disabled projects did not fall back to session title")
	}
}
