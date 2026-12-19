package statisticsdesktop

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	lowCacheThreshold = 50
	slowFirstTokenUs  = uint64(10_000_000)
	slowResponseUs    = uint64(15_000_000)
)

type requestCellTone int

const (
	toneNormal requestCellTone = iota
	toneMuted
	toneWarning
)

type requestCell struct {
	text    string
	tone    requestCellTone
	tooltip string
}

// The clipboard keeps the original nine fields even though the table groups
// several measurements into one cell. All detail values are per request.
type requestRowView struct {
	id                                                string
	cells                                             [9]requestCell
	tsv                                               [9]string
	project, cost                                     string
	input, read, compactRead, write, total, reasoning string
	postFirst, fullTPS                                string
}

func requestSpeeds(req protocol.UsageRequest, t translateFunc) (postFirst, full string) {
	unknown := t("composer_metric_unknown")
	if req.MissingOutputTokens || req.ElapsedUs == nil || *req.ElapsedUs == 0 {
		return unknown, unknown
	}
	rate := func(count, us uint64) string {
		v, _ := formatSpeed(&protocol.UsageGeneration{OutputTokens: count, ElapsedUs: us})
		return v + " " + t("usage_speed_unit")
	}
	full = rate(req.Tokens.Output, *req.ElapsedUs)
	if req.FirstTokenUs == nil || *req.FirstTokenUs >= *req.ElapsedUs || req.Tokens.Output <= 1 {
		return unknown, full
	}
	// TTFT already includes the first token, not just the wait for it.
	return "≈ " + rate(req.Tokens.Output-1, *req.ElapsedUs-*req.FirstTokenUs), full
}

func formatWhen(ms int64, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	at := time.UnixMilli(ms).In(loc)
	cur := now.In(loc)
	clock := fmt.Sprintf("%02d:%02d:%02d", at.Hour(), at.Minute(), at.Second())
	if at.Year() == cur.Year() && at.Month() == cur.Month() && at.Day() == cur.Day() {
		return clock
	}
	return fmt.Sprintf("%02d/%02d %s", int(at.Month()), at.Day(), clock)
}

func formatExactTime(ms int64, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	at := time.UnixMilli(ms).In(loc)
	_, offsetSec := at.Zone()
	sign := "+"
	if offsetSec < 0 {
		sign = "-"
		offsetSec = -offsetSec
	}
	offMin := offsetSec / 60
	zone := fmt.Sprintf("%s%02d:%02d", sign, offMin/60, offMin%60)
	return fmt.Sprintf("%04d/%02d/%02d %02d:%02d:%02d.%03d %s",
		at.Year(), int(at.Month()), at.Day(),
		at.Hour(), at.Minute(), at.Second(), at.Nanosecond()/1_000_000, zone)
}

func isLateStart(firstTokenUs *uint64) bool {
	return firstTokenUs != nil && *firstTokenUs > slowFirstTokenUs
}

func isLongResponse(elapsedUs *uint64) bool {
	return elapsedUs != nil && *elapsedUs >= slowResponseUs
}

func formatRequestRows(items []protocol.UsageRequest, t translateFunc, now time.Time, loc *time.Location) []requestRowView {
	unknown := t("composer_metric_unknown")
	exactUint := func(v *uint64) string {
		if v == nil {
			return unknown
		}
		return strconv.FormatUint(*v, 10)
	}
	grouped := func(v *uint64) string {
		if v == nil {
			return unknown
		}
		return formatGrouped(*v)
	}
	timingUs := func(v *uint64) string {
		if v == nil {
			return unknown
		}
		return t("usage_duration_us", "value", strconv.FormatUint(*v, 10))
	}

	out := make([]requestRowView, len(items))
	for i, req := range items {
		var inputPtr, outputPtr, cachedPtr *uint64
		if !req.MissingInputTokens {
			v := req.Tokens.Input
			inputPtr = &v
		}
		if !req.MissingOutputTokens {
			v := req.Tokens.Output
			outputPtr = &v
		}
		if (req.Tokens.CachedInput > 0 || req.CachedInputReported) && (inputPtr == nil || req.Tokens.CachedInput <= *inputPtr) {
			v := req.Tokens.CachedInput
			cachedPtr = &v
		}
		// The wire already includes cache reads and writes in input, and
		// reasoning in output. Writes are part of the non-hit input.
		var uncached, total *uint64
		if inputPtr != nil && cachedPtr != nil {
			v := *inputPtr - *cachedPtr
			uncached = &v
		}
		if inputPtr != nil && outputPtr != nil && *inputPtr <= ^uint64(0)-*outputPtr {
			v := *inputPtr + *outputPtr
			total = &v
		}
		reasoning := unknown
		if req.Tokens.Reasoning > 0 {
			reasoning = formatGrouped(req.Tokens.Reasoning)
		}
		postFirst, fullTPS := requestSpeeds(req, t)
		compactRead := unknown
		if cachedPtr != nil {
			compactRead = formatCompact(*cachedPtr)
		}

		rate, hasRate := conversation.CacheHitRate(inputPtr, cachedPtr)
		lowCache := hasRate && rate < lowCacheThreshold

		title := t("usage_untitled")
		titleTone := toneMuted
		if req.SessionTitle != nil && *req.SessionTitle != "" {
			title = *req.SessionTitle
			titleTone = toneNormal
		}
		scope := req.ScopeName
		if scope == "" {
			scope = t("usage_unassigned")
		}

		whenText := formatWhen(req.Position.TimestampMs, now, loc)
		fullTime := formatExactTime(req.Position.TimestampMs, loc)
		firstUs := timingUs(req.FirstTokenUs)
		elapsedUs := timingUs(req.ElapsedUs)

		var cost string
		exactCost := unknown
		costCell := requestCell{text: unknown, tone: toneMuted, tooltip: unknown}
		if req.UsdMicros != nil {
			exactCost = formatExactUSD(*req.UsdMicros)
			cost = "$" + exactCost
			costCell = requestCell{
				text:    "$" + formatPriceUSD(*req.UsdMicros),
				tone:    toneNormal,
				tooltip: exactCost,
			}
		}

		rateText := unknown
		cachedCell := requestCell{text: unknown, tone: toneMuted}
		if hasRate {
			rateText = conversation.CacheHitLabel(rate)
			tone := toneNormal
			if lowCache {
				tone = toneWarning
			}
			cachedCell = requestCell{
				text: rateText,
				tone: tone,
			}
		}

		firstCell := requestCell{text: unknown, tone: toneMuted, tooltip: fmt.Sprintf("%s: %s", t("usage_column_first_token"), firstUs)}
		if req.FirstTokenUs != nil {
			tone := toneNormal
			if isLateStart(req.FirstTokenUs) {
				tone = toneWarning
			}
			firstCell.text = formatDuration(req.FirstTokenUs, t)
			firstCell.tone = tone
		}

		durCell := requestCell{text: unknown, tone: toneMuted, tooltip: fmt.Sprintf("%s: %s", t("usage_column_duration"), elapsedUs)}
		if req.ElapsedUs != nil {
			tone := toneNormal
			if isLongResponse(req.ElapsedUs) {
				tone = toneWarning
			}
			durCell.text = formatDuration(req.ElapsedUs, t)
			durCell.tone = tone
		}

		out[i] = requestRowView{
			id:      fmt.Sprintf("%s:%d:%d", req.Position.Node.String(), req.Position.TimestampMs, req.Position.Sequence),
			project: scope, cost: cost,
			input: grouped(inputPtr), read: grouped(cachedPtr), compactRead: compactRead, write: grouped(req.CacheWrite),
			total: grouped(total), reasoning: reasoning, postFirst: postFirst, fullTPS: fullTPS,
			cells: [9]requestCell{
				{text: whenText, tone: toneMuted, tooltip: fullTime},
				{text: title, tone: titleTone, tooltip: fmt.Sprintf("%s: %s\n%s: %s", t("usage_column_session"), title, t("usage_column_project"), scope)},
				{text: req.Model, tone: toneNormal, tooltip: fmt.Sprintf("%s: %s\n%s: %s", t("usage_column_model"), req.Model, t("usage_column_provider"), req.ProviderName)},
				{text: grouped(uncached), tooltip: t("composer_uncached_input")},
				cachedCell,
				{text: grouped(outputPtr), tooltip: t("usage_column_output")},
				firstCell,
				durCell,
				costCell,
			},
			tsv: [9]string{
				fullTime,
				title + " · " + scope,
				req.Model + " · " + req.ProviderName,
				exactUint(inputPtr),
				rateText,
				exactUint(outputPtr),
				firstUs,
				elapsedUs,
				exactCost,
			},
		}
	}
	return out
}

func formatRequestsTSV(rows []requestRowView, indices []int) string {
	lines := make([]string, 0, len(indices))
	for _, idx := range indices {
		if idx >= 0 && idx < len(rows) {
			lines = append(lines, strings.Join(rows[idx].tsv[:], "\t"))
		}
	}
	return strings.Join(lines, "\n")
}
