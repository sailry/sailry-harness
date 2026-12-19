package telemetry

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

const (
	module          = "github.com/sailry/sailry-harness"
	reportTimeout   = 10 * time.Second
	reportsInFlight = 32
	keptBreadcrumbs = 50
	keptFrames      = 128
)

var reportModules = []string{
	module,
	"github.com/sailry/sailry-code",
}

type breadcrumb struct {
	at     time.Time
	fields logging.Fields
}

// limit is one fingerprint's reports in the current hour.
type limit struct {
	start time.Time
	count int
}

// admitLocked allows ten reports of one fingerprint an hour, over at most
// 1024 fingerprints.
func (c *Control) admitLocked(fingerprint string, now time.Time) bool {
	for key, entry := range c.limits {
		if now.Sub(entry.start) >= time.Hour {
			delete(c.limits, key)
		}
	}
	entry := c.limits[fingerprint]
	if entry == nil {
		if len(c.limits) >= 1024 {
			return false
		}
		entry = &limit{start: now}
		c.limits[fingerprint] = entry
	}
	if entry.count >= 10 {
		return false
	}
	entry.count++
	return true
}

// recorder keeps the one delivery's status.
type recorder struct {
	next   http.RoundTripper
	status int
	retry  time.Duration
}

func (r *recorder) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := r.next.RoundTrip(request)
	if err == nil {
		r.status = response.StatusCode
		r.retry = retryHTTP(response)
	} else if retryNetwork(err) {
		r.retry = operationInterval
	}
	return response, err
}

// send delivers one event within ten seconds, without following redirects.
// No request URL, response body or HTTP error text reaches diagnostics.
func (c *Control) send(ctx context.Context, event *sentry.Event) bool {
	ok, _ := c.deliverReport(ctx, event)
	return ok
}

func (c *Control) deliverReport(ctx context.Context, event *sentry.Event) (ok bool, retry time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()
	record := &recorder{next: c.transport}
	transport := sentry.NewHTTPSyncTransport()
	transport.Configure(sentry.ClientOptions{Dsn: c.dsn, HTTPClient: &http.Client{Transport: record, Timeout: reportTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}})
	transport.SendEventWithContext(ctx, event)
	return record.status >= 200 && record.status <= 299, record.retry
}

func isReportModule(mod string) (relative string, inside bool) {
	for _, prefix := range reportModules {
		if rel, ok := strings.CutPrefix(mod, prefix); ok && (rel == "" || rel[0] == '/') {
			return rel, true
		}
	}
	return "", false
}

// isReportingFrame identifies logging and telemetry plumbing frames at the top
// of a captured stack so Sentry blames the real caller instead of Record.
func isReportingFrame(frame sentry.Frame) bool {
	switch frame.Module {
	case "github.com/sailry/sailry-harness/internal/node/telemetry":
		switch frame.Function {
		case "(*Control).Record", "(*Control).RecordWithTrace", "stack", "stackFromPCs":
			return true
		}
	case "github.com/sailry/sailry-harness/internal/node/logging":
		switch frame.Function {
		case "(*handler).Handle", "Emit", "(*Span).emit", "(*Span).Finish", "(*Span).Record":
			return true
		}
	case "github.com/sailry/sailry-harness/sdk/logging", "log/slog":
		return true
	case "github.com/sailry/sailry-harness/internal/desktop/kit":
		switch frame.Function {
		case "recordFailure", "RecordFailure", "RecordWarning", "Fail":
			return true
		}
	case "github.com/sailry/sailry-harness/internal/desktop/live":
		switch frame.Function {
		case "(*Runtime).report", "(*Runtime).reportKeys":
			return true
		}
	}
	return false
}

// stack is the reporting goroutine's own frames inside this module: package,
// function, module-relative file and line. Paths, source and variables of
// the machine never enter it.
func stack(trace *sentry.Stacktrace) *sentry.Stacktrace {
	if trace == nil {
		return nil
	}
	frames := trace.Frames
	if len(frames) > keptFrames {
		frames = frames[len(frames)-keptFrames:]
	}
	safe := &sentry.Stacktrace{Frames: []sentry.Frame{}}
	for _, frame := range frames {
		kept := sentry.Frame{Lineno: frame.Lineno}
		if symbol(frame.Module) {
			kept.Module = frame.Module
		}
		if symbol(frame.Function) {
			kept.Function = frame.Function
		}
		if relative, inside := isReportModule(frame.Module); inside {
			kept.InApp = true
			source := frame.AbsPath
			if source == "" && frame.Filename != "" && frame.Filename != "unknown" {
				source = frame.Filename
			}
			if source != "" {
				if name := path.Join(strings.TrimPrefix(relative, "/"), filepath.Base(source)); len(name) <= 512 && !strings.ContainsAny(name, "\\:") {
					kept.Filename = name
				}
			}
		}
		safe.Frames = append(safe.Frames, kept)
	}
	for len(safe.Frames) > 1 && isReportingFrame(safe.Frames[len(safe.Frames)-1]) {
		safe.Frames = safe.Frames[:len(safe.Frames)-1]
	}
	return safe
}

// stackFromPCs builds a sanitized Sentry stacktrace (oldest-first) from
// captured program counters.
func stackFromPCs(pcs []uintptr) *sentry.Stacktrace {
	if len(pcs) == 0 {
		return nil
	}
	iter := runtime.CallersFrames(pcs)
	var frames []sentry.Frame
	for {
		f, more := iter.Next()
		if f.Function != "" || f.File != "" || f.Line != 0 {
			frames = append(frames, sentry.NewFrame(f))
		}
		if !more {
			break
		}
	}
	if len(frames) == 0 {
		return nil
	}
	for left, right := 0, len(frames)-1; left < right; left, right = left+1, right-1 {
		frames[left], frames[right] = frames[right], frames[left]
	}
	return stack(&sentry.Stacktrace{Frames: frames})
}

func symbol(value string) bool {
	if value == "" || len(value) > 1024 {
		return false
	}
	for _, b := range []byte(value) {
		if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte(" _.:$<>{},()&;[]?!'*+-/", b) >= 0) {
			return false
		}
	}
	return true
}

// event is the one shape every report has. kind is "diagnostic" for the
// report a controller asked for, "operation" for a failed operation, "hang"
// for an interface thread that stopped answering and "crash" for the fatal
// panic that ended the previous run.
// Only fields that pass logging.Remote are included.
func (c *Control) eventLocked(kind string, fields logging.Fields, trace *sentry.Stacktrace) *sentry.Event {
	text := func(key, fallback string) string {
		if value, found := fields[key].(string); found {
			return value
		}
		return fallback
	}
	message, level := "runtime.diagnostics:requested", sentry.LevelInfo
	if kind != "diagnostic" {
		message, level = text("area", "runtime")+"."+text("operation", "operation")+":"+text("code", "internal"), sentry.LevelError
		if stage := text("stage", ""); stage != "" && (fields["area"] == "command" || fields["area"] == "link" || fields["operation"] == "appearance_save_failed") {
			message += ":" + stage
		}
		// Use only the same bounded classifications we use for grouping.
		for _, key := range []string{"configuration_reason", "reason_code", "reason", "cause_code", "upstream_error_class"} {
			if value := text(key, ""); value != "" && value != text("code", "") {
				message += ":" + value
			}
		}
		if kind == "model_recovery" {
			message += ":recovered"
		}
		if origin := text("origin_operation", ""); origin != "" && origin != text("operation", "") {
			message += ":" + origin
		}
		if tool := text("tool", ""); tool != "" {
			message += ":" + tool
		}
	}
	if kind == "crash" {
		level = sentry.LevelFatal
	}
	if kind == "model_recovery" {
		level = sentry.LevelWarning
	}
	hash := blake3.New(32, nil)
	hash.Write([]byte(kind))
	for _, key := range []string{"area", "code", "operation", "origin_operation", "tool", "stage", "reason", "command_stage", "host_update_stage", "configuration_reason", "reason_code", "cause_code", "upstream_error_class", "package", "plugin_version"} {
		if value, found := fields[key]; found {
			encoded, _ := json.Marshal(value)
			hash.Write([]byte(key))
			hash.Write(encoded)
		}
	}
	// Frames group by function, not line, so an unchanged failure keeps its
	// group when a release moves the code around it.
	if trace != nil && fields["reason_code"] == nil && fields["reason"] == nil && fields["cause_code"] == nil {
		for _, frame := range trace.Frames {
			hash.Write([]byte(frame.Module + frame.Function + frame.Filename))
			hash.Write([]byte{0})
		}
	}
	event := &sentry.Event{
		EventID:     sentry.EventID(strings.ReplaceAll(uuid.NewString(), "-", "")),
		Timestamp:   time.Now().UTC(),
		Level:       level,
		Logger:      "sailry",
		Platform:    "native",
		Message:     message,
		Release:     c.release,
		Environment: c.channel,
		Fingerprint: []string{hex.EncodeToString(hash.Sum(nil))},
		Tags:        c.tagsLocked(),
		Sdk:         sentry.SdkInfo{Name: "Sailry", Version: "1"},
	}
	for _, tag := range []struct{ field, name string }{
		{"reason_code", "sailry.reason_code"},
		{"origin_operation", "sailry.origin_operation"},
		{"tool", "sailry.tool"},
		{"stage", "sailry.stage"},
		{"reason", "sailry.reason"},
		{"command_stage", "sailry.command_stage"},
		{"host_update_stage", "sailry.host_update_stage"},
		{"retry_outcome", "sailry.retry_outcome"},
		{"cause_code", "sailry.cause_code"},
		{"response_format", "sailry.response_format"},
		{"upstream_error_class", "sailry.upstream_error_class"},
	} {
		if value, ok := fields[tag.field].(string); ok && value != "" {
			event.Tags[tag.name] = value
		}
	}
	if len(fields) > 0 {
		// sentry-go's event has no free "extra" object; the public fields
		// travel as one context.
		event.Contexts = map[string]sentry.Context{"sailry": sentry.Context(fields)}
	}
	if kind != "diagnostic" {
		handled, mechanism := kind == "operation" || kind == "model_recovery", "tracing"
		if !handled {
			mechanism = kind
		}
		event.Exception = []sentry.Exception{{Type: "SailryError", Value: message, Stacktrace: trace, Mechanism: &sentry.Mechanism{Type: mechanism, Handled: &handled}}}
		for _, crumb := range c.breadcrumbs {
			event.Breadcrumbs = append(event.Breadcrumbs, &sentry.Breadcrumb{Type: "log", Category: "sailry", Level: sentry.LevelWarning, Timestamp: crumb.at, Data: map[string]any(crumb.fields)})
		}
	}
	return event
}

const burstCount = 10

// One expected guide race is a warning. Report the threshold crossing only
// once per cause per five-minute window, without counting individual users.
func (c *Control) queueBurstLocked(fields logging.Fields, now time.Time) bool {
	if fields["area"] != "command" || fields["operation"] != "guide_queued_turn" || fields["phase"] != logging.Failed ||
		(fields["code"] != "conflict" && fields["code"] != "revision_conflict") {
		return false
	}
	reason, _ := fields["reason_code"].(string)
	switch reason {
	case "queue_revision_changed", "queue_item_not_pending", "queue_input_consumed", "recipient_stopping", "recipient_not_running":
	default:
		return false
	}
	return c.burstLocked(reason, now)
}

// Only closed sets of queue and model reasons may allocate counters.
func (c *Control) burstLocked(reason string, now time.Time) bool {
	if c.bursts == nil {
		c.bursts = make(map[string]limit)
	}
	entry := c.bursts[reason]
	if entry.start.IsZero() || now.Sub(entry.start) >= 5*time.Minute {
		entry = limit{start: now}
	}
	entry.count++
	c.bursts[reason] = entry
	return entry.count == burstCount
}

// Keep one copy of consecutive identical warnings. A breadcrumb must never
// carry a reference that links a later, unrelated report to this delivery.
func (c *Control) rememberLocked(safe logging.Fields, now time.Time) {
	delete(safe, "report_ref")
	if len(safe) == 0 {
		return
	}
	last := len(c.breadcrumbs) - 1
	if last >= 0 && maps.Equal(c.breadcrumbs[last].fields, safe) {
		c.breadcrumbs[last].at = now.UTC()
		return
	}
	c.breadcrumbs = append(c.breadcrumbs, breadcrumb{at: now.UTC(), fields: safe})
	if len(c.breadcrumbs) > keptBreadcrumbs {
		c.breadcrumbs = c.breadcrumbs[1:]
	}
}

// Record receives the log's warnings and errors. While error reports are
// on, a warning is kept for the next report and a failed operation is
// reported, at most ten times an hour for one fingerprint. While they are
// off it does nothing.
func (c *Control) Record(level slog.Level, fields logging.Fields) {
	c.RecordWithTrace(level, fields, nil)
}

// RecordWithTrace is Record with optional origin stack PCs captured when the
// underlying error was created.
func (c *Control) RecordWithTrace(level slog.Level, fields logging.Fields, pcs []uintptr) {
	c.mu.Lock()
	if !c.errorsLocked() || c.closing {
		c.mu.Unlock()
		return
	}
	safe := logging.Remote(fields)
	if safe["code"] == string(protocol.ErrorCodeCancelled) || safe["reason_code"] == "model_not_configured" {
		c.mu.Unlock()
		return
	}
	now := time.Now()
	reason, _ := safe["configuration_reason"].(string)
	switch {
	case modelRecovery(safe):
		// Remote only retains an outcome together with a known reason.
		if !c.burstLocked(safe["reason_code"].(string), now) {
			c.rememberLocked(safe, now)
			c.mu.Unlock()
			return
		}
		safe["count"] = uint64(burstCount)
	case level == slog.LevelWarn && c.queueBurstLocked(safe, now):
		safe["count"] = uint64(burstCount)
	case level < slog.LevelError || protocol.ConfigurationReason(reason).Expected():
		c.rememberLocked(safe, now)
		c.mu.Unlock()
		return
	case safe["phase"] != logging.Failed:
		c.mu.Unlock()
		return
	}
	// Saturation is common when the collector is offline. Drop before
	// symbolizing stacks or copying the breadcrumb history under the lock.
	if c.inFlight >= reportsInFlight {
		c.mu.Unlock()
		return
	}
	trace := stackFromPCs(pcs)
	if trace == nil || len(trace.Frames) == 0 {
		trace = stack(sentry.NewStacktrace())
	}
	event := c.eventLocked(operationKind(safe), safe, trace)
	if !c.admitLocked(event.Fingerprint[0], now) {
		c.mu.Unlock()
		return
	}
	c.inFlight++
	c.reports.Add(1)
	scope, queue := c.errorScope, c.retry
	c.mu.Unlock()
	go func() {
		defer c.reports.Done()
		c.mu.Lock()
		allowed := c.errorsLocked() && scope.Err() == nil
		c.mu.Unlock()
		if allowed {
			if _, delay := c.deliverReport(scope, event); delay > 0 && queue != nil && scope.Err() == nil {
				queue.offer(event, delay)
			}
		}
		c.mu.Lock()
		c.inFlight--
		c.mu.Unlock()
	}()
}

func modelRecovery(fields logging.Fields) bool {
	return fields["area"] == "agent" && fields["operation"] == "model_request" && fields["phase"] == logging.Completed && fields["retry_outcome"] == "recovered"
}

func operationKind(fields logging.Fields) string {
	if modelRecovery(fields) {
		return "model_recovery"
	}
	return "operation"
}

// Diagnostics sends the one report a controller asked for: the anonymous
// identity, release, channel, application, product, system and architecture,
// with the active log's recent records reduced to their public fields. It never
// carries requests, responses, prompts or file contents. The two switches do
// not gate it: only the environment's opt-outs and a missing endpoint do.
func (c *Control) Diagnostics(ctx context.Context) error {
	return c.diagnostics(ctx, "")
}

// IncidentDiagnostics requires a selected error from this consent epoch.
func (c *Control) IncidentDiagnostics(ctx context.Context, ref string) error {
	if !logging.ValidReportRef(ref) {
		return unavailable()
	}
	return c.diagnostics(ctx, ref)
}

func (c *Control) diagnostics(ctx context.Context, ref string) error {
	c.mu.Lock()
	permitted, scope := c.permittedLocked() && c.dsn != "" && !c.closing, c.identityScope
	since := c.errorsSince
	if ref != "" {
		permitted, scope = permitted && c.errorsLocked(), c.errorScope
	}
	c.mu.Unlock()
	if !permitted {
		return unavailable()
	}
	current, err := logging.CurrentFile()
	if err != nil {
		return unavailable()
	}
	var tail []byte
	var fields logging.Fields
	if ref == "" {
		tail, err = logging.Tail(current)
	} else {
		if cutoff := time.Now().Add(-15 * time.Minute); cutoff.After(since) {
			since = cutoff
		}
		tail, err = logging.IncidentTail(current, ref, since)
		fields = logging.Fields{"report_ref": ref}
	}
	if err != nil {
		return unavailable()
	}
	c.mu.Lock()
	if scope.Err() != nil {
		c.mu.Unlock()
		return unavailable()
	}
	event := c.eventLocked("diagnostic", fields, nil)
	c.mu.Unlock()
	event.Attachments = []*sentry.Attachment{{Filename: "diagnostics.jsonl", ContentType: "application/x-ndjson", Payload: tail}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(scope, cancel)()
	if !c.send(ctx, event) {
		return unavailable()
	}
	return nil
}
