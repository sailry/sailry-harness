package process

import (
	"bytes"
	"context"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProcessBindingRunsInsideCommandLifetime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses /bin/sh")
	}
	s, err := New(Options{Profile: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ran, closed := make(chan int, 1), make(chan struct{})
	binding := &CommandBinding{
		Argv: []string{"/bin/sh", "-c", `printf %s "$FIXTURE"`}, Environment: func(m map[string]string) { m["FIXTURE"] = "sensitive-fixture" },
		Started: func(pid int) { ran <- pid }, Close: func() { close(closed) }, Redactions: [][]byte{[]byte("sensitive-fixture")},
	}
	launch := Launch{ID: protocol.NewRequestID(), Root: t.TempDir(), Command: "fixture", Access: protocol.ProcessAccessUnrestricted,
		TimeoutMs: 1000, Binding: binding, Release: binding.Close}
	out, err := s.Execute(context.Background(), launch)
	if err != nil || out.Outcome.Kind != "exited" || !strings.Contains(out.Stdout.Text, "<redacted>") {
		t.Fatalf("bound process failed: %s, %v", out.Outcome.Kind, err)
	}
	if pid := <-ran; pid <= 1 || pid == os.Getpid() {
		t.Fatal("binding did not receive the command PID")
	}
	<-closed
	for split := 0; split <= len("a sensitive-fixture z"); split++ {
		data := []byte("a sensitive-fixture z")
		r := commandRedactor{secrets: [][]byte{[]byte("sensitive"), binding.Redactions[0]}}
		got := append(r.write(data[:split], false), r.write(data[split:], true)...)
		if !bytes.Equal(got, []byte("a <redacted> z")) {
			t.Fatalf("split %d lost output redaction", split)
		}
	}
}
