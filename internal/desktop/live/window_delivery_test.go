package live

import (
	"sync"
	"testing"
)

func TestProgressKeepsPendingFeedLocal(t *testing.T) {
	root := &Runtime{}
	peer := &Runtime{parent: root}
	var posts []func()
	var samples, feeds int
	post := func(fn func()) { posts = append(posts, fn) }
	off := root.delivery.bind(post, func(ids map[string]struct{}) {
		if _, ok := ids["current"]; !ok || len(ids) != 1 {
			t.Fatalf("progress widened a feed notification: %v", ids)
		}
		feeds++
	})
	root.delivery.request("current")
	peer.enqueueProgress(func() { samples++ })
	root.enqueueProgress(func() { t.Fatal("sample outlived its window") })
	if len(posts) != 3 || len(root.queue) != 0 || samples+feeds != 0 {
		t.Fatal("progress should wait for the UI thread without draining the window")
	}
	posts[0]()
	posts[1]()
	off()
	posts[2]()
	if samples != 1 || feeds != 1 {
		t.Fatalf("samples=%d feeds=%d", samples, feeds)
	}
}

func TestWindowDeliveryConcurrentFeedsAndReentrantWake(t *testing.T) {
	var d windowDelivery
	posts := make(chan func(), 4096)
	var results []map[string]struct{}
	off := d.bind(func(fn func()) { posts <- fn }, func(feeds map[string]struct{}) {
		results = append(results, feeds)
		if len(results) == 1 {
			d.request("third")
		}
	})
	defer off()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			for range 256 {
				d.request([]string{"first", "second"}[i%2])
			}
		})
	}
	wg.Wait()
	if len(posts) != 1 || len(results) != 0 {
		t.Fatalf("4096 worker wakes: posts=%d applied=%d", len(posts), len(results))
	}
	(<-posts)()
	if len(results) != 1 || len(results[0]) != 2 || len(posts) != 1 {
		t.Fatalf("lost feed or reentrant wake: %v posts=%d", results, len(posts))
	}
	for _, id := range []string{"first", "second"} {
		if _, ok := results[0][id]; !ok {
			t.Fatal("missing", id)
		}
	}
	d.request("")
	d.request("fourth")
	(<-posts)()
	if len(results) != 2 || results[1] != nil || len(posts) != 0 {
		t.Fatalf("general update did not subsume feeds: %v", results)
	}
}

func TestWindowDeliveryRejectsDetachedMount(t *testing.T) {
	var d windowDelivery
	var posts []func()
	post := func(fn func()) { posts = append(posts, fn) }
	off := d.bind(post, func(map[string]struct{}) { t.Fatal("stale callback") })
	d.request("first")
	calls := 0
	d.bind(post, func(ids map[string]struct{}) { calls++ })
	off()
	d.request("second")
	posts[0]()
	d.request("second")
	if len(posts) != 2 || calls != 0 {
		t.Fatal("stale callback consumed a new wake")
	}
	posts[1]()
	d.request("")
	d.unbind(nil)
	posts[2]()
	if d.request("late") || calls != 1 || len(posts) != 3 {
		t.Fatal("delivery after close")
	}
}
