// Package security holds Streamly's network egress policy (SSRF protection),
// the egress proxy FFmpeg is forced through, and secret redaction helpers.
package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var ErrBlockedAddress = errors.New("destination address is not allowed")

// blockedPrefixes are never reachable from user-supplied URLs unless an
// operator explicitly allows them (e.g. a local RTMP test server).
var blockedPrefixes = mustPrefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
	"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "100::/64", "2001:db8::/32", "fc00::/7", "fe80::/10", "ff00::/8",
)

func mustPrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		out = append(out, netip.MustParsePrefix(c))
	}
	return out
}

// Policy decides which IPs user-supplied URLs may reach.
type Policy struct {
	allow    []netip.Prefix
	resolver *net.Resolver
	dialer   *net.Dialer
}

// NewPolicy builds a policy. allow is a list of CIDRs or single IPs that are
// reachable even though they are private (operator configuration only).
func NewPolicy(allow []string) (*Policy, error) {
	p := &Policy{resolver: net.DefaultResolver, dialer: &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}}
	for _, a := range allow {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if !strings.Contains(a, "/") {
			ip, err := netip.ParseAddr(a)
			if err != nil {
				return nil, fmt.Errorf("invalid allow entry %q", a)
			}
			a = netip.PrefixFrom(ip, ip.BitLen()).String()
		}
		pfx, err := netip.ParsePrefix(a)
		if err != nil {
			return nil, fmt.Errorf("invalid allow entry %q", a)
		}
		p.allow = append(p.allow, pfx.Masked())
	}
	return p, nil
}

// CheckIP returns ErrBlockedAddress for private, loopback, link-local,
// multicast, documentation and similar ranges (IPv4-mapped and NAT64
// addresses are unwrapped first).
func (p *Policy) CheckIP(ip netip.Addr) error {
	// A zone (fe80::1%eth0) makes netip.Prefix.Contains return false for every
	// prefix, which would let any zoned address through. Found by FuzzCheckIP.
	ip = ip.WithZone("").Unmap()
	if ip.Is6() && netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
	}
	for _, a := range p.allow {
		if a.Contains(ip) {
			return nil
		}
	}
	if !ip.IsValid() || ip.IsUnspecified() {
		return ErrBlockedAddress
	}
	for _, b := range blockedPrefixes {
		if b.Contains(ip) {
			return fmt.Errorf("%w: %s", ErrBlockedAddress, ip)
		}
	}
	return nil
}

// Resolve returns the host's addresses after checking every one of them; a
// host with any blocked address is rejected (defeats mixed A records).
func (p *Policy) Resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		if err := p.CheckIP(ip); err != nil {
			return nil, err
		}
		return []netip.Addr{ip}, nil
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		addr := netip.MustParseAddr("127.0.0.1")
		if err := p.CheckIP(addr); err != nil {
			return nil, err
		}
		return []netip.Addr{addr}, nil
	}
	addrs, err := p.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("could not resolve %s", host)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("could not resolve %s", host)
	}
	for _, a := range addrs {
		if err := p.CheckIP(a); err != nil {
			return nil, err
		}
	}
	return addrs, nil
}

// DialContext resolves, checks, and connects to a vetted IP — the connection
// goes to the address that was checked, so DNS rebinding cannot swap it.
func (p *Policy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addrs, err := p.Resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	return p.dialAddrs(ctx, network, addrs, port)
}

// dialStagger is how long one address gets before the next is tried too.
var dialStagger = 300 * time.Millisecond

// dialAddrs races the vetted addresses (Happy Eyeballs, RFC 8305 style): the
// next address starts after dialStagger, or at once when the previous one
// fails, and the first connection wins. CDNs often publish addresses that
// black-hole; dialing them one after another waited the full timeout for
// each (20+ s before an IPTV stream started).
func (p *Policy) dialAddrs(ctx context.Context, network string, addrs []netip.Addr, port string) (net.Conn, error) {
	if len(addrs) == 1 {
		return p.dialer.DialContext(ctx, network, net.JoinHostPort(addrs[0].String(), port))
	}
	ctx, cancel := context.WithCancel(ctx)
	type result struct {
		conn net.Conn
		err  error
	}
	results := make(chan result, len(addrs))
	failed := make(chan struct{}, len(addrs))
	go func() {
		for i, a := range addrs {
			if i > 0 {
				select {
				case <-time.After(dialStagger):
				case <-failed: // the previous attempt failed: do not wait
				case <-ctx.Done():
					for range addrs[i:] {
						results <- result{err: ctx.Err()}
					}
					return
				}
			}
			go func(a netip.Addr) {
				conn, err := p.dialer.DialContext(ctx, network, net.JoinHostPort(a.String(), port))
				if err != nil {
					failed <- struct{}{}
				}
				results <- result{conn, err}
			}(a)
		}
	}()

	var lastErr error
	for i := range addrs {
		r := <-results
		if r.err == nil {
			cancel()
			// Close the connections that lose the race.
			go func(left int) {
				for range left {
					if l := <-results; l.conn != nil {
						_ = l.conn.Close()
					}
				}
			}(len(addrs) - i - 1)
			return r.conn, nil
		}
		lastErr = r.err
	}
	cancel()
	return nil, lastErr
}

// CheckURL validates scheme and resolves the host against the policy. Use it
// before starting FFmpeg for protocols that do not go through the proxy
// (rtmp, srt), and when saving sources and destinations.
func (p *Policy) CheckURL(ctx context.Context, raw string, schemes ...string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, errors.New("not a valid URL")
	}
	ok := false
	for _, s := range schemes {
		if strings.EqualFold(u.Scheme, s) {
			ok = true
		}
	}
	if !ok {
		return nil, fmt.Errorf("URL must use one of: %s", strings.Join(schemes, ", "))
	}
	if _, err := p.Resolve(ctx, u.Hostname()); err != nil {
		return nil, err
	}
	return u, nil
}
