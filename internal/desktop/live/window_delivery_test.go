package live

import (
	"sync"
	"testing"
)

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
