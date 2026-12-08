package security

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// EgressProxy is a minimal HTTP forward proxy that FFmpeg is forced through
// (via http_proxy). Every connection — playlists, segments, redirects, HTTPS
// CONNECT tunnels — is dialed through the Policy, so private addresses stay
// unreachable even when a playlist points at them.
type EgressProxy struct {
	policy   *Policy
	listener net.Listener
	server   *http.Server
	user     string
	pass     string
	logger   *slog.Logger

	mu     sync.Mutex
	active int
	limit  int
}

// StartEgressProxy listens on 127.0.0.1 with random credentials.
func StartEgressProxy(policy *Policy, logger *slog.Logger) (*EgressProxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	p := &EgressProxy{policy: policy, listener: ln, user: "streamly", pass: randomToken(), logger: logger, limit: 512}
	transport := &http.Transport{
		DialContext:           policy.DialContext,
		Proxy:                 nil,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
	}
	p.server = &http.Server{
		Handler:           p.handler(transport),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	go func() {
		if err := p.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("egress proxy stopped", "error", err)
		}
	}()
	return p, nil
}

// URL is the value for FFmpeg's http_proxy environment variable.
func (p *EgressProxy) URL() string {
	return "http://" + p.user + ":" + p.pass + "@" + p.listener.Addr().String()
}

// Env returns environment entries that route FFmpeg's HTTP(S) through the
// proxy, after removing every variable that could bypass it.
func (p *EgressProxy) Env(base []string) []string {
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToLower(k) {
		case "http_proxy", "https_proxy", "no_proxy", "all_proxy":
			continue
		}
		out = append(out, kv)
	}
	return append(out, "http_proxy="+p.URL())
}

func (p *EgressProxy) Close(ctx context.Context) error {
	return p.server.Shutdown(ctx)
}

func (p *EgressProxy) handler(transport *http.Transport) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !p.authorized(r) {
			w.Header().Set("Proxy-Authenticate", `Basic realm="streamly"`)
			http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
			return
		}
		if !p.acquire() {
			http.Error(w, "too many connections", http.StatusServiceUnavailable)
			return
		}
		defer p.release()

		if r.Method == http.MethodConnect {
			p.tunnel(w, r)
			return
		}
		p.forward(w, r, transport)
	})
}

func (p *EgressProxy) tunnel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	dst, err := p.policy.DialContext(ctx, "tcp", r.Host)
	if err != nil {
		p.deny(w, r.Host, err)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		dst.Close()
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	src, buf, err := hj.Hijack()
	if err != nil {
		dst.Close()
		return
	}
	_, _ = src.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	go func() {
		if buf.Reader.Buffered() > 0 {
			_, _ = io.CopyN(dst, buf, int64(buf.Reader.Buffered()))
		}
		_, _ = io.Copy(dst, src)
		_ = dst.(*net.TCPConn).CloseWrite()
	}()
	_, _ = io.Copy(src, dst)
	src.Close()
	dst.Close()
}

func (p *EgressProxy) forward(w http.ResponseWriter, r *http.Request, transport *http.Transport) {
	if r.URL.Scheme != "http" || r.URL.Host == "" {
		http.Error(w, "only absolute http:// URLs are proxied", http.StatusBadRequest)
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.Header.Del("Proxy-Authorization")
	out.Header.Del("Proxy-Connection")
	resp, err := transport.RoundTrip(out)
	if err != nil {
		p.deny(w, r.URL.Host, err)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (p *EgressProxy) deny(w http.ResponseWriter, host string, err error) {
	if errors.Is(err, ErrBlockedAddress) {
		p.logger.Warn("egress blocked", "host", host, "reason", err.Error())
		http.Error(w, "destination not allowed", http.StatusForbidden)
		return
	}
	http.Error(w, "upstream unreachable", http.StatusBadGateway)
}

func (p *EgressProxy) authorized(r *http.Request) bool {
	h := r.Header.Get("Proxy-Authorization")
	enc, ok := strings.CutPrefix(h, "Basic ")
	if !ok {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return false
	}
	want := p.user + ":" + p.pass
	return subtle.ConstantTimeCompare(raw, []byte(want)) == 1
}

func (p *EgressProxy) acquire() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active >= p.limit {
		return false
	}
	p.active++
	return true
}

func (p *EgressProxy) release() {
	p.mu.Lock()
	p.active--
	p.mu.Unlock()
}

func randomToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
