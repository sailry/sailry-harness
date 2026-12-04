package view_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

func TestVisibilityReleasesHiddenReads(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	started, stopped := make(chan string, 1), make(chan struct{}, 1)
	vis := view.NewVisibility()
	services := view.Services{
		Next: func(ctx context.Context, prior string) (view.Change, error) {
			if prior == "" {
				return view.Change{Cursor: "same-node-revision", Connected: true}, nil
			}
			started <- prior
			<-ctx.Done()
			stopped <- struct{}{}
			return view.Change{}, ctx.Err()
		},
	}
	vis.Set(ctx, true)
	change, err := vis.NextChange(ctx, services, "")
	if err != nil {
		t.Fatal(err)
	}
	for entry := 1; entry < 4; entry++ {
		if change.Entry != strconv.Itoa(entry) {
			t.Fatalf("unexpected reentry: %+v", change)
		}
		seen := change.Cursor
		type result struct {
			value view.ChangeEvent
			err   error
		}
		reply := make(chan result, 1)
		go func() {
			value, err := vis.NextChange(ctx, services, seen)
			reply <- result{value, err}
		}()
		select {
		case prior := <-started:
			if prior != "same-node-revision" {
				t.Fatalf("workspace cursor leaked into Node subscription: %s", prior)
			}
		case <-ctx.Done():
			t.Fatal("visible workspace did not observe the Node")
		}
		vis.Set(ctx, false)
		select {
		case <-stopped:
		case <-ctx.Done():
			t.Fatal("leaving the workspace did not release the current Node subscription")
		}
		select {
		case next := <-reply:
			t.Fatalf("observation did not wait for reentry: %+v", next)
		default:
		}
		vis.Set(ctx, true)
		select {
		case next := <-reply:
			if next.err != nil {
				t.Fatal(next.err)
			}
			change = next.value
		case <-ctx.Done():
			t.Fatal("reentering did not publish a new entry for the same Node revision")
		}
	}
}
