package tabbridge

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

func TestRejectInvalidNativeMessages(t *testing.T) {
	if Host("chrome-extension://wrong/", nil, nil) == nil {
		t.Fatal("unexpected extension accepted")
	}
	for _, n := range []uint32{0, 1, maxBytes + 1, ^uint32(0)} {
		var data bytes.Buffer
		_ = binary.Write(&data, binary.NativeEndian, n)
		if Host(Origin, &data, io.Discard) == nil {
			t.Fatalf("accepted invalid length %d", n)
		}
	}
	for _, code := range []string{"", "../port", strings.Repeat("a", 33)} {
		var data bytes.Buffer
		_ = Write(&data, map[string]string{"code": code})
		if Host(Origin, &data, io.Discard) == nil {
			t.Fatal("invalid code accepted")
		}
	}
	if Write(io.Discard, strings.Repeat("x", maxBytes)) == nil {
		t.Fatal("unbounded write")
	}
}
