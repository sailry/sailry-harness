package engine

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestRunQueuedToolsCommandWaitsForPrecedingFileOps(t *testing.T) {
	var mu sync.Mutex
	var events []string
	writeDone := make(chan struct{})

	access := []toolAccess{
		{paths: []string{"main.go"}, read: false},
		{command: true},
	}
	err := runQueuedTools(context.Background(), 0, access,
		func(int) error { return nil },
		func(i int) {
			if i == 0 {
				time.Sleep(15 * time.Millisecond)
				mu.Lock()
				events = append(events, "write")
				mu.Unlock()
				close(writeDone)
			} else {
				select {
				case <-writeDone:
				default:
					t.Errorf("command started before preceding write completed")
				}
				mu.Lock()
				events = append(events, "cmd")
				mu.Unlock()
			}
		},
		func(int) {},
	)
	if err != nil {
		t.Fatalf("runQueuedTools: %v", err)
	}
	if len(events) != 2 || events[0] != "write" || events[1] != "cmd" {
		t.Fatalf("events = %v, want [write cmd]", events)
	}
}

func TestTruncateUTF8BytesPreservesValidity(t *testing.T) {
	s := strings.Repeat("中", 600) // 1800 bytes
	got := truncateUTF8Bytes(s, 1500)
	if !utf8.ValidString(got) {
		t.Fatalf("truncated string is not valid UTF-8")
	}
	if !strings.HasSuffix(got, "...") {
		t.Fatalf("expected ellipsis suffix")
	}
}
