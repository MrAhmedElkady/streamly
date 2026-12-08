package api

import "testing"

func TestResolveClientIP(t *testing.T) {
	trusted := ParseTrustedProxies([]string{"127.0.0.1", "10.0.0.0/8", "bogus"})
	cases := []struct{ name, remote, xff, want string }{
		{"direct client, header ignored", "203.0.113.7:5000", "1.1.1.1", "203.0.113.7"},
		{"untrusted peer cannot spoof", "198.51.100.2:1", "127.0.0.1, 9.9.9.9", "198.51.100.2"},
		{"trusted proxy, one hop", "127.0.0.1:443", "203.0.113.7", "203.0.113.7"},
		{"client-supplied prefix is ignored", "127.0.0.1:443", "6.6.6.6, 203.0.113.7", "203.0.113.7"},
		{"chain of trusted proxies", "127.0.0.1:443", "203.0.113.7, 10.1.2.3", "203.0.113.7"},
		{"trusted proxy, no header", "127.0.0.1:443", "", "127.0.0.1"},
		{"malformed hop stops the walk", "127.0.0.1:443", "203.0.113.7, junk", "127.0.0.1"},
		{"ipv4-mapped peer", "[::ffff:127.0.0.1]:443", "203.0.113.9", "203.0.113.9"},
	}
	for _, c := range cases {
		if got := ResolveClientIP(c.remote, c.xff, trusted); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if len(trusted) != 2 {
		t.Fatalf("invalid entries must be skipped: %v", trusted)
	}
}
