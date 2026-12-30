package link

import (
	"context"
	"errors"
	"io"

	"github.com/sailry/sailry-harness/internal/link/peertransport"
	"github.com/sailry/sailry-harness/internal/protocol/wire"
)

type contextStream = peertransport.Stream

// The logical FIN belongs to the request, including its cancellation budget.
func finishRequest(ctx context.Context, stream contextStream) error {
	if s, ok := stream.(interface{ closeWriteContext(context.Context) error }); ok {
		scoped, cancel := context.WithTimeout(ctx, ioTimeout)
		defer cancel()
		return s.closeWriteContext(scoped)
	}
	return stream.CloseWrite()
}

func closeRequest(stream contextStream, failed bool) {
	if s, ok := stream.(interface{ close(bool) error }); ok && failed {
		_ = s.close(true)
		return
	}
	_ = stream.Close()
}

type scopedReader struct {
	ctx    context.Context
	stream contextStream
	err    error
}

func (reader *scopedReader) Read(bytes []byte) (int, error) {
	count, err := reader.stream.ReadContext(reader.ctx, bytes)
	reader.err = err
	return count, err
}

// The wire decoder reports a generic fault for transport reads. Preserve the
// peer's authenticated denial, not arbitrary transport details.
func (reader *scopedReader) result(err error) error {
	if err != nil && errors.Is(reader.err, libp2pRevokedByPeer) {
		return linkNetwork(reader.err)
	}
	return err
}

type scopedWriter struct {
	ctx    context.Context
	stream contextStream
}

func (writer scopedWriter) Write(bytes []byte) (int, error) {
	return writer.stream.WriteContext(writer.ctx, bytes)
}

// A transport hint changes only the compression threshold, never negotiation.
func writeLinkFrame(ctx context.Context, stream contextStream, value any, compressed bool) error {
	writer := scopedWriter{ctx, stream}
	if hint, ok := stream.(interface{ preferCompactFrames() bool }); ok && hint.preferCompactFrames() {
		return wire.WriteCompact(writer, value, compressed)
	}
	return wire.Write(writer, value, compressed)
}

func (link *Link) writeCall(ctx context.Context, stream contextStream, call wire.Call, compressed bool) error {
	scoped, cancel := link.operation(ctx, true)
	defer cancel()
	return writeLinkFrame(scoped, stream, link.envelope(call), compressed)
}

func (link *Link) readFrame(ctx context.Context, stream contextStream, value any, compressed bool) error {
	scoped, cancel := link.operation(ctx, true)
	defer cancel()
	reader := &scopedReader{ctx: scoped, stream: stream}
	return reader.result(wire.Read(reader, value, compressed))
}

func (link *Link) writeFrame(ctx context.Context, stream contextStream, value any) error {
	scoped, cancel := link.operation(ctx, true)
	defer cancel()
	return wire.Write(scopedWriter{scoped, stream}, value, false)
}

// writeReply bounds each frame separately, so a paged snapshot may take longer
// than one frame deadline.
func (link *Link) writeReply(ctx context.Context, stream contextStream, reply wire.Reply, compressed bool) error {
	return wire.WriteReply(reply, func(frame wire.Reply) error {
		scoped, cancel := link.operation(ctx, true)
		defer cancel()
		return writeLinkFrame(scoped, stream, frame, compressed)
	})
}

func copyDuplex(ctx context.Context, first, second Stream) error {
	results := make(chan error, 2)
	copyDirection := func(destination, source Stream) {
		_, err := io.CopyBuffer(destination, source, make([]byte, 8192))
		if err == nil {
			err = destination.CloseWrite()
		}
		results <- err
	}
	go copyDirection(first, second)
	go copyDirection(second, first)
	var firstError error
	for count := 0; count < 2; count++ {
		select {
		case <-ctx.Done():
			_ = first.Close()
			_ = second.Close()
			for ; count < 2; count++ {
				<-results
			}
			return linkNetwork(ctx.Err())
		case err := <-results:
			if err != nil && firstError == nil {
				firstError = err
				_ = first.Close()
				_ = second.Close()
			}
		}
	}
	return linkNetwork(firstError)
}
