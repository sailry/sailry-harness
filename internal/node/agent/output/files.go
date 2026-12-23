package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const fileBytes = 48 * 1024
const fileLineBytes = 2 * 1024

type fileRange struct {
	first, last uint64
	sparse      bool
}
type fileReads map[string][]fileRange

// RepeatedPages estimates exact page repeats for pressure accounting only.
// File rendering still tracks the actual visible intervals independently.
// Decode only on the first repeat of a result, not on every unique page.
type RepeatedPages map[string]pageEstimate

type pageEstimate struct {
	raw               json.RawMessage
	checked, reusable bool
}

func (pages RepeatedPages) Seen(revision string, raw json.RawMessage) bool {
	if len(revision) != 64 || len(raw) == 0 {
		return false
	}
	estimate, ok := pages[revision]
	if !ok || !bytes.Equal(estimate.raw, raw) {
		pages[revision] = pageEstimate{raw: raw}
		return false
	}
	if !estimate.checked {
		var result struct {
			Kind string             `json:"kind"`
			Data protocol.FileLines `json:"data"`
		}
		page := &result.Data
		estimate.checked = true
		estimate.reusable = json.Unmarshal(raw, &result) == nil && result.Kind == "file_lines" && page.Path != "" && page.Revision != "" && !page.Truncated && contiguousRows(page.Lines) && !slices.ContainsFunc(page.Lines, func(line protocol.FileLine) bool { return len(line.Text) > fileLineBytes })
		pages[revision] = estimate
	}
	return estimate.reusable
}

func filePreview(original map[string]any, source map[string]any, reads *fileReads) (string, bool) {
	var page protocol.FileLines
	if json.Unmarshal([]byte(encoded(original["data"])), &page) != nil {
		return "", false
	}
	key := page.Path + "\x00" + page.Revision
	var body strings.Builder
	// Only contiguous rows with a stable identity can establish coverage. A
	// sparse or out-of-order page must not suppress an unread gap.
	track := reads != nil && page.Path != "" && page.Revision != "" && !page.Truncated && contiguousRows(page.Lines)
	if track {
		first, last := page.Lines[0].Number, page.Lines[len(page.Lines)-1].Number
		for _, previous := range (*reads)[key] {
			if previous.first <= first && first <= previous.last {
				if last <= previous.last {
					return unchangedFile(page, first, last, source), true
				}
				fmt.Fprintf(&body, "Lines %d–%d unchanged from earlier visible reads; only new lines follow.\n", first, previous.last)
				page.Lines = page.Lines[previous.last-first+1:]
				break
			}
		}
	}
	bytes, lines := len(encoded(body.String()))-2, lineCount(body.String())
	shortened := false
	var shown *fileRange
	var budget previewBudget
	next := page.NextOffset
	for index, line := range page.Lines {
		if index >= MaxLines {
			break
		}
		if line.Number == 0 {
			return "", false
		}
		following := page.NextOffset
		if index+1 < len(page.Lines) {
			if page.Lines[index+1].Number == 0 {
				return "", false
			}
			n := page.Lines[index+1].Number - 1
			following = &n
		}
		row, omitted := fileRow(line, page.Truncated)
		rowBytes := len(encoded(row)) - 2
		rowLines := lineCount(row)
		rangeValue := &fileRange{first: page.Lines[0].Number, last: line.Number, sparse: line.Number-page.Lines[0].Number != uint64(index)}
		rangeValue.sparse = rangeValue.sparse || shown != nil && shown.sparse
		layout := previewLayout{digits: decimalWidth(line.Number), nextDigits: continuationWidth(following), sparse: rangeValue.sparse, shortened: shortened || omitted}
		if !budget.fits(layout, bytes+rowBytes, lines+rowLines, fileBytes, func() string {
			return renderFile(page, "", rangeValue, shortened || omitted, following, source)
		}) {
			break
		}
		body.WriteString(row)
		bytes += rowBytes
		lines += rowLines
		shortened = shortened || omitted
		shown = rangeValue
		next = following
	}
	if len(page.Lines) > 0 && shown == nil {
		return "", false
	}
	projected := renderFile(page, body.String(), shown, shortened, next, source)
	if len(encoded(projected)) > fileBytes {
		return "", false
	}
	if track && !shortened && shown != nil {
		if *reads == nil {
			*reads = fileReads{}
		}
		merged := *shown
		ranges := slices.DeleteFunc((*reads)[key], func(r fileRange) bool {
			if r.last < merged.first-1 || merged.last < r.first-1 {
				return false
			}
			merged.first, merged.last = min(r.first, merged.first), max(r.last, merged.last)
			return true
		})
		(*reads)[key] = append(ranges, merged)
	}
	return projected, true
}
func fileRow(line protocol.FileLine, truncated bool) (string, bool) {
	content, ending := line.Text, " [no trailing newline]\n"
	if truncated {
		ending = " [source line truncated]\n"
	} else if strings.HasSuffix(content, "\r\n") {
		content = strings.TrimSuffix(content, "\r\n")
		ending = "\r\n"
	} else if strings.HasSuffix(content, "\n") {
		content = strings.TrimSuffix(content, "\n")
		ending = "\n"
	}
	end := len(content)
	if end > fileLineBytes {
		end = headBytes(content, fileLineBytes)
	}
	row := fmt.Sprintf("%d\t%s", line.Number, content[:end])
	if end < len(content) {
		row += fmt.Sprintf(" [... %d content bytes omitted from this line ...]", len(content)-end)
	}
	return row + ending, end < len(content)
}
func renderFile(page protocol.FileLines, body string, shown *fileRange, shortened bool, next *uint64, source map[string]any) string {
	value := ""
	if shown != nil && shown.sparse {
		value = fmt.Sprintf("%s\nSelected lines between %d and %d; %d bytes; revision %s\n", page.Path, shown.first, shown.last, page.Size, page.Revision)
	} else if shown != nil {
		value = fmt.Sprintf("%s\nLines %d–%d; %d bytes; revision %s\n", page.Path, shown.first, shown.last, page.Size, page.Revision)
	} else {
		value = fmt.Sprintf("%s\nNo lines at offset=%d; %d bytes; revision %s\n", page.Path, page.Offset, page.Size, page.Revision)
	}
	value += body
	if page.Truncated {
		value += "The source line exceeds the read_file byte limit; its omitted suffix is not in the saved tool output\n"
		if shortened {
			value += "For the saved line prefix, use read_tool_output with output, offset=0 and limit\n"
		}
	} else if shortened {
		value += "For omitted line text, use read_tool_output with output, offset=0 and limit for the original result JSON\n"
	}
	if next != nil {
		value += nextFilePage(*next)
	}
	value += encoded(map[string]any{"output": source, "next_offset": next, "truncated": page.Truncated})
	return value
}

func nextFilePage(offset uint64) string {
	return fmt.Sprintf("Next file page: read_file with offset=%d (do not use read_tool_output for live file lines; it only recovers the saved result JSON)\n", offset)
}

func contiguousRows(lines []protocol.FileLine) bool {
	for i, line := range lines {
		if line.Number == 0 || line.Number-lines[0].Number != uint64(i) {
			return false
		}
	}
	return len(lines) > 0
}

func unchangedFile(page protocol.FileLines, first, last uint64, source map[string]any) string {
	value := fmt.Sprintf("%s\nLines %d–%d are unchanged since an earlier read_file result in this conversation; revision %s\n", page.Path, first, last, page.Revision)
	if page.NextOffset != nil {
		value += nextFilePage(*page.NextOffset)
	}
	return value + encoded(map[string]any{"output": source, "next_offset": page.NextOffset})
}
func pagePreview(value any) (string, bool) {
	fields := object(value)
	if len(fields) != 6 || fields["kind"] != nil {
		return "", false
	}
	var page protocol.ToolOutputOutputPage
	if json.Unmarshal([]byte(encoded(value)), &page) != nil || !validOutputReference(page.Output.Call, page.Output.Revision) ||
		page.Offset > ^uint64(0)-uint64(len(page.Text)) {
		return "", false
	}
	render := func(body string, end uint64, next *uint64) string {
		return fmt.Sprintf("Result bytes %d–%d of %d\n%s\n%s", page.Offset, end, page.TotalBytes, body, encoded(map[string]any{
			"output": page.Output, "next_offset": next, "read": "read_tool_output with the same output and next_offset",
		}))
	}
	end := page.Offset + uint64(len(page.Text))
	if full := render(page.Text, end, page.NextOffset); lineCount(full) <= MaxLines && len(commandJSON(textEnvelope(full))) <= MaxBytes {
		return full, true
	}
	overhead := render("", end, &end)
	bytes := MaxBytes - len(commandJSON(textEnvelope(overhead)))
	lines := MaxLines - lineCount(overhead)
	if bytes <= 0 || lines <= 0 {
		return "", false
	}
	shown := fitEncodedText(page.Text, bytes, lines, false)
	if shown == "" {
		return "", false
	}
	end = page.Offset + uint64(len(shown))
	return render(shown, end, &end), true
}

func textEnvelope(text string) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}
}
func editPreview(original map[string]any) (string, bool) {
	var written protocol.FileWritten
	if json.Unmarshal([]byte(encoded(original["data"])), &written) != nil || written.Excerpt == nil {
		return "", false
	}
	return fmt.Sprintf("%s\nEdited; %d bytes; revision %s\n", written.Path, written.Size, written.Revision) + renderExcerpt(*written.Excerpt), true
}
func renderExcerpt(excerpt protocol.FileExcerpt) string {
	value := ""
	for _, hunk := range excerpt.Hunks {
		if len(hunk.Lines) == 0 {
			continue
		}
		value += fmt.Sprintf("Lines %d–%d\n", hunk.Lines[0].Number, hunk.Lines[len(hunk.Lines)-1].Number)
		for _, line := range hunk.Lines {
			content := line.Text
			if strings.HasSuffix(content, "\n") {
				content = strings.TrimSuffix(strings.TrimSuffix(content, "\n"), "\r")
			}
			value += fmt.Sprintf("%d\t%s\n", line.Number, content)
		}
		if hunk.Shortened {
			value += "[Some lines or text in this region are omitted]\n"
		}
	}
	if excerpt.Omitted > 0 {
		value += fmt.Sprintf("%d more edited regions omitted; read_file shows them\n", excerpt.Omitted)
	}
	return value
}
func changesPreview(original map[string]any) (string, bool) {
	var changes protocol.FileChanges
	if json.Unmarshal([]byte(encoded(original["data"])), &changes) != nil {
		return "", false
	}
	applied := false
	for _, file := range changes.Files {
		applied = applied || file.Status == protocol.ChangeStatusApplied
	}
	value := ""
	switch changes.Status {
	case protocol.ChangesStatusApplied:
		value = "All changes applied\n"
	case protocol.ChangesStatusRejected:
		value = "No changes applied; no file content was changed\n"
	case protocol.ChangesStatusPartial:
		if applied {
			value = "Changes partially applied; writing stopped at the first failure and earlier files were not rolled back\n"
		} else {
			value = "Outcome unknown; writing stopped at an uncertain entry\n"
		}
	}
	for _, file := range changes.Files {
		value += file.Path
		if file.Destination != nil {
			value += " -> " + *file.Destination
		}
		value += ": "
		switch file.Status {
		case protocol.ChangeStatusApplied:
			switch file.Kind {
			case protocol.ChangeKindAdded:
				value += "created"
			case protocol.ChangeKindModified:
				value += "modified"
			case protocol.ChangeKindRenamed:
				value += "moved"
			case protocol.ChangeKindDeleted:
				value += "moved to Trash"
			}
			if file.Size != nil {
				value += fmt.Sprintf("; %d bytes", *file.Size)
			}
			if file.Revision != nil {
				value += "; revision " + *file.Revision
			}
			value += "\n"
		case protocol.ChangeStatusFailed, protocol.ChangeStatusUnknown:
			label := "failed"
			if file.Status == protocol.ChangeStatusUnknown {
				label = "outcome unknown"
			}
			code, reason := "", ""
			if file.Error != nil {
				code = string(file.Error.Code)
				reason = file.Error.Message
			}
			value += fmt.Sprintf("%s (%s): %s\n", label, code, reason)
			if file.Status == protocol.ChangeStatusUnknown {
				value += "Inspect this file before retrying\n"
			}
		case protocol.ChangeStatusNotAttempted:
			value += "not attempted\n"
		}
		if file.Excerpt != nil {
			value += renderExcerpt(*file.Excerpt)
		}
	}
	return value, true
}
