package logging

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Masterminds/semver/v3"
	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// File, remote and diagnostic records share this single field policy. Local
// identifiers remain useful on disk but never leave the process.
type disclosure int

const (
	local disclosure = iota
	public
	version
)

var fields = []struct {
	name       string
	disclosure disclosure
}{
	{"area", public}, {"phase", public}, {"node", local}, {"caller", local}, {"request", local}, {"incident", local},
	{"plugin_version", local}, {"app_version", version}, {"platform", local}, {"exception", local}, {"session", local},
	{"turn", local}, {"worktree", local}, {"provider", local}, {"provider_name", local}, {"model", local},
	{"package", local}, {"digest", local}, {"settings_revision", local}, {"handler", local}, {"invocation", local},
	{"call", local}, {"artifact_id", local}, {"attachment_id", local}, {"revision", local}, {"command", local},
	{"operation", public}, {"origin_operation", local}, {"tool", local}, {"stage", local}, {"detail", local}, {"source_kind", local}, {"reason", local},
	{"command_stage", local}, {"host_update_stage", local}, {"configuration_reason", local}, {"reason_code", local}, {"report_ref", local},
	{"cause_code", public}, {"cause_component", local}, {"cause_category", local}, {"upstream_status", local},
	{"websocket_close_code", local}, {"attempt", local}, {"limit", local}, {"request_mode", local}, {"transport", local},
	{"connection_reused", local}, {"communication_outcome", local}, {"execution_outcome", local},
	{"recovery_decision", local}, {"wait_ms", local}, {"end_to_end_us", local}, {"rtt_ms", local}, {"generation", local},
	{"sequence", local}, {"fallback_reason", local}, {"continuation", local}, {"stream", local}, {"budget", local},
	{"parse_layer", local}, {"parse_category", local}, {"parse_cause", local}, {"parse_field", local},
	{"parse_event", local}, {"parse_line", local}, {"parse_column", local}, {"code", public}, {"status", local},
	{"duration_us", public}, {"first_token_us", local}, {"bytes", local}, {"count", public}, {"durable", local},
	{"elapsed_us", public}, {"last_content_us", local},
	{"retry_outcome", local}, {"attempts", local}, {"http_status", local},
	{"response_format", local}, {"upstream_error_class", local}, {"output_bytes_bucket", local},
	{"has_fence", local}, {"has_brace", local}, {"has_heading", local},
}

var known = func() map[string]bool {
	names := map[string]bool{}
	for _, field := range fields {
		names[field.name] = true
	}
	return names
}()

// Fields are a record's allowlisted values: strings, int64, uint64 and bool.
type Fields map[string]any

// collect keeps the allowlisted attributes. Strings lose control characters
// and everything after 256 characters; an empty string is no value.
func collect(record slog.Record) Fields {
	out := Fields{}
	record.Attrs(func(attr slog.Attr) bool {
		if !known[attr.Key] {
			return true
		}
		switch value := attr.Value.Resolve(); value.Kind() {
		case slog.KindString:
			// Do not allocate a rune slice proportional to a provider's error body.
			var text [256]rune
			n := 0
			for _, r := range value.String() {
				if unicode.IsControl(r) {
					continue
				}
				text[n] = r
				n++
				if n == len(text) {
					break
				}
			}
			if n > 0 {
				out[attr.Key] = string(text[:n])
			}
		case slog.KindInt64:
			out[attr.Key] = value.Int64()
		case slog.KindUint64:
			out[attr.Key] = value.Uint64()
		case slog.KindBool:
			out[attr.Key] = value.Bool()
		}
		return true
	})
	return out
}

func levelName(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return "ERROR"
	case level >= slog.LevelWarn:
		return "WARN"
	case level >= slog.LevelInfo:
		return "INFO"
	}
	return "DEBUG"
}

// line is one record as the file keeps it: time, level, application and the
// fields in the policy's order.
func line(at time.Time, level slog.Level, application string, values Fields) string {
	var text strings.Builder
	text.WriteString(at.UTC().Format("2006-01-02T15:04:05.000000Z"))
	text.WriteByte(' ')
	text.WriteString(levelName(level))
	text.WriteByte(' ')
	text.WriteString(application)
	for _, field := range fields {
		value, found := values[field.name]
		if !found {
			continue
		}
		text.WriteByte(' ')
		text.WriteString(field.name)
		text.WriteByte('=')
		switch value := value.(type) {
		case string:
			if bare(value) {
				text.WriteString(value)
			} else {
				encoded, _ := json.Marshal(value)
				text.Write(encoded)
			}
		case int64:
			text.WriteString(strconv.FormatInt(value, 10))
		case uint64:
			text.WriteString(strconv.FormatUint(value, 10))
		case bool:
			text.WriteString(strconv.FormatBool(value))
		}
	}
	text.WriteByte('\n')
	return text.String()
}

// bare reports whether a string reads back as itself without quotes.
func bare(value string) bool {
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '"' || r == '\\' || r == '=' {
			return false
		}
	}
	return !json.Valid([]byte(value))
}

func token(value string) bool {
	if value == "" || len(value) > 64 || value[0] < 'a' || value[0] > 'z' || strings.Contains(value, "..") {
		return false
	}
	for _, b := range []byte(value) {
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '.') {
			return false
		}
	}
	return true
}

// ValidReportRef accepts only canonical, random v4 references. In particular
// a request's timestamped v7 identifier is not a report reference.
func ValidReportRef(s string) bool {
	if len(s) != 36 {
		return false
	}
	id, err := uuid.Parse(s)
	return err == nil && id.Version() == 4 && id.Variant() == uuid.RFC4122 && id.String() == s
}

// Remote is the part of a record that may leave the process: public tokens
// and counters, a valid application version, and a package only as
// "third_party". Diagnostic stages and reasons use closed lists.
// Identifiers, names, details and paths never pass.
func Remote(values Fields) Fields {
	safe := Fields{}
	for _, field := range fields {
		if field.disclosure == local {
			continue
		}
		switch value := values[field.name].(type) {
		case string:
			if field.disclosure == version {
				if _, err := semver.StrictNewVersion(value); err != nil || len(value) > 64 {
					continue
				}
			} else if !token(value) {
				continue
			}
			safe[field.name] = value
		case int64, uint64, bool:
			if field.disclosure == public {
				safe[field.name] = value
			}
		}
	}
	if ref, _ := values["report_ref"].(string); safe["phase"] == Failed && ValidReportRef(ref) {
		safe["report_ref"] = ref
	}
	if safe["phase"] == Failed {
		switch reason, _ := values["reason_code"].(string); reason {
		case "draft_not_saveable", "selection_unmapped", "queue_revision_changed", "queue_item_not_pending", "queue_input_consumed", "queue_input_not_editable", "guidance_not_pending", "recipient_stopping", "recipient_not_running", "recipient_not_task", "recipient_is_source", "guidance_scope_mismatch",
			"tool_doom_loop", "turn_setup", "turn_resources", "turn_authorization", "turn_model", "turn_tools", "turn_history", "turn_prompt", "turn_compaction", "turn_inference", "turn_orchestration", "turn_cleanup", "turn_hooks", "turn_phases", "turn_routed_follow_up":
			safe["reason_code"] = reason
		}
		stage, _ := values["stage"].(string)
		if safe["area"] == "link" {
			switch stage {
			case "active", "dial", "reserve", "voucher", "identity", "inspect", "invitation", "publish", "redeem", "cancel":
				safe["stage"] = stage
			}
			switch reason, _ := values["reason"].(string); reason {
			case "dns", "timeout", "refused", "unreachable", "reset", "closed", "transport", "unverified", "http_429", "http_500", "http_502", "http_503", "http_504", "http_5xx":
				safe["reason"] = reason
			}
		}
		if (safe["area"] == "desktop" || safe["area"] == "command") && (safe["operation"] == "inspect_git" || safe["operation"] == "read_git_diff") {
			reason, _ := values["reason"].(string)
			if stage != "" && protocol.GitInspectionReason(reason).Stage() == stage && safe["code"] != string(protocol.ErrorCodeCancelled) {
				safe["stage"], safe["reason"] = stage, reason
			}
		} else if safe["area"] == "desktop" {
			if safe["operation"] == "appearance_save_failed" {
				reason, _ := values["reason"].(string)
				if themeInstallDiagnostic(stage, reason) && safe["code"] != string(protocol.ErrorCodeCancelled) {
					safe["stage"], safe["reason"] = stage, reason
				}
			} else if safe["operation"] == "preferences_save_failed" {
				reason, _ := values["reason"].(string)
				if preferencesWriteDiagnostic(stage, reason) && safe["code"] != string(protocol.ErrorCodeCancelled) {
					safe["stage"], safe["reason"] = stage, reason
				}
			} else {
				switch stage {
				case "preflight", "map_selection", "workspace_mutation", "file_search":
					safe["stage"] = stage
				}
			}
			if origin, _ := values["origin_operation"].(string); token(origin) {
				safe["origin_operation"] = origin
			}
		}
		if safe["area"] == "agent" {
			switch stage {
			case "setup", "resources", "authorization", "model_capture", "model_resolve", "tools", "history", "prompt", "compaction", "inference", "orchestration", "cleanup", "hooks", "phases", "routed_follow_up":
				safe["stage"] = stage
			}
			if tool, _ := values["tool"].(string); validRemoteTool(tool) {
				safe["tool"] = tool
			}
		}
		if safe["area"] == "command" && safe["code"] != string(protocol.ErrorCodeCancelled) {
			if safe["operation"] == "plugin_command" {
				// Only fixed service categories leave the process, never a plugin
				// name, handler, action string or arbitrary source kind.
				switch values["source_kind"] {
				case "request_plugin_http", "request_provider_http":
					safe["stage"] = "plugin_http"
				case "read_plugin_view", "read_plugin_settings", "read_plugin_mcp", "read_plugin_connection":
					safe["stage"] = "plugin_resources"
				case "generate_plugin_text", "resolve_plugin_model":
					safe["stage"] = "plugin_model"
				case "read_plugin_secret", "list_plugin_keys", "search_plugin_values":
					safe["stage"] = "plugin_storage"
				}
				// A retry has only the normalized category.
				switch stage {
				case "plugin_http", "plugin_resources", "plugin_model", "plugin_storage":
					safe["stage"] = stage
				}
			}
			switch stage {
			case "authorization", "receipt_lookup", "receipt_admit", "transaction", "record_events", "receipt_complete", "command_execute":
				safe["stage"] = stage
			case "wsl_discovery", "wsl_preflight", "wsl_release", "wsl_install":
				if safe["operation"] == "install_wsl_host" && safe["code"] == string(protocol.ErrorCodeUnavailable) {
					safe["stage"] = stage
					if stage == "wsl_preflight" {
						switch reason, _ := values["reason"].(string); reason {
						case "wsl_launch_failed", "wsl_platform_unsupported", "wsl_glibc_requirement",
							"wsl_systemd_disabled", "wsl_systemd_starting", "wsl_systemd_not_running",
							"wsl_user_manager_unavailable", "wsl_tool_unavailable", "wsl_service_exists", "wsl_files_exist":
							safe["reason"] = reason
						}
					}
				}
			case "session_roles", "session_config", "session_create", "session_association", "session_attachments", "session_queue", "session_read", "session_rename", "session_prepare":
				if safe["operation"] == "start_session" || safe["operation"] == "start_project_task" {
					safe["stage"] = stage
				}
			}
		}
		if safe["area"] == "command" && safe["operation"] == "update_ssh_host" && safe["code"] == string(protocol.ErrorCodeUnavailable) {
			switch stage, _ := values["host_update_stage"].(string); stage {
			case "host_check", "release_check", "download", "verification", "restart", "installation":
				safe["host_update_stage"] = stage
			}
		}
		if operation, _ := safe["operation"].(string); safe["area"] == "command" && SSHDiagnosticOperation(operation) {
			stage, _ := values["stage"].(string)
			reason, _ := values["reason"].(string)
			if stage != "" && protocol.SSHFailureReason(reason).Stage() == stage && safe["code"] != string(protocol.ErrorCodeCancelled) {
				safe["stage"], safe["reason"] = stage, reason
			}
		}
	}
	if name, _ := values["package"].(string); name != "" {
		safe["package"] = "third_party"
	}
	if reason, _ := values["configuration_reason"].(string); protocol.ConfigurationReason(reason).Known() {
		safe["configuration_reason"] = reason
	}
	if stage, _ := values["command_stage"].(string); stage == "admission" || stage == "completion" {
		safe["command_stage"] = stage
	}
	if safe["area"] == "agent" && safe["operation"] == "model_request" {
		outcome, _ := values["retry_outcome"].(string)
		if outcome == "failed" && safe["phase"] == Failed || outcome == "recovered" && safe["phase"] == Completed {
			switch reason, _ := values["reason_code"].(string); reason {
			case "model_not_configured", "model_authentication", "model_context_overflow", "model_rate_limited", "model_quota", "model_network", "model_unavailable", "model_invalid_request", "model_invalid_response", "model_unsupported", "model_other":
				if attempts, ok := boundedInteger(values["attempts"], 1, 1_000_000); ok && (outcome != "recovered" || attempts > 1) {
					safe["retry_outcome"], safe["reason_code"], safe["attempts"] = outcome, reason, attempts
					if status, ok := boundedInteger(values["http_status"], 100, 599); ok {
						safe["http_status"] = status
					}
					if format, _ := values["response_format"].(string); validResponseFormat(format) {
						safe["response_format"] = format
					}
					if class, _ := values["upstream_error_class"].(string); validUpstreamErrorClass(class) {
						safe["upstream_error_class"] = class
					}
				}
			}
		}
	}
	if safe["area"] == "agent" && safe["operation"] == "compaction_summary" && safe["phase"] == Failed {
		if format, _ := values["response_format"].(string); validResponseFormat(format) {
			safe["response_format"] = format
		}
		if bucket, _ := values["output_bytes_bucket"].(string); validOutputBytesBucket(bucket) {
			safe["output_bytes_bucket"] = bucket
		}
		for _, key := range []string{"has_fence", "has_brace", "has_heading"} {
			if value, ok := values[key].(bool); ok {
				safe[key] = value
			}
		}
	}
	return safe
}

func validResponseFormat(value string) bool {
	switch value {
	case "empty", "json", "html", "plain_text":
		return true
	default:
		return false
	}
}

func validUpstreamErrorClass(value string) bool {
	switch value {
	case "invalid_key", "forbidden", "quota", "rate_limit", "concurrency_limit",
		"overloaded", "context_overflow", "usage_missing", "html_gateway",
		"stream_interrupted", "truncated", "dial_timeout", "stream_stalled":
		return true
	default:
		return false
	}
}

func validOutputBytesBucket(value string) bool {
	switch value {
	case "empty", "tiny", "small", "medium", "large":
		return true
	default:
		return false
	}
}

func boundedInteger(value any, minimum, maximum uint64) (uint64, bool) {
	var number uint64
	switch value := value.(type) {
	case int64:
		if value < 0 {
			return 0, false
		}
		number = uint64(value)
	case uint64:
		number = value
	default:
		return 0, false
	}
	return number, number >= minimum && number <= maximum
}

// SSHDiagnosticOperation limits structured SSH failures to commands that
// open a connection or use one for a remote file operation.
func SSHDiagnosticOperation(operation string) bool {
	switch operation {
	case "check_ssh", "install_host", "update_ssh_host", "open_ssh_terminal", "run_ssh", "transfer_ssh",
		"browse_ssh_directory", "download_ssh_file", "finish_ssh_upload", "modify_ssh_file":
		return true
	}
	return false
}

func themeInstallDiagnostic(stage, reason string) bool {
	switch stage {
	case "validate_selection", "validate_manifest", "validate_snapshot":
		return reason == "invalid_package"
	case "verify_digest":
		return reason == "checksum_mismatch"
	case "download":
		return reason == "source_unavailable" || reason == "timeout"
	case "create_profile", "open_profile", "create_staging", "write", "backup", "publish", "restore":
		return fileFailureReason(reason)
	}
	return false
}

func preferencesWriteDiagnostic(stage, reason string) bool {
	switch stage {
	case "create_directory", "create_temp", "write", "sync", "close", "replace":
		return fileFailureReason(reason)
	}
	return false
}

func fileFailureReason(reason string) bool {
	switch reason {
	case "permission_denied", "not_found", "already_exists", "no_space", "file_locked", "other":
		return true
	}
	return false
}

// validRemoteTool accepts only explicitly classified tool tokens:
// "mcp", "third_party", "builtin.<ident>", or "official.<pack>.<ident>".
func validRemoteTool(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	if value == "mcp" || value == "third_party" {
		return true
	}
	if name, ok := strings.CutPrefix(value, "builtin."); ok {
		return token(name) && !strings.HasSuffix(name, ".")
	}
	if rest, ok := strings.CutPrefix(value, "official."); ok {
		pack, tool, found := strings.Cut(rest, ".")
		if !found || strings.HasSuffix(pack, "-") || strings.Contains(pack, "--") {
			return false
		}
		return lowerIdent(pack, '-') && lowerIdent(tool, '_')
	}
	return false
}

func lowerIdent(value string, extra byte) bool {
	if value == "" || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, b := range []byte(value) {
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == extra) {
			return false
		}
	}
	return true
}

const (
	tailLines  = 500
	tailWindow = 1024 * 1024
)

// Tail is the diagnostics attachment: the last records of the active file's
// final mebibyte, each reduced by Remote, one JSON object per line. An empty
// path gives an empty attachment.
func Tail(path string) ([]byte, error) {
	return tail(path, "", time.Time{})
}

// IncidentTail includes only a short window surrounding a specific error the
// user chose. Never fall back to sending the full log if the record expired.
func IncidentTail(path, ref string, since time.Time) ([]byte, error) {
	if !ValidReportRef(ref) || path == "" {
		return nil, ErrUnavailable
	}
	return tail(path, ref, since)
}

func tail(path, ref string, since time.Time) ([]byte, error) {
	if path == "" {
		return []byte{}, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	start := max(info.Size()-tailWindow, 0)
	if _, err = file.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, tailWindow))
	if err != nil {
		return nil, err
	}
	text := strings.ToValidUTF8(string(data), "\uFFFD")
	if start > 0 {
		_, text, _ = strings.Cut(text, "\n")
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if ref != "" {
		found := false
		for i := len(lines) - 1; i >= 0; i-- {
			if !strings.Contains(lines[i], ref) {
				continue
			}
			row, ok := parse(strings.TrimSuffix(lines[i], "\r"), since)
			if !ok || row["level"] != "ERROR" || row["report_ref"] != ref || row["area"] != "command" {
				continue
			}
			lines = lines[max(0, i-50):min(len(lines), i+21)]
			found = true
			break
		}
		if !found {
			return nil, ErrUnavailable
		}
	} else if len(lines) > tailLines {
		lines = lines[len(lines)-tailLines:]
	}
	out := []byte{}
	for _, entry := range lines {
		if values, valid := parse(strings.TrimSuffix(entry, "\r"), since); valid {
			// The selected reference belongs to the report context only.
			delete(values, "report_ref")
			encoded, err := json.Marshal(values)
			if err != nil {
				continue
			}
			out = append(append(out, encoded...), '\n')
		}
	}
	return out, nil
}

// parse reads a line this package wrote. Anything else is not a record.
func parse(entry string, since time.Time) (Fields, bool) {
	header := strings.SplitN(entry, " ", 4)
	if len(header) < 3 {
		return nil, false
	}
	if at, err := time.Parse(time.RFC3339Nano, header[0]); err != nil || at.Before(since) {
		return nil, false
	}
	level := header[1]
	if level != "ERROR" && level != "WARN" && level != "INFO" && level != "DEBUG" {
		return nil, false
	}
	if header[2] != "host" && header[2] != "desktop" {
		return nil, false
	}
	rest := ""
	if len(header) == 4 {
		rest = header[3]
	}
	values := Fields{}
	for rest != "" {
		key, tail, found := strings.Cut(rest, "=")
		if !found || key == "" || strings.ContainsFunc(key, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r == '_') }) {
			return nil, false
		}
		var value any
		used := 0
		if strings.HasPrefix(tail, `"`) {
			decoder := json.NewDecoder(strings.NewReader(tail))
			if decoder.Decode(&value) != nil {
				return nil, false
			}
			used = int(decoder.InputOffset())
		} else {
			used = strings.IndexByte(tail, ' ')
			if used < 0 {
				used = len(tail)
			}
			value = scalar(tail[:used])
		}
		if _, repeated := values[key]; repeated {
			return nil, false
		}
		values[key] = value
		rest = tail[used:]
		if rest != "" {
			if !strings.HasPrefix(rest, " ") {
				return nil, false
			}
			rest = rest[1:]
		}
	}
	values = Remote(values)
	values["level"], values["timestamp"] = level, header[0]
	return values, true
}

// scalar is an unquoted value: an integer, a boolean, or the text itself.
func scalar(text string) any {
	if value, err := strconv.ParseUint(text, 10, 64); err == nil {
		return value
	}
	if value, err := strconv.ParseInt(text, 10, 64); err == nil {
		return value
	}
	if text == "true" || text == "false" {
		return text == "true"
	}
	if json.Valid([]byte(text)) {
		// Floats, null and structures are not values this package writes.
		return nil
	}
	return text
}
