package pubsub

import (
	"fmt"
	"sync"
	"testing"
)

// recvNow does a non-blocking receive. Publish completes its buffered sends
// before returning, so "nothing was delivered" is checkable without sleeping.
func recvNow[T any](t *testing.T, ch <-chan T) (T, bool, bool) {
	t.Helper()
	select {
	case v, open := <-ch:
		return v, open, true
	default:
		var zero T
		return zero, true, false
	}
}

func TestPublishReachesSubscriber(t *testing.T) {
	h := NewHub[string]()
	ch, cancel := h.Subscribe("alice")
	defer cancel()

	h.Publish("alice", "hello")

	got, _, ok := recvNow(t, ch)
	if !ok || got != "hello" {
		t.Fatalf("got (%q, received=%v), want (\"hello\", true)", got, ok)
	}
}

func TestOtherTopicNotDelivered(t *testing.T) {
	h := NewHub[string]()
	ch, cancel := h.Subscribe("bob")
	defer cancel()

	h.Publish("alice", "hello")

	if v, _, ok := recvNow(t, ch); ok {
		t.Fatalf("subscriber of %q received %q published to %q", "bob", v, "alice")
	}
}

func TestMultipleSubscribersEachReceive(t *testing.T) {
	h := NewHub[int]()
	var chans []<-chan int
	for i := 0; i < 3; i++ {
		ch, cancel := h.Subscribe("t")
		defer cancel()
		chans = append(chans, ch)
	}

	h.Publish("t", 42)

	for i, ch := range chans {
		if v, _, ok := recvNow(t, ch); !ok || v != 42 {
			t.Fatalf("subscriber %d: got (%v, received=%v), want (42, true)", i, v, ok)
		}
	}
}

func TestCancelClosesChannelAndStopsDelivery(t *testing.T) {
	h := NewHub[int]()
	ch, cancel := h.Subscribe("t")

	cancel()

	if _, open, ok := recvNow(t, ch); !ok || open {
		t.Fatalf("after cancel: got (open=%v, received=%v), want closed channel", open, ok)
	}
	// Publishing after cancel must not panic (send on closed channel).
	h.Publish("t", 1)
}

func TestCancelIdempotent(t *testing.T) {
	h := NewHub[int]()
	_, cancel := h.Subscribe("t")
	cancel()
	cancel() // second call must be a no-op, not a double close
}

func TestSlowSubscriberDropped(t *testing.T) {
	h := NewHub[int]()
	slow, cancelSlow := h.Subscribe("t")
	defer cancelSlow()
	fast, cancelFast := h.Subscribe("t")
	defer cancelFast()

	// Fill slow's buffer plus one. The overflow publish must drop slow, while
	// fast (drained as we go) keeps receiving everything.
	for i := 0; i < subscriberBuffer+1; i++ {
		h.Publish("t", i)
		if v, _, ok := recvNow(t, fast); !ok || v != i {
			t.Fatalf("fast subscriber: got (%v, received=%v), want (%d, true)", v, ok, i)
		}
	}

	// slow still holds the first subscriberBuffer messages, then is closed.
	for i := 0; i < subscriberBuffer; i++ {
		if v, _, ok := recvNow(t, slow); !ok || v != i {
			t.Fatalf("slow buffered message %d: got (%v, received=%v)", i, v, ok)
		}
	}
	if _, open, ok := recvNow(t, slow); !ok || open {
		t.Fatalf("slow subscriber: got (open=%v, received=%v), want closed channel", open, ok)
	}

	// The drop is per-subscriber: fast is still subscribed.
	h.Publish("t", 99)
	if v, _, ok := recvNow(t, fast); !ok || v != 99 {
		t.Fatalf("fast subscriber after drop of slow: got (%v, received=%v), want (99, true)", v, ok)
	}
}

// TestConcurrentPublishSubscribeCancel hammers all three operations from many
// goroutines. Correctness here is "no panic, no deadlock, no race" — run with
// go test -race.
func TestConcurrentPublishSubscribeCancel(t *testing.T) {
	h := NewHub[int]()
	var wg sync.WaitGroup

	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			topic := fmt.Sprintf("t%d", g%3)
			for i := 0; i < 200; i++ {
				ch, cancel := h.Subscribe(topic)
				h.Publish(topic, i)
				if i%2 == 0 {
					recvNow(t, ch)
				}
				cancel()
				cancel()
			}
		}(g)
	}
	wg.Wait()
}
