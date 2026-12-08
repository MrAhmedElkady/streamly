package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	sendBuffer   = 256
	pingInterval = 25 * time.Second
	writeTimeout = 10 * time.Second
	maxTopics    = 64
)

// Authorizer decides whether the connected user may subscribe to a topic.
type Authorizer func(topic string) bool

type Client struct {
	conn      *websocket.Conn
	authorize Authorizer
	send      chan []byte
	closeOnce sync.Once
	done      chan struct{}

	mu     sync.RWMutex
	topics map[string]struct{}
}

type clientMessage struct {
	Type  string `json:"type"` // subscribe | unsubscribe | ping
	Topic string `json:"topic"`
}

type serverMessage struct {
	Type  string `json:"type"` // subscribed | unsubscribed | error | pong
	Topic string `json:"topic,omitempty"`
	Error string `json:"error,omitempty"`
}

// ServeWS upgrades the request and serves the client until it disconnects.
// originPatterns are host patterns accepted in the Origin header (same-origin
// is always accepted by the library).
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request, authorize Authorizer, originPatterns []string) error {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: originPatterns})
	if err != nil {
		return err
	}
	conn.SetReadLimit(4096)
	c := &Client{conn: conn, authorize: authorize, send: make(chan []byte, sendBuffer), done: make(chan struct{}), topics: map[string]struct{}{}}
	h.add(c)
	defer h.remove(c)

	// The HTTP request context may carry a short deadline; the socket must outlive it.
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	go c.writeLoop(ctx)
	c.readLoop(ctx)
	c.close(websocket.StatusNormalClosure, "")
	return nil
}

func (c *Client) readLoop(ctx context.Context) {
	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			return
		}
		var m clientMessage
		if json.Unmarshal(data, &m) != nil {
			c.reply(serverMessage{Type: "error", Error: "invalid message"})
			continue
		}
		switch m.Type {
		case "ping":
			c.reply(serverMessage{Type: "pong"})
		case "subscribe":
			if !validTopic(m.Topic) || !c.authorize(m.Topic) {
				c.reply(serverMessage{Type: "error", Topic: m.Topic, Error: "not allowed"})
				continue
			}
			c.mu.Lock()
			if len(c.topics) >= maxTopics {
				c.mu.Unlock()
				c.reply(serverMessage{Type: "error", Topic: m.Topic, Error: "too many subscriptions"})
				continue
			}
			c.topics[m.Topic] = struct{}{}
			c.mu.Unlock()
			c.reply(serverMessage{Type: "subscribed", Topic: m.Topic})
		case "unsubscribe":
			c.mu.Lock()
			delete(c.topics, m.Topic)
			c.mu.Unlock()
			c.reply(serverMessage{Type: "unsubscribed", Topic: m.Topic})
		}
	}
}

func (c *Client) writeLoop(ctx context.Context) {
	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	for {
		select {
		case msg := <-c.send:
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				c.close(websocket.StatusGoingAway, "write failed")
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.conn.Ping(pctx)
			cancel()
			if err != nil {
				c.close(websocket.StatusGoingAway, "ping failed")
				return
			}
		case <-c.done:
			return
		case <-ctx.Done():
			return
		}
	}
}

func (c *Client) subscribed(topic string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.topics[topic]
	return ok
}

func (c *Client) enqueue(payload []byte, lossy bool) {
	select {
	case c.send <- payload:
	default:
		if !lossy {
			// A lifecycle event cannot be dropped silently: disconnect so the
			// client reconnects and refetches state.
			c.close(websocket.StatusTryAgainLater, "client too slow")
		}
	}
}

func (c *Client) reply(m serverMessage) {
	b, _ := json.Marshal(m)
	c.enqueue(b, false)
}

func (c *Client) close(code websocket.StatusCode, reason string) {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.conn.Close(code, reason)
	})
}

// validTopic accepts "overview", "notifications", "<kind>:<uuid>" and
// "<kind>:<uuid>:<sub>" with simple characters only.
func validTopic(t string) bool {
	if t == "" || len(t) > 100 {
		return false
	}
	for _, r := range t {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == ':' || r == '-' || r == '_') {
			return false
		}
	}
	return !strings.Contains(t, "::")
}
