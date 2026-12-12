package memorynode

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type notebookConfiguration struct {
	Settings json.RawMessage `json:"settings,omitempty"`
	Entries  []memoryEntry   `json:"entries,omitempty"`
}

// Personal notes and Bot notes follow their desktop. Group and project notes
// remain on their project's Node even when they share a physical body page.
func (module) ExportConfiguration(ctx context.Context, source moduleapi.ConfigurationReader) (json.RawMessage, error) {
	rows, err := source.Values("memory/")
	if err != nil {
		return nil, err
	}
	roles, err := source.RoleKeys()
	if err != nil {
		return nil, err
	}
	notes, err := notebookEntries(rows)
	if err != nil {
		return nil, err
	}
	section := notebookConfiguration{Settings: rows[settingsKey].Value}
	for _, note := range notes {
		if note.Summary.Project != nil || groupOwner(note.Summary.Bot) {
			continue
		}
		if note.Summary.Bot != nil {
			key, ok := roles[*note.Summary.Bot]
			if !ok {
				continue
			}
			note.Summary.Bot = &key
		}
		section.Entries = append(section.Entries, note)
	}
	return json.Marshal(section)
}

func notebookEntries(rows map[string]moduleapi.ConfigurationValue) ([]memoryEntry, error) {
	var entries []memoryEntry
	for _, key := range slices.Sorted(maps.Keys(rows)) {
		if !strings.HasPrefix(key, entryPrefix) {
			continue
		}
		meta, err := parseStoredEntry(protocol.PluginStorageEntry{Key: key, Value: rows[key].Value, Present: true})
		if err != nil {
			return nil, err
		}
		var page storedBodyPage
		if err = json.Unmarshal(rows[bodyKey(meta.BodyPage)].Value, &page); err != nil {
			return nil, err
		}
		value, ok := page.Bodies[meta.Summary.ID]
		if !ok || page.V != 1 || value.Revision != meta.BodyRevision || equivalenceHash(value.Body) != meta.Hash {
			return nil, failFault(protocol.ErrorCodeInvalidRequest, "memory body does not match its index")
		}
		entries = append(entries, memoryEntry{Summary: meta.Summary, Body: value.Body})
	}
	return entries, nil
}

func (module) ApplyConfiguration(ctx context.Context, target moduleapi.ConfigurationWriter, encoded json.RawMessage) error {
	var doc notebookConfiguration
	if len(encoded) > 0 {
		if err := json.Unmarshal(encoded, &doc); err != nil {
			return err
		}
	}
	current, err := target.Values("memory/")
	if err != nil {
		return err
	}
	locals, err := notebookEntries(current)
	if err != nil {
		return err
	}
	roleKeys, err := target.RoleKeys()
	if err != nil {
		return err
	}
	roles := map[string]string{}
	for id, key := range roleKeys {
		roles[key] = id
	}
	usedKeys := make(map[string]bool, len(doc.Entries)+len(locals))
	for i := range doc.Entries {
		note := &doc.Entries[i]
		if note.Summary.Project != nil || groupOwner(note.Summary.Bot) {
			return failFault(protocol.ErrorCodeInvalidRequest, "project and group memory cannot be synchronized")
		}
		if note.Summary.Bot != nil {
			id, ok := roles[*note.Summary.Bot]
			if !ok {
				return failFault(protocol.ErrorCodeInvalidRequest, "memory refers to an unknown role")
			}
			note.Summary.Bot = &id
		}
		id, err := normalizeID(note.Summary.ID)
		if err != nil {
			return err
		}
		note.Summary.ID = id
		key := entryKey(id)
		if usedKeys[key] {
			return failFault(protocol.ErrorCodeConflict, "duplicate memory identity")
		}
		usedKeys[key] = true
	}
	for _, note := range locals {
		if note.Summary.Project != nil || groupOwner(note.Summary.Bot) {
			id, err := normalizeID(note.Summary.ID)
			if err != nil {
				return err
			}
			var localScope string
			if note.Summary.Project != nil {
				projectID, err := normalizeID(*note.Summary.Project)
				if err != nil {
					return err
				}
				note.Summary.Project = &projectID
				localScope = "project-memory/" + projectID
			} else {
				localScope = "group-memory/" + *note.Summary.Bot
			}
			note.Summary.ID = id
			for usedKeys[entryKey(note.Summary.ID)] {
				note.Summary.ID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(localScope+"/"+note.Summary.ID)).String()
			}
			usedKeys[entryKey(note.Summary.ID)] = true
			doc.Entries = append(doc.Entries, note)
		}
	}
	rows := map[string]moduleapi.ConfigurationValue{}
	if len(doc.Settings) != 0 {
		rows[settingsKey] = moduleapi.ConfigurationValue{Value: doc.Settings}
	}
	if len(doc.Entries) > 0 {
		sortNotes := func(a, b memoryEntry) int { return strings.Compare(a.Summary.ID, b.Summary.ID) }
		slices.SortFunc(doc.Entries, sortNotes)
		head := memoryCatalog{V: 1, Pages: map[string]int{}}
		for offset := 0; offset < len(doc.Entries); {
			pageID := strconv.FormatInt(head.Next, 10)
			head.Next++
			page := storedBodyPage{V: 1, Bodies: map[string]storedBody{}}
			for _, note := range doc.Entries[offset:min(offset+pageLimit, len(doc.Entries))] {
				if err := validateStoredEntry(note); err != nil {
					return err
				}
				rec := protocol.PluginStorageEntry{Key: entryKey(note.Summary.ID)}
				if _, ok := rows[rec.Key]; ok {
					return failFault(protocol.ErrorCodeConflict, "duplicate memory identity")
				}
				op := makeIndexOp(rec, note, pageID, note.Summary.Revision).Data.(protocol.PluginTransactionOperationIndexPayload)
				rows[op.Key] = moduleapi.ConfigurationValue{Value: op.Value, Index: &op.Index}
				page.Bodies[note.Summary.ID] = storedBody{Body: note.Body, Revision: note.Summary.Revision}
				if note.Summary.Archived {
					head.Archived++
				} else {
					head.Active++
				}
			}
			head.Pages[pageID] = len(page.Bodies)
			body, err := json.Marshal(page)
			if err != nil {
				return err
			}
			rows[bodyKey(pageID)] = moduleapi.ConfigurationValue{Value: body}
			offset += len(page.Bodies)
		}
		body, err := json.Marshal(head)
		if err != nil {
			return err
		}
		rows[headKey] = moduleapi.ConfigurationValue{Value: body}
	}
	return target.Replace("memory/", rows)
}
