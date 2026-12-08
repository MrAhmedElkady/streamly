package security

import (
	"net/netip"
	"testing"
)

// FuzzCheckIP compares the policy against an independent oracle built from the
// standard library's address classification: nothing the oracle calls
// internal may pass.
func FuzzCheckIP(f *testing.F) {
	for _, s := range []string{"127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::7f00:1", "fe80::1%eth0", "::1", "8.8.8.8", "2606:4700::1111"} {
		f.Add(s)
	}
	p, _ := NewPolicy(nil)
	f.Fuzz(func(t *testing.T, s string) {
		ip, err := netip.ParseAddr(s)
		if err != nil {
			return
		}
		if p.CheckIP(ip) != nil {
			return
		}
		u := ip.WithZone("").Unmap()
		if u.IsLoopback() || u.IsPrivate() || u.IsLinkLocalUnicast() || u.IsLinkLocalMulticast() ||
			u.IsInterfaceLocalMulticast() || u.IsMulticast() || u.IsUnspecified() {
			t.Fatalf("CheckIP allowed internal address %s", ip)
		}
	})
}
