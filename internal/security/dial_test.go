package security

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A host whose first addresses black-hole must still connect quickly through
// its working address (the IPTV CDN that took 20+ s before the race).
func TestDialRacesPastBlackholedAddresses(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	p, err := NewPolicy([]string{"10.255.255.0/24", "127.0.0.1"})
	require.NoError(t, err)
	// 10.255.255.x: non-routable, a connect hangs until the dial timeout.
	addrs := []netip.Addr{netip.MustParseAddr("10.255.255.1"), netip.MustParseAddr("10.255.255.2"), netip.MustParseAddr("127.0.0.1")}

	start := time.Now()
	conn, err := p.dialAddrs(context.Background(), "tcp", addrs, port)
	require.NoError(t, err)
	_ = conn.Close()
	assert.Less(t, time.Since(start), 2*time.Second, "did not wait for the black-holed addresses")
}

func TestDialFailsWhenAllFail(t *testing.T) {
	p, err := NewPolicy([]string{"127.0.0.1"})
	require.NoError(t, err)
	// Nothing listens on port 1: each attempt is refused at once.
	start := time.Now()
	_, err = p.dialAddrs(context.Background(), "tcp", []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("127.0.0.1")}, "1")
	assert.Error(t, err)
	assert.Less(t, time.Since(start), time.Second, "a refused attempt starts the next one at once")
}
