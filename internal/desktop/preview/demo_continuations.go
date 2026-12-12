package preview

import (
	"time"

	cv "github.com/sailry/sailry-harness/internal/desktop/conversation"
)

// Continuations appear as labeled markers instead of synthetic user messages.
func (b *demo) continuation() *cv.Marker {
	label := b.both("pursuit.marker")
	return &cv.Marker{Label: label.Label, Locales: label.Locales}
}

func (b *demo) pursuit() *Conversation {
	const id = "lumen-web/pursuit"
	set := b.user(id+"/0", "pursuit.0.user")
	inventory := b.call(set.ID, "search", "search", `"--chart-" in src/charts/`)
	inventory.Output = paths("src/charts/area.tsx", "src/charts/bar.tsx", "src/charts/donut.tsx", "src/charts/sparkline.tsx")
	set.Reply = done(cv.Completed, 64)
	set.Reply.Blocks = []cv.Block{tools(inventory), text(b.t("pursuit.0.answer"))}

	first := cv.Turn{ID: id + "/1", Marker: b.continuation()}
	area := b.call(first.ID, "edit", "pencil", "src/charts/area.tsx")
	bar := b.call(first.ID, "edit", "pencil", "src/charts/bar.tsx")
	visual := b.call(first.ID, "command", "command", "npm run test:visual -- charts/area charts/bar")
	visual.Output = &cv.Output{Text: "charts/area  12 passed\ncharts/bar   9 passed", Command: true}
	first.Reply = done(cv.Completed, 212)
	first.Reply.Blocks = []cv.Block{tools(area, bar, visual), text(b.t("pursuit.1.answer"))}

	second := cv.Turn{ID: id + "/2", Marker: b.continuation()}
	donut := b.call(second.ID, "edit", "pencil", "src/charts/donut.tsx")
	check := b.call(second.ID, "command", "command", "npm run test:visual -- charts/donut")
	check.Output = &cv.Output{Text: "charts/donut  8 passed", Command: true}
	check.AwaitingModel = true
	second.Reply = cv.Reply{Status: cv.Running, Elapsed: secs(38), Phase: cv.AwaitingResponse}
	second.Reply.Blocks = []cv.Block{reasoning(b.t("pursuit.2.think")), tools(donut), tools(check), {Kind: cv.ScreenWaitBlock, Text: b.t("pursuit.title") + " #1"}}

	return b.conv(id, "pursuit.title", Running, time.Minute, cv.Usage{Tokens: 184000, Speed: 71.4, Cost: 0.0932, Cached: 121000, Context: 0.21}, set, first, second)
}

func (b *demo) pursuitLimit() *Conversation {
	const id = "lumen-web/pursuit-limit"
	set := b.user(id+"/0", "limited.0.user")
	set.Reply = done(cv.Completed, 48)
	set.Reply.Blocks = []cv.Block{text(b.t("limited.0.answer"))}

	last := cv.Turn{ID: id + "/1", Marker: b.continuation()}
	suite := b.call(last.ID, "command", "command", "npm run test:e2e -- --grep checkout")
	suite.Output = &cv.Output{Text: "checkout  31 passed, 4 failed\n  ✗ applies a gift card after a coupon\n  ✗ keeps the cart across sign-in", Command: true}
	last.Reply = done(cv.Completed, 187)
	last.Reply.Blocks = []cv.Block{tools(suite), text(b.t("limited.1.answer"))}

	return b.conv(id, "limited.title", Unread, 26*time.Minute, cv.Usage{Tokens: 2410000, Speed: 66.9, Cost: 1.2140, Cached: 1930000, Context: 0.58}, set, last)
}
