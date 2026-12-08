package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHubDeliversOnlyToAuthorizedSubscribers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hub := NewHub(NewMemoryBroker(), nil)
	go hub.Run(ctx)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = hub.ServeWS(w, r, func(topic string) bool { return !strings.HasPrefix(topic, "secret") }, nil)
	}))
	defer srv.Close()

	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	defer conn.CloseNow()

	send := func(v any) { b, _ := json.Marshal(v); require.NoError(t, conn.Write(ctx, websocket.MessageText, b)) }
	read := func() map[string]any {
		rctx, c := context.WithTimeout(ctx, 3*time.Second)
		defer c()
		_, data, err := conn.Read(rctx)
		require.NoError(t, err)
		var m map[string]any
		require.NoError(t, json.Unmarshal(data, &m))
		return m
	}

	send(map[string]string{"type": "subscribe", "topic": "broadcast:abc"})
	assert.Equal(t, "subscribed", read()["type"])
	send(map[string]string{"type": "subscribe", "topic": "secret:x"})
	assert.Equal(t, "error", read()["type"])
	send(map[string]string{"type": "subscribe", "topic": "BAD TOPIC"})
	assert.Equal(t, "error", read()["type"])

	require.Eventually(t, func() bool { return hub.ClientCount() == 1 }, time.Second, 10*time.Millisecond)
	hub.Publish("broadcast:other", "ignored", nil, false)
	hub.Publish("broadcast:abc", "broadcast.live", map[string]string{"id": "abc"}, false)
	m := read()
	assert.Equal(t, "broadcast.live", m["type"])
	assert.Equal(t, "broadcast:abc", m["topic"])
}

func TestValidTopic(t *testing.T) {
	assert.True(t, validTopic("overview"))
	assert.True(t, validTopic("broadcast:01a2-ff:logs"))
	assert.False(t, validTopic("broadcast::x"))
	assert.False(t, validTopic("a b"))
	assert.False(t, validTopic(""))
}
