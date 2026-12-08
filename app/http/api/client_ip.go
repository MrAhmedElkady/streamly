package api

import (
	"net"
	"net/netip"
	"strings"
	"sync"

	"github.com/goravel/framework/contracts/http"
	"github.com/spf13/cast"

	"streamly/app/facades"
)

// ClientIP returns the address of the client that made the request.
//
// X-Forwarded-For is honoured only when the connection comes from a proxy
// listed in STREAMLY_TRUSTED_PROXIES. The header is then read right to left,
// skipping trusted hops. Gin's own ClientIP trusts the header from anyone by
// default, which let a client choose its own rate-limit bucket by sending a
// different X-Forwarded-For on every request.
func ClientIP(ctx http.Context) string {
	r := ctx.Request().Origin()
	return ResolveClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For"), trustedProxies())
}

// ResolveClientIP is ClientIP without the request: the socket peer address,
// the X-Forwarded-For header and the trusted proxy ranges.
func ResolveClientIP(remoteAddr, xff string, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	if !isTrusted(peer, trusted) {
		return peer.String()
	}
	hops := strings.Split(xff, ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break // malformed: stop at the last address we could trust
		}
		ip = ip.Unmap()
		if !isTrusted(ip, trusted) {
			return ip.String()
		}
		peer = ip
	}
	return peer.String()
}

var (
	proxiesOnce sync.Once
	proxies     []netip.Prefix
)

func trustedProxies() []netip.Prefix {
	proxiesOnce.Do(func() {
		proxies = ParseTrustedProxies(cast.ToStringSlice(facades.Config().Get("streamly.trusted_proxies")))
	})
	return proxies
}

// ParseTrustedProxies turns IPs and CIDRs into prefixes, skipping invalid ones.
func ParseTrustedProxies(list []string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "/") {
			if ip, err := netip.ParseAddr(s); err == nil {
				out = append(out, netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()))
			}
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
		}
	}
	return out
}

func isTrusted(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
