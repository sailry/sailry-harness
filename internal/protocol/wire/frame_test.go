package wire

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestFramePlain(t *testing.T) {
	t.Run("wire shapes", func(t *testing.T) {
		fixtures := []struct {
			name   string
			input  string
			output string
			value  func() any
		}{
			{"legacy inspect", `{"kind":"inspect"}`, `{"software_version":null,"protocol":null,"zstd":false,"kind":"inspect"}`, func() any { return new(Envelope) }},
			{"inspect", `{"software_version":"0.1.0","protocol":1,"zstd":true,"kind":"inspect"}`, "", func() any { return new(Envelope) }},
			{"open stream", `{"kind":"open_stream","data":"01890f00-1234-7000-8000-000000000001"}`, "", func() any { return new(Call) }},
			{"subscribe", `{"kind":"subscribe","data":{"kind":"node"}}`, "", func() any { return new(Call) }},
			{"legacy endpoint", `{"kind":"endpoint","data":{"execution":true,"name":null,"platform":"linux"}}`, `{"kind":"endpoint","data":{"software_version":null,"protocol":null,"zstd":false,"execution":true,"name":null,"platform":"linux"}}`, func() any { return new(Reply) }},
			{"endpoint with LAN listeners", `{"kind":"endpoint","data":{"software_version":null,"protocol":null,"zstd":false,"execution":true,"name":null,"platform":"linux","lan_listeners":["/ip4/192.168.1.2/tcp/43001"]}}`, "", func() any { return new(Reply) }},
			{"stream opened", `{"kind":"stream_opened"}`, "", func() any { return new(Reply) }},
			{"subscribed", `{"kind":"subscribed"}`, "", func() any { return new(Reply) }},
			{"receipt", `{"kind":"receipt","data":{"id":"01890f00-1234-7000-8000-000000000001","durable":true}}`, "", func() any { return new(Reply) }},
			{"rejected", `{"kind":"rejected","data":{"code":"permission_denied","message":"fixture denied"}}`, "", func() any { return new(Reply) }},
			{"rejected with report ownership", `{"kind":"rejected","data":{"code":"permission_denied","message":"fixture denied","report_ref":"e11525db-c4b2-45ff-9b82-ff23c41f1b15","report_owned":true}}`, "", func() any { return new(Reply) }},
			{"completed failure", `{"kind":"completed","data":{"Err":{"code":"permission_denied","message":"fixture denied"}}}`, "", func() any { return new(Reply) }},
			{"completed failure with report ownership", `{"kind":"completed","data":{"Err":{"code":"permission_denied","message":"fixture denied","report_ref":"e11525db-c4b2-45ff-9b82-ff23c41f1b15","report_owned":true}}}`, "", func() any { return new(Reply) }},
			{"completed success", `{"kind":"completed","data":{"Ok":{"kind":"notifications_updated"}}}`, "", func() any { return new(Reply) }},
			{"update", `{"kind":"update","data":{"kind":"reset_required"}}`, "", func() any { return new(Reply) }},
		}
		for _, fixture := range fixtures {
			t.Run(fixture.name, func(t *testing.T) {
				value := fixture.value()
				if err := json.Unmarshal([]byte(fixture.input), value); err != nil {
					t.Fatal(err)
				}
				var stream bytes.Buffer
				if err := Write(&stream, value, false); err != nil {
					t.Fatal(err)
				}
				frame := append([]byte(nil), stream.Bytes()...)
				if got := binary.BigEndian.Uint32(frame[:4]); int(got) != len(frame)-4 {
					t.Fatalf("plain prefix = %d, payload = %d", got, len(frame)-4)
				}
				want := fixture.output
				if want == "" {
					want = fixture.input
				}
				assertJSONEqual(t, frame[4:], []byte(want))
				decoded := fixture.value()
				if err := Read(&stream, decoded, false); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(value, decoded) {
					t.Fatalf("round trip changed value: %#v", decoded)
				}
			})
		}
	})

	t.Run("partial prefix and payload", func(t *testing.T) {
		for _, compressed := range []bool{false, true} {
			value := strings.Repeat("payload", 4096)
			var stream bytes.Buffer
			if err := Write(&stream, value, compressed); err != nil {
				t.Fatal(err)
			}
			frame := stream.Bytes()
			for _, split := range []int{2, 8} {
				reader := NewReader(compressed)
				var decoded string
				assertFault(t, reader.Read(bytes.NewReader(frame[:split]), &decoded), "unavailable")
				if split == 2 && reader.prefixRead != split {
					t.Fatalf("partial prefix retained %d bytes", reader.prefixRead)
				}
				if split > 4 && reader.payloadRead != split-4 {
					t.Fatalf("partial payload retained %d bytes", reader.payloadRead)
				}
				if err := reader.Read(bytes.NewReader(frame[split:]), &decoded); err != nil {
					t.Fatal(err)
				}
				if decoded != value || reader.prefixRead != 0 || reader.payloadRead != 0 {
					t.Fatal("resuming the interrupted frame changed its value or retained read offsets")
				}
				if !bytes.Equal(reader.payload, make([]byte, len(reader.payload))) {
					t.Fatal("completed payload was not cleared")
				}
			}
		}
	})

	t.Run("sequential frames", func(t *testing.T) {
		var stream bytes.Buffer
		for _, value := range []string{"first", "second"} {
			if err := Write(&stream, value, false); err != nil {
				t.Fatal(err)
			}
		}
		reader := NewReader(false)
		for _, want := range []string{"first", "second"} {
			var got string
			if err := reader.Read(&stream, &got); err != nil || got != want {
				t.Fatalf("read = %q, %v", got, err)
			}
		}
	})

	t.Run("shrinks oversized payload buffer", func(t *testing.T) {
		var largeStream bytes.Buffer
		large := strings.Repeat("x", maxRetainedPayload+4096)
		if err := Write(&largeStream, large, false); err != nil {
			t.Fatal(err)
		}
		reader := NewReader(false)
		var gotLarge string
		if err := reader.Read(&largeStream, &gotLarge); err != nil || gotLarge != large {
			t.Fatalf("read large = %v", err)
		}
		if reader.payload != nil || cap(reader.payload) != 0 {
			t.Fatalf("retained oversized payload capacity %d > 0", cap(reader.payload))
		}
		var smallStream bytes.Buffer
		if err := Write(&smallStream, "small", false); err != nil {
			t.Fatal(err)
		}
		var gotSmall string
		if err := reader.Read(&smallStream, &gotSmall); err != nil || gotSmall != "small" {
			t.Fatalf("read small after shrink = %q, %v", gotSmall, err)
		}
		if cap(reader.payload) > maxRetainedPayload {
			t.Fatalf("small read reallocated oversized buffer %d", cap(reader.payload))
		}
	})

	t.Run("invalid wire objects", func(t *testing.T) {
		for _, input := range []string{`{}`, `{"kind":"unknown"}`, `{"kind":"command"}`, `{"kind":"open_stream","data":null}`} {
			var call Call
			if err := json.Unmarshal([]byte(input), &call); err == nil {
				t.Fatalf("accepted invalid call %s", input)
			}
		}
		for _, input := range []string{`{"Ok":{"kind":"notifications_updated"},"Err":{"code":"busy","message":"busy"}}`, `{}`, `{"Other":{}}`} {
			var response Response
			if err := json.Unmarshal([]byte(input), &response); err == nil {
				t.Fatalf("accepted invalid response %s", input)
			}
		}
		if _, err := json.Marshal(Response{}); err == nil {
			t.Fatal("accepted a response without a result")
		}
		var stream bytes.Buffer
		if err := Write(&stream, json.RawMessage(`{"unfinished":`), false); err == nil {
			t.Fatal("accepted invalid JSON for writing")
		}
		if stream.Len() != 0 {
			t.Fatal("wrote bytes before validating JSON")
		}
		var value any
		assertFault(t, Read(bytes.NewReader([]byte{0, 0, 0, 1, '{'}), &value, false), "invalid_request")
		assertFault(t, Write(failingWriter{}, "value", false), "unavailable")
	})

	t.Run("snapshot paging", func(t *testing.T) {
		snapshot := snapshotFixture(t, "")
		data, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		for _, delivery := range []Delivery{DeliveryCompleted, DeliveryUpdate} {
			header := SnapshotHeader{Delivery: delivery, Node: snapshot.Node, Cursor: snapshot.Cursor, Bytes: uint64(len(data))}
			assembly := Assembly{}
			if reply, err := assembly.Accept(Reply{Kind: ReplySnapshotStart, SnapshotStart: &header}); err != nil || reply != nil {
				t.Fatalf("start = %#v, %v", reply, err)
			}
			if reply, err := assembly.Accept(snapshotPage(0, string(data[:100]))); err != nil || reply != nil {
				t.Fatalf("partial snapshot = %#v, %v", reply, err)
			}
			reply, err := assembly.Accept(snapshotPage(1, string(data[100:])))
			if err != nil || reply == nil || assembly.pending != nil {
				t.Fatalf("complete snapshot = %#v, %v", reply, err)
			}
			actual, actualDelivery := replySnapshot(*reply)
			if !reflect.DeepEqual(actual, &snapshot) || actualDelivery != delivery {
				t.Fatal("snapshot completion changed its captured data or delivery")
			}

			var first, second bytes.Buffer
			if err := Write(&first, Reply{Kind: ReplySnapshotStart, SnapshotStart: &header}, false); err != nil {
				t.Fatal(err)
			}
			if err := Write(&first, snapshotPage(0, string(data[:100])), false); err != nil {
				t.Fatal(err)
			}
			if err := Write(&second, snapshotPage(1, string(data[100:])), false); err != nil {
				t.Fatal(err)
			}
			reader := NewReader(false)
			_, err = reader.Reply(&first)
			assertFault(t, err, "unavailable")
			resumed, err := reader.Reply(&second)
			if err != nil {
				t.Fatal(err)
			}
			actual, actualDelivery = replySnapshot(resumed)
			if !reflect.DeepEqual(actual, &snapshot) || actualDelivery != delivery {
				t.Fatal("resuming paged delivery exposed a different snapshot")
			}
		}
	})

	t.Run("bounded UTF-8 pages", func(t *testing.T) {
		snapshot := snapshotFixture(t, strings.Repeat("界", PageBytes/3+1))
		for _, compressed := range []bool{false, true} {
			output := protocol.Output{Kind: "snapshot", Data: &snapshot}
			var stream bytes.Buffer
			if err := WriteReply(Reply{Kind: ReplyCompleted, Completed: &Response{Output: &output}}, func(frame Reply) error {
				return Write(&stream, frame, compressed)
			}); err != nil {
				t.Fatal(err)
			}
			reader := NewReader(compressed)
			var header Reply
			if err := reader.Read(&stream, &header); err != nil || header.Kind != ReplySnapshotStart {
				t.Fatalf("snapshot header = %#v, %v", header, err)
			}
			assembly := Assembly{}
			if _, err := assembly.Accept(header); err != nil {
				t.Fatal(err)
			}
			var completed *Reply
			var pages uint64
			for stream.Len() != 0 {
				var page Reply
				if err := reader.Read(&stream, &page); err != nil {
					t.Fatal(err)
				}
				if page.Kind != ReplySnapshotPage || page.SnapshotPage.Index != pages || !utf8.ValidString(page.SnapshotPage.Data) || len(page.SnapshotPage.Data) > PageBytes {
					t.Fatalf("invalid UTF-8 snapshot page %#v", page)
				}
				pages++
				var err error
				completed, err = assembly.Accept(page)
				if err != nil {
					t.Fatal(err)
				}
			}
			if pages < 2 || completed == nil {
				t.Fatalf("snapshot completed after %d pages: %#v", pages, completed)
			}
			actual, _ := replySnapshot(*completed)
			if !reflect.DeepEqual(actual, &snapshot) {
				t.Fatal("paged writer changed the snapshot")
			}
		}
	})

	t.Run("snapshot sequence and identity", func(t *testing.T) {
		snapshot := snapshotFixture(t, "")
		data, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		header := SnapshotHeader{Delivery: DeliveryUpdate, Node: snapshot.Node, Cursor: snapshot.Cursor, Bytes: uint64(len(data))}
		assembly := Assembly{}
		_, err = assembly.Accept(snapshotPage(0, string(data)))
		assertFault(t, err, "invalid_request")
		for _, reply := range []Reply{
			{Kind: ReplySnapshotStart, SnapshotStart: &header},
			snapshotPage(0, ""),
			snapshotPage(0, strings.Repeat("x", PageBytes+1)),
			snapshotPage(0, string(data)+"x"),
			snapshotPage(1, string(data)),
			{Kind: ReplySubscribed},
		} {
			assembly := Assembly{}
			if _, err := assembly.Accept(Reply{Kind: ReplySnapshotStart, SnapshotStart: &header}); err != nil {
				t.Fatal(err)
			}
			_, err := assembly.Accept(reply)
			assertFault(t, err, "invalid_request")
		}
		for _, changeNode := range []bool{false, true} {
			changed := header
			if changeNode {
				changed.Node[0]++
			} else {
				changed.Cursor++
			}
			assembly := Assembly{}
			if _, err := assembly.Accept(Reply{Kind: ReplySnapshotStart, SnapshotStart: &changed}); err != nil {
				t.Fatal(err)
			}
			_, err := assembly.Accept(snapshotPage(0, string(data)))
			assertFault(t, err, "invalid_request")
		}
	})
}

func TestFrameSmallNotCompressed(t *testing.T) {
	for _, size := range []int{1, minimumCompressedBytes - 1} {
		data := bytes.Repeat([]byte{'x'}, size)
		prefix, payload, err := encode(data, true, minimumCompressedBytes)
		if err != nil || prefix != uint32(size) || !bytes.Equal(payload, data) {
			t.Fatalf("small frame = %d, %d bytes, %v", prefix, len(payload), err)
		}
	}
	data := make([]byte, 4096)
	state := uint32(1)
	for index := range data {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		data[index] = byte(state)
	}
	for _, sample := range []struct {
		data    []byte
		minimum int
	}{{data, minimumCompressedBytes}, {data[:minimumCompactBytes], minimumCompactBytes}} {
		prefix, payload, err := encode(sample.data, true, sample.minimum)
		if err != nil || prefix != uint32(len(sample.data)) || !bytes.Equal(payload, sample.data) {
			t.Fatalf("nonbeneficial compression = %d, %d bytes, %v", prefix, len(payload), err)
		}
	}
}

func TestFrameCompressed(t *testing.T) {
	value := strings.Repeat("compressible payload", 4096)
	var stream bytes.Buffer
	if err := Write(&stream, value, true); err != nil {
		t.Fatal(err)
	}
	frame := stream.Bytes()
	prefix := binary.BigEndian.Uint32(frame[:4])
	if prefix&compressedFlag == 0 || int(prefix&^compressedFlag) != len(frame)-4 || len(frame) >= len(value) {
		t.Fatalf("compressed frame prefix = %d, bytes = %d", prefix, len(frame))
	}
	var decoded string
	if err := Read(&stream, &decoded, true); err != nil || decoded != value {
		t.Fatalf("decompressed value changed: %v", err)
	}
	payload := frame[4:]
	declared := binary.BigEndian.Uint32(payload[:4])
	for _, wrong := range []uint32{0, declared - 1, declared + 1, protocol.MAX_FRAME_BYTES + 1} {
		changed := append([]byte(nil), payload...)
		binary.BigEndian.PutUint32(changed, wrong)
		_, err := decode(prefix, changed, true, protocol.MAX_FRAME_BYTES)
		assertFault(t, err, "invalid_request")
	}
	for _, malformed := range [][]byte{{0, 0, 0}, {0, 0, 4, 0, 1, 2, 3}} {
		_, err := decode(compressedFlag|uint32(len(malformed)), malformed, true, protocol.MAX_FRAME_BYTES)
		assertFault(t, err, "invalid_request")
	}
	_, err := decode(prefix, payload, true, int(declared)-1)
	assertFault(t, err, "invalid_request")
	_, err = decode(prefix+1, payload, true, protocol.MAX_FRAME_BYTES)
	assertFault(t, err, "invalid_request")
}

func TestFrameCompressionNotNegotiated(t *testing.T) {
	var stream bytes.Buffer
	if err := Write(&stream, strings.Repeat("x", 4096), true); err != nil {
		t.Fatal(err)
	}
	reader := NewReader(false)
	var value string
	assertFault(t, reader.Read(&stream, &value), "invalid_request")
	if reader.payload != nil || reader.payloadRead != 0 || stream.Len() == 0 {
		t.Fatal("read or allocated an unnegotiated compressed payload")
	}
	prefix, payload, err := encode(bytes.Repeat([]byte{'x'}, 4096), false, minimumCompressedBytes)
	if err != nil || prefix&compressedFlag != 0 || len(payload) != 4096 {
		t.Fatalf("unnegotiated write = %d, %d bytes, %v", prefix, len(payload), err)
	}
}

func TestFrameOversizeBeforeAlloc(t *testing.T) {
	for _, prefix := range []uint32{0, protocol.MAX_FRAME_BYTES + 1, compressedFlag | (protocol.MAX_FRAME_BYTES + 1), math.MaxUint32} {
		var data [5]byte
		binary.BigEndian.PutUint32(data[:4], prefix)
		stream := bytes.NewReader(data[:])
		reader := NewReader(true)
		var value any
		assertFault(t, reader.Read(stream, &value), "invalid_request")
		if reader.payload != nil || stream.Len() != 1 {
			t.Fatalf("prefix %d caused a payload allocation or read", prefix)
		}
	}
	var bounded [5]byte
	binary.BigEndian.PutUint32(bounded[:4], 17)
	stream := bytes.NewReader(bounded[:])
	var value any
	assertFault(t, ReadLimited(stream, &value, 16), "invalid_request")
	if stream.Len() != 1 {
		t.Fatal("read payload before enforcing the smaller limit")
	}
	if !validLength(protocol.MAX_FRAME_BYTES) || validLength(protocol.MAX_FRAME_BYTES+1) || validLength(0) {
		t.Fatal("frame length boundary changed")
	}
	t.Run("declared length reserves one step", func(t *testing.T) {
		var declared [5]byte
		binary.BigEndian.PutUint32(declared[:4], protocol.MAX_FRAME_BYTES)
		reader := NewReader(false)
		var value any
		assertFault(t, reader.Read(bytes.NewReader(declared[:]), &value), "unavailable")
		if cap(reader.payload) > payloadStep || reader.payloadRead != 1 {
			t.Fatalf("one received byte reserved %d bytes at offset %d", cap(reader.payload), reader.payloadRead)
		}
		want := strings.Repeat("payload", 5*payloadStep/7)
		var frame bytes.Buffer
		if err := Write(&frame, want, false); err != nil {
			t.Fatal(err)
		}
		data, got := frame.Bytes(), ""
		reader = NewReader(false)
		for _, part := range [][]byte{data[:payloadStep+9], data[payloadStep+9 : 3*payloadStep]} {
			assertFault(t, reader.Read(bytes.NewReader(part), &got), "unavailable")
		}
		if err := reader.Read(bytes.NewReader(data[3*payloadStep:]), &got); err != nil || got != want {
			t.Fatalf("a frame resumed across growth steps changed: %v", err)
		}
	})
	var output bytes.Buffer
	assertFault(t, Write(&output, strings.Repeat("x", protocol.MAX_FRAME_BYTES), true), "invalid_request")
	if output.Len() != 0 {
		t.Fatal("wrote an oversized frame")
	}
	header := SnapshotHeader{Delivery: DeliveryUpdate, Node: protocol.NodeID{1}, Cursor: 7, Bytes: MaxSnapshotBytes}
	assembly := Assembly{}
	if _, err := assembly.Accept(Reply{Kind: ReplySnapshotStart, SnapshotStart: &header}); err != nil {
		t.Fatal(err)
	}
	if cap(assembly.pending.data) != 0 {
		t.Fatal("allocated the peer's declared snapshot size")
	}
	if reply, err := assembly.Accept(snapshotPage(0, "x")); err != nil || reply != nil || string(assembly.pending.data) != "x" {
		t.Fatalf("bounded snapshot page = %#v, %v", reply, err)
	}
	for _, declared := range []uint64{0, MaxSnapshotBytes + 1, math.MaxUint64} {
		header.Bytes = declared
		assembly = Assembly{}
		_, err := assembly.Accept(Reply{Kind: ReplySnapshotStart, SnapshotStart: &header})
		assertFault(t, err, "invalid_request")
		if assembly.pending != nil {
			t.Fatalf("retained a snapshot header declaring %d bytes", declared)
		}
	}
	page, err := json.Marshal(snapshotPage(0, strings.Repeat("\x00", PageBytes)))
	if err != nil || len(page) >= protocol.MAX_FRAME_BYTES {
		t.Fatalf("escaped page exceeds frame limit: %d bytes, %v", len(page), err)
	}
}

type failingWriter struct{}

func TestResourceCatalogPaging(t *testing.T) {
	id := protocol.NodeID{1}
	source := protocol.ResourceSource{Node: id, Route: protocol.RouteKey{Entry: id, Target: id}}
	project := protocol.DefaultProject()
	project.ID, project.Name = protocol.ProjectID{1}, "Fixture"
	project.Path = "/" + strings.Repeat("a", 4095)
	for range protocol.MAX_FRAME_BYTES / len(project.Path) {
		source.Projects = append(source.Projects, project)
	}
	catalog := protocol.ResourceCatalog{Entry: id, Sources: []protocol.ResourceSource{source}}
	var assembly Assembly
	var result *Reply
	frames := 0
	reply := Reply{Kind: ReplyCompleted, Completed: &Response{Output: &protocol.Output{Kind: "resource_catalog", Data: catalog}}}
	if err := WriteReply(reply, func(frame Reply) error {
		frames++
		var buffer bytes.Buffer
		if err := Write(&buffer, frame, false); err != nil {
			return err
		}
		var decoded Reply
		if err := Read(&buffer, &decoded, false); err != nil {
			return err
		}
		var err error
		result, err = assembly.Accept(decoded)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if frames < 2 || result == nil || result.Kind != ReplyCompleted || result.Completed.Output.Kind != "resource_catalog" {
		t.Fatal("oversized catalog was not assembled as a completion")
	}
	got := result.Completed.Output.Data.(*protocol.ResourceCatalog)
	if got.Entry != id || len(got.Sources) != 1 || len(got.Sources[0].Projects) != len(source.Projects) || got.Sources[0].Projects[0].Path != project.Path {
		t.Fatal("catalog paging changed the directory")
	}
}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func assertFault(t *testing.T, err error, code string) {
	t.Helper()
	var fault *protocol.Fault
	if !errors.As(err, &fault) || string(fault.Code) != code {
		t.Fatalf("fault = %v, expected %s", err, code)
	}
}

func assertJSONEqual(t *testing.T, actual, expected []byte) {
	t.Helper()
	var got, want any
	if err := json.Unmarshal(actual, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(expected, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("JSON = %s, expected %s", actual, expected)
	}
}

func snapshotPage(index uint64, data string) Reply {
	return Reply{Kind: ReplySnapshotPage, SnapshotPage: &SnapshotPage{index, data}}
}

func snapshotFixture(t *testing.T, batch string) protocol.Snapshot {
	t.Helper()
	faultJSON := "null"
	if batch != "" {
		encoded, err := json.Marshal(batch)
		if err != nil {
			t.Fatal(err)
		}
		faultJSON = `{"code":"unavailable","message":` + string(encoded) + `}`
	}
	data := `{"node":[1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1,1],"cursor":7,"defaults":{"revision":0,"config":null},"projects":[],"worktrees":[],"sessions":[],"terminals":[],"terminal_settings_revision":0,"power_settings_revision":0,"sandbox_settings_revision":0,"search_settings_revision":0,"media_settings":{"revision":0,"bindings":{}},"providers":[],"provider_quotas":[],"model_catalog":{"revision":0,"updated_at_ms":null,"providers":0,"models":0,"bytes":0,"fault":` + faultJSON + `},"roles":[],"teams":[],"team_settings_revision":0,"compaction_settings_revision":0,"ssh":[],"databases":[],"plugins":[],"notifications":[],"turns":[]}`
	var snapshot protocol.Snapshot
	if err := json.Unmarshal([]byte(data), &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

// TestFrameTolerance reads frames from a build of the same protocol version
// that declares more than this one. A reply is a peer's report: its
// undeclared members, enum values and variants do not fail the frame. An
// envelope is a peer's request: an undeclared member is ignored and an
// undeclared command or value is refused. A frame of any other kind is
// checked exactly.
func TestFrameTolerance(t *testing.T) {
	t.Parallel()
	node := "[" + strings.Repeat("1,", 31) + "1]"
	read := func(t *testing.T, data string, value any) error {
		t.Helper()
		var stream bytes.Buffer
		if err := Write(&stream, json.RawMessage(data), false); err != nil {
			t.Fatalf("write frame: %v", err)
		}
		return Read(&stream, value, false)
	}
	t.Run("reply with an undeclared fault detail", func(t *testing.T) {
		t.Parallel()
		var reply Reply
		err := read(t, `{"kind":"completed","data":{"Err":{"code":"conflict","message":"refused","future_hint":1,"details":{"kind":"future_details","count":3}}},"future_trace":"t"}`, &reply)
		if err != nil {
			t.Fatalf("reply refused: %v", err)
		}
		fault := reply.Completed.Fault
		if fault == nil || fault.Code != protocol.ErrorCodeConflict || fault.Message != "refused" || fault.Details == nil || fault.Details.Kind != "future_details" {
			t.Fatalf("fault = %+v", fault)
		}
	})
	t.Run("reply with an undeclared enum value and member", func(t *testing.T) {
		t.Parallel()
		var reply Reply
		err := read(t, `{"kind":"completed","data":{"Ok":{"kind":"backup","data":{"id":"b","node":`+node+`,"created_ms":1,"size_bytes":2,"files":3,"sha256":"00","future_verified":true}}}}`, &reply)
		if err != nil {
			t.Fatalf("reply refused: %v", err)
		}
		if record, ok := reply.Completed.Output.Data.(*protocol.BackupRecord); !ok || record.ID != "b" {
			t.Fatalf("output = %+v", reply.Completed.Output)
		}
		err = read(t, `{"kind":"rejected","data":{"code":"future_code","message":"new"}}`, &reply)
		if err != nil || reply.Rejected == nil || reply.Rejected.Code != "future_code" {
			t.Fatalf("fault with an undeclared code: %+v, %v", reply.Rejected, err)
		}
	})
	t.Run("reply of an undeclared kind", func(t *testing.T) {
		t.Parallel()
		var reply Reply
		if err := read(t, `{"kind":"future_reply","data":{}}`, &reply); err != nil || reply.Kind != "future_reply" {
			t.Fatalf("reply = %+v, %v", reply, err)
		}
		if err := read(t, `{"kind":"completed","data":{"Later":{}}}`, &reply); err == nil {
			t.Fatal("a result that is neither an output nor a fault was delivered")
		}
	})
	t.Run("envelope", func(t *testing.T) {
		t.Parallel()
		request := `{"version":1,"id":"00000000-0000-0000-0000-000000000001","target":` + node + `,"command":%s,"future_priority":1}`
		for name, item := range map[string]struct {
			command  string
			accepted bool
		}{
			"declared command":  {`{"kind":"restore_backup","data":{"id":"b","expected_revision":1,"target":"/tmp/x","passphrase":null,"location":"local"}}`, true},
			"undeclared member": {`{"kind":"restore_backup","data":{"id":"b","expected_revision":1,"target":"/tmp/x","passphrase":null,"location":"local","future_verify":true}}`, true},
			"undeclared value":  {`{"kind":"restore_backup","data":{"id":"b","expected_revision":1,"target":"/tmp/x","passphrase":null,"location":"future_location"}}`, false},
			"undeclared kind":   {`{"kind":"future_command","data":{}}`, false},
		} {
			var envelope Envelope
			data := `{"software_version":null,"protocol":1,"zstd":false,"future_flag":true,"kind":"command","data":` + fmt.Sprintf(request, item.command) + `}`
			// A command this build cannot act on is never handed over as a
			// request: the envelope names the request it cannot decode.
			err := read(t, data, &envelope)
			if accepted := envelope.Call.Request != nil && envelope.Undecoded == nil; err != nil || envelope.Call.Kind != CallCommand || accepted != item.accepted {
				t.Errorf("%s: %v, %+v, want accepted = %v", name, err, envelope, item.accepted)
			}
			if refused := envelope.Undecoded != nil && envelope.Call.Request == nil && envelope.Undecoded.String() == "00000000-0000-0000-0000-000000000001"; refused == item.accepted {
				t.Errorf("%s: undecoded request %v, want refused = %v", name, envelope.Undecoded, !item.accepted)
			}
		}
		// Without a request identity there is nothing to answer.
		for name, data := range map[string]string{
			"no identifier":   `{"protocol":1,"kind":"command","data":{"version":1,"target":` + node + `,"command":{"kind":"future_command"}}}`,
			"bad identifier":  `{"protocol":1,"kind":"command","data":{"version":1,"id":"x","target":` + node + `,"command":{"kind":"future_command"}}}`,
			"bad target":      `{"protocol":1,"kind":"command","data":{"version":1,"id":"00000000-0000-0000-0000-000000000001","target":7,"command":{"kind":"future_command"}}}`,
			"no command":      `{"protocol":1,"kind":"command","data":{"version":1,"id":"00000000-0000-0000-0000-000000000001","target":` + node + `}}`,
			"undeclared call": `{"protocol":1,"kind":"future_call","data":{"version":1,"id":"00000000-0000-0000-0000-000000000001","target":` + node + `,"command":{"kind":"snapshot"}}}`,
			"bad topic":       `{"protocol":1,"kind":"subscribe","data":{"kind":"future_topic"}}`,
		} {
			var envelope Envelope
			if err := read(t, data, &envelope); err == nil {
				t.Errorf("%s: accepted as %+v", name, envelope)
			}
		}
	})
	t.Run("other frames stay exact", func(t *testing.T) {
		t.Parallel()
		var record protocol.BackupRecord
		data := `{"id":"b","node":` + node + `,"created_ms":1,"size_bytes":2,"files":3,"sha256":"00"`
		if err := read(t, data+`}`, &record); err != nil {
			t.Fatalf("declared frame: %v", err)
		}
		if err := read(t, data+`,"future_verified":true}`, &record); err == nil {
			t.Fatal("an undeclared member was accepted outside a reply or an envelope")
		}
	})
}
