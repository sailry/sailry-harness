//go:build !sailry_no_remote

package link

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	ma "github.com/multiformats/go-multiaddr"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

func TestLibp2pFrameCompressionByStream(t *testing.T) {
	direct := ma.StringCast("/ip4/127.0.0.1/tcp/8159")
	relay := ma.StringCast(fixtureRelayTCP + "/p2p-circuit")
	low, high := uint64(libp2pCompactRTTMS-1), uint64(libp2pCompactRTTMS)
	for _, test := range []struct {
		name                string
		path                ma.Multiaddr
		rtt                 *uint64
		rttRoute            string
		age                 time.Duration
		negotiated, compact bool
	}{
		{"direct", direct, nil, "", 0, true, false},
		{"low RTT", direct, &low, "p2p", 0, true, false},
		{"high RTT", direct, &high, "p2p", 0, true, true},
		{"stale RTT", direct, &high, "p2p", 3 * libp2pRTTProbePeriod, true, false},
		{"previous relay RTT", direct, &high, "relay", 0, true, false},
		{"relay despite preferred direct", relay, &low, "p2p", 0, true, true},
		{"unnegotiated relay", relay, nil, "", 0, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			link := newFixtureLink(t)
			remote := link.Remote(EndpointAddress{ID: protocol.NodeID{1}})
			open := func(pipe *libp2pPipeStream) *libp2pStream {
				conn := &libp2pConnection{ctx: t.Context(), endpoint: &libp2pEndpoint{}, route: "p2p",
					rttMS: test.rtt, rttRoute: test.rttRoute, rttAt: time.Now().Add(-test.age)}
				if !conn.admitStreamLocked() {
					t.Fatal("stream not admitted")
				}
				stream := conn.newStreamLocked(&livenessStream{pipe, &livenessPath{addr: test.path}})
				t.Cleanup(func() { _ = stream.Close() })
				return stream
			}
			left, right := libp2pPipePair(t)
			client, server := open(left), open(right)
			check := func(stream io.Reader, want any) {
				t.Helper()
				plain, err := json.Marshal(want)
				if err != nil || len(plain) < 512 || len(plain) >= 1024 {
					t.Fatalf("invalid sample: %d bytes, %v", len(plain), err)
				}
				var frame bytes.Buffer
				got, err := wire.NewReader(test.negotiated).Raw(io.TeeReader(stream, &frame))
				if err != nil || !bytes.Equal(got, plain) {
					t.Fatalf("changed frame: %d bytes, %v", len(got), err)
				}
				if test.compact && frame.Len() > len(plain)*3/4 || !test.compact && frame.Len() != len(plain)+4 {
					t.Fatalf("frame %d bytes, plain %d bytes, compact %v", frame.Len(), len(plain)+4, test.compact)
				}
				t.Logf("%T: %d -> %d frame bytes", want, len(plain)+4, frame.Len())
			}
			edit := &protocol.CommandSaveMemoryEntryPayload{Kind: "reference", Body: strings.Repeat("Review this file. ", 18)}
			request := protocol.NewRequest(remote.Target(), protocol.Command{Kind: "save_memory_entry", Data: edit})
			call := wire.Call{Kind: wire.CallCommand, Request: &request}
			if err := remote.writeCall(t.Context(), client, call, test.negotiated); err != nil {
				t.Fatal(err)
			}
			check(server, link.envelope(call))
			reply := wire.Reply{Kind: wire.ReplySnapshotPage, SnapshotPage: &wire.SnapshotPage{Data: strings.Repeat("session update ", 38)}}
			if err := link.writeReply(t.Context(), server, reply, test.negotiated); err != nil {
				t.Fatal(err)
			}
			check(client, reply)
		})
	}
}
