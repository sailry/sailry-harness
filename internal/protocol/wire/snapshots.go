package wire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const PageBytes = protocol.MAX_FRAME_BYTES / 16

// MaxSnapshotBytes bounds what a receiver buffers for a paged output.
const MaxSnapshotBytes = 16 * protocol.MAX_FRAME_BYTES

type Delivery string

const (
	DeliveryCompleted Delivery = "completed"
	DeliveryUpdate    Delivery = "update"
)

func (delivery *Delivery) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value != string(DeliveryCompleted) && value != string(DeliveryUpdate) {
		return invalid()
	}
	*delivery = Delivery(value)
	return nil
}

type SnapshotHeader struct {
	Delivery Delivery        `json:"delivery"`
	Node     protocol.NodeID `json:"node"`
	Cursor   uint64          `json:"cursor"`
	Bytes    uint64          `json:"bytes"`
	Output   string          `json:"output,omitempty"`
	// Configuration sync carries an opaque document and its two fingerprints.
	// Bind all pages of that reply to the frozen bytes of this transfer.
	Digest string `json:"digest,omitempty"`
}

func (header *SnapshotHeader) UnmarshalJSON(data []byte) error {
	type headerData SnapshotHeader
	var decoded headerData
	if err := protocol.DecodeObject(data, &decoded, []string{"delivery", "node", "cursor", "bytes"}, false); err != nil {
		return err
	}
	*header = SnapshotHeader(decoded)
	return nil
}

type SnapshotPage struct {
	Index uint64 `json:"index"`
	Data  string `json:"data"`
}

func (page *SnapshotPage) UnmarshalJSON(data []byte) error {
	type pageData SnapshotPage
	var decoded pageData
	if err := protocol.DecodeObject(data, &decoded, []string{"index", "data"}, false); err != nil {
		return err
	}
	*page = SnapshotPage(decoded)
	return nil
}

// WriteReply passes the reply itself, or a header and bounded pages. A
// paged output can outlast one frame deadline.
func WriteReply(reply Reply, write func(Reply) error) error {
	snapshot, delivery := replySnapshot(reply)
	var header SnapshotHeader
	var data []byte
	var err error
	if snapshot != nil {
		header = SnapshotHeader{Delivery: delivery, Node: snapshot.Node, Cursor: snapshot.Cursor}
		data, err = json.Marshal(snapshot)
	} else if value, info := replyPagedOutput(reply); value != nil {
		header = info
		data, err = json.Marshal(value)
		// Leave room for the completed reply envelope.
		if err == nil && len(data) <= protocol.MAX_FRAME_BYTES-4096 {
			clear(data)
			return write(reply)
		}
	} else {
		return write(reply)
	}
	defer clear(data)
	if err != nil || len(data) > MaxSnapshotBytes {
		return invalid()
	}
	header.Bytes = uint64(len(data))
	if header.Output == "configuration_sync" {
		digest := sha256.Sum256(data)
		header.Digest = hex.EncodeToString(digest[:])
	}
	if err := write(Reply{Kind: ReplySnapshotStart, SnapshotStart: &header}); err != nil {
		return err
	}
	var index uint64
	for start := 0; start < len(data); index++ {
		end := min(start+PageBytes, len(data))
		for end < len(data) && !utf8.RuneStart(data[end]) {
			end--
		}
		page := SnapshotPage{index, string(data[start:end])}
		if err := write(Reply{Kind: ReplySnapshotPage, SnapshotPage: &page}); err != nil {
			return err
		}
		start = end
	}
	return nil
}

func replyPagedOutput(reply Reply) (any, SnapshotHeader) {
	if reply.Kind == ReplyCompleted && reply.Completed != nil && reply.Completed.Output != nil {
		out := reply.Completed.Output
		switch out.Kind {
		case "resource_catalog":
			if catalog := payloadValue[protocol.ResourceCatalog](out.Data); catalog != nil {
				return catalog, SnapshotHeader{Delivery: DeliveryCompleted, Node: catalog.Entry, Output: out.Kind}
			}
		case "provider_directory":
			if providers := payloadValue[protocol.ProviderDirectory](out.Data); providers != nil {
				return providers, SnapshotHeader{Delivery: DeliveryCompleted, Node: providers.Node, Cursor: providers.Cursor, Output: out.Kind}
			}
		case "configuration_sync":
			if sync := payloadValue[protocol.ConfigurationSyncReply](out.Data); sync != nil && len(sync.Document) != 0 {
				return sync, SnapshotHeader{Delivery: DeliveryCompleted, Output: out.Kind}
			}
		}
	}
	return nil, SnapshotHeader{}
}

func payloadValue[T any](data any) *T {
	switch value := data.(type) {
	case *T:
		return value
	case T:
		return &value
	}
	return nil
}

func replySnapshot(reply Reply) (*protocol.Snapshot, Delivery) {
	if reply.Kind == ReplyCompleted && reply.Completed != nil && reply.Completed.Output != nil && reply.Completed.Output.Kind == "snapshot" {
		return payloadValue[protocol.Snapshot](reply.Completed.Output.Data), DeliveryCompleted
	}
	if reply.Kind == ReplyUpdate && reply.Update != nil && reply.Update.Kind == "snapshot" {
		return payloadValue[protocol.Snapshot](reply.Update.Data), DeliveryUpdate
	}
	return nil, ""
}

type Assembly struct {
	pending *pendingSnapshot
}

type pendingSnapshot struct {
	header SnapshotHeader
	data   []byte
	index  uint64
}

func (assembly *Assembly) Accept(reply Reply) (*Reply, error) {
	switch reply.Kind {
	case ReplySnapshotStart:
		if assembly.pending != nil || reply.SnapshotStart == nil || reply.SnapshotStart.Bytes == 0 || reply.SnapshotStart.Bytes > MaxSnapshotBytes {
			return nil, invalid()
		}
		header := reply.SnapshotStart
		if !header.validOutput() {
			return nil, invalid()
		}
		assembly.pending = &pendingSnapshot{header: *reply.SnapshotStart}
		return nil, nil
	case ReplySnapshotPage:
		pending, page := assembly.pending, reply.SnapshotPage
		if pending == nil || page == nil || len(page.Data) > math.MaxInt-len(pending.data) {
			return nil, invalid()
		}
		length := len(pending.data) + len(page.Data)
		if page.Index != pending.index || len(page.Data) == 0 || len(page.Data) > PageBytes || uint64(length) > pending.header.Bytes {
			return nil, invalid()
		}
		pending.data = append(pending.data, page.Data...)
		if pending.index == math.MaxUint64 {
			return nil, invalid()
		}
		pending.index++
		if uint64(length) != pending.header.Bytes {
			return nil, nil
		}
		assembly.pending = nil
		defer clear(pending.data)
		if pending.header.Output == "configuration_sync" {
			digest := sha256.Sum256(pending.data)
			if hex.EncodeToString(digest[:]) != pending.header.Digest {
				return nil, invalid()
			}
			var sync protocol.ConfigurationSyncReply
			if err := protocol.DecodeAs(protocol.PeerData, pending.data, &sync); err != nil || len(sync.Document) == 0 {
				return nil, invalid()
			}
			output := protocol.Output{Kind: "configuration_sync", Data: &sync}
			return &Reply{Kind: ReplyCompleted, Completed: &Response{Output: &output}}, nil
		}
		if pending.header.Output == "provider_directory" {
			var directory protocol.ProviderDirectory
			if err := protocol.DecodeAs(protocol.PeerData, pending.data, &directory); err != nil || directory.Node != pending.header.Node || directory.Cursor != pending.header.Cursor {
				return nil, invalid()
			}
			output := protocol.Output{Kind: "provider_directory", Data: &directory}
			return &Reply{Kind: ReplyCompleted, Completed: &Response{Output: &output}}, nil
		}
		if pending.header.Output == "resource_catalog" {
			var catalog protocol.ResourceCatalog
			if err := protocol.DecodeAs(protocol.PeerData, pending.data, &catalog); err != nil || catalog.Entry != pending.header.Node {
				return nil, invalid()
			}
			output := protocol.Output{Kind: "resource_catalog", Data: &catalog}
			return &Reply{Kind: ReplyCompleted, Completed: &Response{Output: &output}}, nil
		}
		var snapshot protocol.Snapshot
		if err := protocol.DecodeAs(protocol.PeerData, pending.data, &snapshot); err != nil {
			return nil, invalid()
		}
		if snapshot.Node != pending.header.Node || snapshot.Cursor != pending.header.Cursor {
			return nil, invalid()
		}
		if pending.header.Delivery == DeliveryCompleted {
			output := protocol.Output{Kind: "snapshot", Data: &snapshot}
			return &Reply{Kind: ReplyCompleted, Completed: &Response{Output: &output}}, nil
		}
		update := protocol.Update{Kind: "snapshot", Data: &snapshot}
		return &Reply{Kind: ReplyUpdate, Update: &update}, nil
	default:
		if assembly.pending != nil {
			return nil, invalid()
		}
		return &reply, nil
	}
}

func (header SnapshotHeader) validOutput() bool {
	if header.Output == "configuration_sync" {
		if len(header.Digest) != hex.EncodedLen(sha256.Size) {
			return false
		}
		_, err := hex.DecodeString(header.Digest)
		return header.Delivery == DeliveryCompleted && header.Node == (protocol.NodeID{}) && header.Cursor == 0 &&
			err == nil
	}
	if header.Digest != "" {
		return false
	}
	return header.Output == "" || header.Delivery == DeliveryCompleted &&
		(header.Output == "provider_directory" || header.Output == "resource_catalog" && header.Cursor == 0)
}
