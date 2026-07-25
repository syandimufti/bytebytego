// Package pubsub provides a minimal in-memory topic hub: the single-process
// stand-in for the book's Redis pub/sub cluster. Publishing never blocks; a
// subscriber that cannot keep up is dropped (its channel is closed), the same
// way Redis disconnects pub/sub clients that overrun their output buffer.
package pubsub

import "sync"

// subscriberBuffer is how far a subscriber may fall behind before it is
// dropped. Generous at this scale: a subscriber 16 location updates behind
// has a dead connection, not a slow one.
const subscriberBuffer = 16

// Hub routes published messages to every subscriber of a topic. The zero
// value is not usable; call NewHub.
type Hub[T any] struct {
	mu     sync.Mutex
	nextID int
	topics map[string]map[int]chan T
}

// NewHub returns an empty hub.
func NewHub[T any]() *Hub[T] {
	return &Hub[T]{topics: make(map[string]map[int]chan T)}
}

// Subscribe registers a new subscriber on topic and returns its channel plus
// a cancel func. cancel is idempotent and closes the channel. A closed
// channel means the subscription is over — either canceled, or dropped for
// falling subscriberBuffer messages behind.
func (h *Hub[T]) Subscribe(topic string) (<-chan T, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	ch := make(chan T, subscriberBuffer)
	h.nextID++
	id := h.nextID
	if h.topics[topic] == nil {
		h.topics[topic] = make(map[int]chan T)
	}
	h.topics[topic][id] = ch

	cancel := func() { h.remove(topic, id) }
	return ch, cancel
}

// Publish delivers msg to every current subscriber of topic without ever
// blocking: a subscriber whose buffer is full is removed and its channel
// closed.
func (h *Hub[T]) Publish(topic string, msg T) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for id, ch := range h.topics[topic] {
		select {
		case ch <- msg:
		default: // full buffer: drop the subscriber (deleting while ranging is fine)
			h.removeLocked(topic, id)
		}
	}
}

// remove drops one subscription. Removal from the map and close(ch) are a
// single critical section, and only the goroutine that removes the entry
// closes the channel — so a racing cancel and Publish-drop can never
// double-close or send on a closed channel.
func (h *Hub[T]) remove(topic string, id int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(topic, id)
}

// removeLocked is remove for callers already holding mu.
func (h *Hub[T]) removeLocked(topic string, id int) {
	subs := h.topics[topic]
	ch, ok := subs[id]
	if !ok {
		return
	}
	delete(subs, id)
	if len(subs) == 0 {
		delete(h.topics, topic)
	}
	close(ch)
}
