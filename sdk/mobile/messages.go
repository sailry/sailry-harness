package mobile

import (
	"fmt"
)

// Step preserves the host state even when tasks finish out of order.
type Step struct{ Description, State string }

// Attachment carries the immutable host descriptor. Generated images need
// the complete image reference for session-scoped downloads.
type Attachment struct {
	Item, Image Object
	Reference   string
}

func (a Attachment) Name() string      { return String(ObjectAt(a.Item, "spec"), "name") }
func (a Attachment) MediaType() string { return String(ObjectAt(a.Item, "spec"), "media_type") }

// Message is one visible input, reply or progress update. Turn identifies
// the owning run and can be used to stop ongoing work.
type Message struct {
	// InputTurn identifies the submitted input, even when joined to another
	// executing Turn. Older cached rows only have Turn.
	InputTurn                        string `json:",omitempty"`
	ID, Turn, Author, Text, Worktree string
	Result                           *TurnResult
	Retry                            *Retry
	Deliveries                       []Delivery
	User, Running, Queued, LongTask  bool
	Activity                         []Activity
	Tools                            []string
	Calls                            []Object
	Files                            []Attachment
	QueueItem                        Object
	Steps                            []Step
	Completed                        int
}

// Submission returns the turn named by the user's admission receipt.
func (m *Message) Submission() string {
	if !m.User {
		return ""
	}
	if m.InputTurn != "" {
		return m.InputTurn
	}
	return m.Turn
}

// Messages reads the inline watch_conversation view. It follows the client
// timeline and segment order, keeping joined input and in-flight drafts at
// their canonical positions. Each result replaces the previous message list.
func Messages(view Object) []Message {
	return messages(view, false)
}

// ConciseMessages keeps tool work in transcript order and retains only
// summaries and published items, never private tool arguments or output.
func ConciseMessages(view Object) []Message {
	return messages(view, true)
}

func messages(view Object, concise bool) []Message {
	snapshot := ObjectAt(view, "snapshot")
	page := ObjectAt(snapshot, "page")
	runs := map[string]Object{}
	for _, run := range Objects(page, "runs") {
		runs[String(run, "turn")] = run
	}
	entries := map[string]Object{}
	for _, entry := range Objects(page, "entries") {
		entries[String(entry, "id")] = entry
	}
	calls := map[string][]Object{}
	for _, call := range Objects(view, "calls") {
		if call["hidden"] == true {
			continue
		}
		id := String(call, "turn")
		calls[id] = append(calls[id], call)
	}
	deliveries := publishedItems(view, page, runs)
	var messages []Message
	timeline, _ := view["timeline"].([]any)
	segments := ObjectAt(view, "segments")
	for _, raw := range timeline {
		turn, _ := raw.(string)
		run := runs[turn]
		if run == nil || run["kind"] == "compaction" || run["status"] == "queued" {
			continue
		}
		start := len(messages)
		extra := turnStatus(turn, run, calls[turn])
		var work *workSummary
		if concise && len(extra.Calls) > 0 {
			work = groupWork(extra.Calls, entries)
			extra.Tools, extra.Calls = nil, nil
		}
		for i, segment := range Objects(segments, turn) {
			messages = appendSegment(messages, turn, i, segment, entries, work)
		}
		if work != nil {
			messages = work.finish(messages, turn)
		}
		for j := start; j < len(messages); j++ {
			if messages[j].Text != "" && !messages[j].User {
				messages[j].Worktree = String(run, "worktree")
			}
		}
		extra.Deliveries = deliveries[turn]
		author := ""
		if len(messages) > start && !messages[len(messages)-1].User {
			last := &messages[len(messages)-1]
			author = last.Author
			last.Deliveries = extra.Deliveries
			last.LongTask = extra.LongTask
			last.Running, last.Tools, last.Steps, last.Completed, last.Calls = extra.Running, extra.Tools, extra.Steps, extra.Completed, extra.Calls
		} else if extra.Running || len(extra.Tools)+len(extra.Steps)+len(extra.Deliveries) > 0 {
			messages = append(messages, extra)
		}
		if result := turnResult(run); result != nil {
			messages = append(messages, Message{ID: turn + "/error", Turn: turn, Author: author, Text: String(ObjectAt(run, "error"), "message"), Result: result})
		}
	}
	// The queue can be reordered independently of the timeline. A pending
	// turn becomes a normal transcript input only after the node claims it.
	queue := Objects(ObjectAt(page, "queue"), "items")
	var displayed map[string]bool
	if len(queue) > 0 {
		displayed = make(map[string]bool)
		for i := range messages {
			if id := messages[i].Submission(); id != "" {
				displayed[id] = true
			}
		}
	}
	for _, item := range queue {
		turn := String(item, "turn")
		run := runs[turn]
		if turn == "" || displayed[turn] || item["notice"] == true || item["kind"] != "task" || run["turn_origin"] != nil || run != nil && run["status"] != "queued" {
			continue
		}
		text := String(item, "preview")
		if item["truncated"] == true {
			text += "…"
		}
		if files := attachments(item); text != "" || len(files) > 0 {
			messages = append(messages, Message{ID: turn + "/queued", Turn: turn, User: true, Queued: true, Text: text, Files: files, QueueItem: item})
		}
	}
	return messages
}

func attachments(input Object) []Attachment {
	var files []Attachment
	for _, item := range Objects(input, "attachments") {
		if String(ObjectAt(item, "spec"), "name") != "" {
			files = append(files, Attachment{Item: item})
		}
	}
	return files
}

func appendSegment(messages []Message, turn string, i int, segment Object, entries map[string]Object, work *workSummary) []Message {
	for j, input := range Objects(segment, "inputs") {
		msg := ObjectAt(input, "message")
		sender := ObjectAt(msg, "external_sender")
		text, files := String(msg, "text"), attachments(input)
		if text != "" || len(files) > 0 {
			messages = append(messages, Message{ID: fmt.Sprintf("%s/input/%d/%d", turn, i, j), Turn: turn, InputTurn: String(input, "turn"), User: sender == nil, Author: String(sender, "name"), Text: text, Files: files})
		}
	}
	for j, row := range Objects(segment, "rows") {
		part := ObjectAt(row, "part")
		if work != nil && (part["kind"] == "tool_call" || part["kind"] == "tool_result") {
			src := ObjectAt(row, "source")
			if call := work.take(src); call != nil {
				author := String(entries[String(src, "entry")], "speaker")
				if len(work.group) > 0 && author != "" && author != work.author {
					messages = work.flush(messages, turn)
				}
				if len(work.group) == 0 {
					work.author = author
					work.key = fmt.Sprintf("%s/work/%d/%d", turn, i, j)
				}
				work.group = append(work.group, call)
			}
			continue
		}
		text := String(part, "data")
		var files []Attachment
		var retry *Retry
		switch part["kind"] {
		case "resource":
			retry = modelRetry(ObjectAt(part, "data"))
			if retry == nil {
				continue
			}
		case "image":
			picture := ObjectAt(part, "data")
			if item := ObjectAt(picture, "attachment"); item != nil {
				files = []Attachment{{Item: item, Image: picture, Reference: imageReference(picture, entries)}}
			}
		case "text":
		default:
			continue
		}
		if text == "" && len(files) == 0 && retry == nil {
			continue
		}
		if work != nil {
			messages = work.flush(messages, turn)
		}
		entry := String(ObjectAt(row, "source"), "entry")
		messages = append(messages, Message{ID: fmt.Sprintf("%s/row/%d/%d", turn, i, j), Turn: turn, Author: String(entries[entry], "speaker"), Text: text, Files: files, Retry: retry})
	}
	if work != nil {
		messages = work.flush(messages, turn)
	}
	return messages
}

func turnStatus(turn string, run Object, calls []Object) Message {
	extra := Message{ID: turn + "/status", Turn: turn, LongTask: run["long_task"] == true, Running: run["status"] == "running" || run["status"] == "stopping"}
	for _, call := range calls {
		progress := ObjectAt(call, "progress")
		if progress == nil {
			if name := String(call, "name"); name != "" {
				extra.Tools = append(extra.Tools, name)
				extra.Calls = append(extra.Calls, call)
			}
			continue
		}
		extra.Steps, extra.Completed = nil, 0
		for _, step := range Objects(progress, "steps") {
			extra.Steps = append(extra.Steps, Step{String(step, "description"), String(step, "state")})
			if step["state"] == "completed" || step["state"] == "skipped" {
				extra.Completed++
			}
		}
	}

	return extra
}

func imageReference(picture Object, entries map[string]Object) string {
	parts := Objects(entries[String(picture, "entry")], "parts")
	n, valid := Integer(picture["part"])
	i, ok := Integer(picture["index"])
	if !valid || !ok || i < 0 || n < 0 || n >= int64(len(parts)) || parts[n]["kind"] != "tool_result" {
		return ""
	}
	if id := String(ObjectAt(parts[n], "data"), "id"); id != "" {
		return fmt.Sprintf("%s/%d", id, i)
	}
	return ""
}
