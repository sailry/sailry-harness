// Package prompt separates stable instructions from persisted turn context.
package prompt

import (
	"embed"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

//go:embed text/*.txt
var texts embed.FS

func text(name string) string {
	value, err := texts.ReadFile("text/" + name + ".txt")
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(string(value))
}

func Instruction(child bool, productPrompt string) string {
	productPrompt = strings.TrimSpace(productPrompt)
	if productPrompt == "" {
		productPrompt = text("default")
	}
	recipient := "parent"
	if child {
		recipient = "child"
	}
	return productPrompt + "\n\n" + text("baseline") + "\n\n" + text(recipient)
}
func Policy(mode protocol.WorkMode, permission protocol.Permission, child bool) string {
	if mode == protocol.WorkModePlan {
		if child {
			return text("plan-child")
		}
		return text("plan")
	}
	switch permission {
	case protocol.PermissionAsk:
		return text("ask")
	case protocol.PermissionSmart:
		return text("smart")
	case protocol.PermissionProject:
		return text("project")
	case protocol.PermissionFull:
		return text("full")
	}
	panic("invalid captured permission")
}
func Workflow(mode protocol.WorkMode, child, delegation bool) string {
	instruction := text("direct")
	if child {
		instruction = "Complete the delegated scope and report to the parent. Delegated children cannot create or control other agents."
	} else if delegation && mode == protocol.WorkModeFlagship {
		instruction = text("direct") + "\n\n" + text("flagship")
	} else if delegation {
		instruction = text("direct") + "\n\n" +
			"Complete focused or single-track work directly in this session without spawning subagents. " +
			"Delegation (`spawn_agent` / `guide_agent`) is available on demand only when the task genuinely splits into 2+ large, independent workstreams or requires heavy isolated investigation that would bloat this context. " +
			"If you delegate a slice, keep it tightly bounded (disjoint scope, known facts and locations, pass `overlap: true` when fanning out parallel slices), never duplicate or re-inspect the child's assigned scope in the parent, and treat un-truncated automatic completions as full results without calling `wait_agent`."
	} else {
		instruction = text("direct") + "\n\nDelegation is unavailable in this turn. Complete the task directly within the available capabilities."
	}
	return "Execution workflow\n" + instruction + "\nWorkflow guidance does not override captured tool permissions or read-only restrictions."
}

// System never includes current environment, time, turn title or user input.
func System(instruction string, context canonical.Context) string {
	return strings.Join(SystemParts(instruction, context), "\n\n")
}

// SystemParts keeps provenance on the same fragments used by serialization.
func SystemParts(instruction string, context canonical.Context) []string {
	parts := []string{instruction}
	for _, value := range []*string{context.Policy, context.Personal} {
		if value != nil && *value != "" {
			parts = append(parts, *value)
		}
	}
	if len(context.Guides) > 0 {
		parts = append(parts, text("guides"))
		keys := make([]string, 0, len(context.Guides))
		for key := range context.Guides {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			parts = append(parts, context.Guides[key].Content)
		}
	}
	return parts
}

// Part is one replaceable section of the current execution context.
type Part struct {
	Key            string
	Text           string
	RefreshOnInput bool
}

func Capture(parts []Part, owned []string) canonical.PromptContext {
	state := blake3.New(32, nil)
	values := map[string]string{}
	for _, part := range parts {
		values[part.Key] = digest(part.Text)
		for _, value := range []string{part.Key, part.Text} {
			var size [8]byte
			binary.LittleEndian.PutUint64(size[:], uint64(len(value)))
			state.Write(size[:])
			state.Write([]byte(value))
		}
	}
	retained := make([]string, 0, len(owned))
	for _, part := range owned {
		retained = append(retained, digest(part))
	}
	return canonical.PromptContext{State: fmt.Sprintf("%x", state.Sum(nil)), Parts: values, Retained: retained}
}
func digest(value string) string {
	sum := blake3.Sum256([]byte(value))
	return fmt.Sprintf("%x", sum[:])
}

// Pending emits changed sections, sections refreshed by a new input and unseen
// owner content. It derives state from the deltas still visible to the model.
func Pending(records []canonical.Record, parts []Part, owned []string) ([]Part, []string) {
	start := 0
	summary := -1
	boundary := ""
	visibility := map[string]bool{}
	for i, record := range records {
		if record.Kind == "compaction" {
			start, summary, boundary = i+1, i, ""
			switch value := record.Data.(type) {
			case *canonical.Compaction:
				boundary = value.Boundary
			case canonical.Compaction:
				boundary = value.Boundary
			}
		}
		if record.Kind == "operation" {
			var operation *canonical.Operation
			switch value := record.Data.(type) {
			case *canonical.Operation:
				operation = value
			case canonical.Operation:
				operation = &value
			}
			if operation != nil && operation.Kind == "visibility" {
				switch change := operation.Data.(type) {
				case *canonical.Visibility:
					visibility[change.Message] = change.AgentVisible
				case canonical.Visibility:
					visibility[change.Message] = change.AgentVisible
				}
			}
		}
	}
	// Rolling summaries are appended after the retained tail. Its context
	// remains present until the summary's boundary actually covers it.
	for i := 0; i < summary; i++ {
		if records[i].ID == boundary {
			start = i + 1
			break
		}
	}
	retained := map[string]bool{}
	type emittedPart struct {
		digest   string
		position int
	}
	latest := map[string]emittedPart{}
	lastInput := -1
	for position := start; position < len(records); position++ {
		record := &records[position]
		if record.Kind != "message" {
			continue
		}
		runtime := record.Metadata.Runtime
		visible := runtime == nil || runtime.AgentVisible
		if override, ok := visibility[record.ID]; ok {
			visible = override
		}
		if !visible {
			continue
		}
		if record.Provenance.Author == "user" {
			input := record.Metadata.Input
			if input == nil || input.Source == nil || *input.Source != canonical.InputNotice {
				lastInput = position
			}
		}
		if runtime != nil && runtime.TurnContext && runtime.Notes != nil && runtime.Notes.Context != nil {
			identity := runtime.Notes.Context
			for key, value := range identity.Parts {
				latest[key] = emittedPart{value, position}
			}
			for _, id := range identity.Retained {
				retained[id] = true
			}
		}
	}
	pending := make([]Part, 0, len(parts))
	for _, part := range parts {
		previous, present := latest[part.Key]
		delete(latest, part.Key)
		refresh := part.RefreshOnInput && part.Text != "" && present && lastInput > previous.position
		if refresh || previous.digest != digest(part.Text) && (present || part.Text != "") {
			pending = append(pending, part)
		}
	}
	var removed []string
	for key, value := range latest {
		if value.digest != digest("") {
			removed = append(removed, key)
		}
	}
	slices.Sort(removed)
	for _, key := range removed {
		pending = append(pending, Part{Key: key})
	}
	var additions []string
	for _, part := range owned {
		id := digest(part)
		if !retained[id] {
			additions = append(additions, part)
			retained[id] = true
		}
	}
	return pending, additions
}

func ContextMessage(turn protocol.TurnID, parts []Part, owned []string, now time.Time) *canonical.Record {
	if len(parts) == 0 && len(owned) == 0 {
		return nil
	}
	var sections []string
	if len(parts) != 0 {
		sections = append(sections, "Context updates replace earlier sections with the same name. Unchanged sections remain in effect.")
	}
	for _, part := range parts {
		value := part.Text
		if value == "" {
			value = "Cleared; earlier content for this section no longer applies."
		}
		sections = append(sections, fmt.Sprintf("<context-section name=%q>\n%s\n</context-section>", part.Key, value))
	}
	sections = append(sections, owned...)
	message := canonical.NewMessage(canonical.User, canonical.Text(0, "<turn-context>\n"+strings.Join(sections, "\n\n")+"\n</turn-context>"))
	record := canonical.NewRecord(turn, "message", message, now)
	record.ID = "msg_" + protocol.NewRequestID().String()
	record.Provenance.Author = "assistant"
	created := now.Unix()
	runtime := canonical.DefaultRuntime()
	runtime.Created = &created
	runtime.UserVisible = false
	runtime.TurnContext = true
	identity := Capture(parts, owned)
	runtime.Notes = &canonical.OperationNotes{Context: &identity}
	record.Metadata.Runtime = &runtime
	return &record
}
