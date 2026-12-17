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

func TestNativeArguments(t *testing.T) {
	if !ValidInvocation([]string{Origin, "--parent-window=0"}, "windows") || !ValidInvocation([]string{Origin}, "darwin") {
		t.Fatal("valid invocation rejected")
	}
	for _, args := range [][]string{nil, {"other"}, {Origin, "--parent-window=-1"}, {Origin, "--parent-window=1", "extra"}, {Origin, "--test"}} {
		if ValidInvocation(args, "windows") {
			t.Fatalf("accepted %q", args)
		}
	}
	if ValidInvocation([]string{Origin, "--parent-window=0"}, "linux") {
		t.Fatal("unexpected argument accepted")
	}
}

func TestCaptureFrameLimit(t *testing.T) {
	var frame bytes.Buffer
	payload := []byte(`{"data":"` + strings.Repeat("a", maxBytes) + `"}`)
	if err := binary.Write(&frame, binary.NativeEndian, uint32(len(payload))); err != nil {
		t.Fatal(err)
	}
	frame.Write(payload)
	var value map[string]string
	if Read(bytes.NewReader(frame.Bytes()), &value) == nil {
		t.Fatal("oversized ordinary reply accepted")
	}
	if err := ReadCapture(&frame, &value); err != nil || len(value["data"]) != maxBytes {
		t.Fatal("large capture rejected", err)
	}
	frame.Reset()
	if err := binary.Write(&frame, binary.NativeEndian, uint32(28<<20+1)); err != nil {
		t.Fatal(err)
	}
	if err := ReadCapture(&frame, &value); err == nil || err == io.EOF {
		t.Fatal("capture size was not checked before allocation")
	}
}
