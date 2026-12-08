// Package realtime fans out server events to browser WebSocket clients.
//
// Producers call Hub.Publish. Events go through a Broker (Redis pub/sub in
// production, in-memory in tests) so every API instance receives every event
// and delivers it to its own subscribed sockets.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

// Event is the wire format sent to clients.
type Event struct {
	Topic string    `json:"topic"`
	Type  string    `json:"type"`
	Data  any       `json:"data,omitempty"`
	TS    time.Time `json:"ts"`
	// Lossy events (progress, logs) may be dropped for a slow client; the
	// rest (lifecycle) never are — a client that cannot keep up is disconnected
	// and resyncs on reconnect.
	Lossy bool `json:"-"`
}

type wireEvent struct {
	Event
	Lossy bool `json:"lossy"`
}

// Broker moves events between API instances.
type Broker interface {
	Publish(ctx context.Context, payload []byte) error
	// Run delivers every published payload (including our own) to fn until ctx ends.
	Run(ctx context.Context, fn func(payload []byte)) error
}

type Hub struct {
	broker Broker
	logger *slog.Logger

	mu      sync.RWMutex
	clients map[*Client]struct{}
}

func NewHub(broker Broker, logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{broker: broker, logger: logger, clients: map[*Client]struct{}{}}
}

// Run consumes the broker until ctx is cancelled.
func (h *Hub) Run(ctx context.Context) error {
	return h.broker.Run(ctx, func(payload []byte) {
		var w wireEvent
		if err := json.Unmarshal(payload, &w); err != nil {
			return
		}
		w.Event.Lossy = w.Lossy
		h.dispatch(w.Event, payload)
	})
}

// Publish sends an event to every subscriber of its topic on every instance.
func (h *Hub) Publish(topic, typ string, data any, lossy bool) {
	payload, err := json.Marshal(wireEvent{Event: Event{Topic: topic, Type: typ, Data: data, TS: time.Now().UTC()}, Lossy: lossy})
	if err != nil {
		h.logger.Error("realtime: marshal event", "type", typ, "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.broker.Publish(ctx, payload); err != nil {
		h.logger.Warn("realtime: publish failed", "type", typ, "error", err)
	}
}

func (h *Hub) dispatch(e Event, payload []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if c.subscribed(e.Topic) {
			c.enqueue(payload, e.Lossy)
		}
	}
}

func (h *Hub) add(c *Client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *Hub) remove(c *Client) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

// ClientCount is exposed for diagnostics.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// MemoryBroker is a single-process broker.
type MemoryBroker struct {
	ch chan []byte
}

func NewMemoryBroker() *MemoryBroker { return &MemoryBroker{ch: make(chan []byte, 1024)} }

func (b *MemoryBroker) Publish(ctx context.Context, payload []byte) error {
	select {
	case b.ch <- payload:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *MemoryBroker) Run(ctx context.Context, fn func([]byte)) error {
	for {
		select {
		case p := <-b.ch:
			fn(p)
		case <-ctx.Done():
			return nil
		}
	}
}
