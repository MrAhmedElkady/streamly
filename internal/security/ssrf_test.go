package security

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckIP(t *testing.T) {
	p, err := NewPolicy(nil)
	require.NoError(t, err)
	blocked := []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1",
		"0.0.0.0", "224.0.0.1", "::1", "fd00::1", "fe80::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::a00:1"}
	for _, ip := range blocked {
		assert.ErrorIs(t, p.CheckIP(netip.MustParseAddr(ip)), ErrBlockedAddress, ip)
	}
	for _, ip := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111", "64:ff9b::808:808"} {
		assert.NoError(t, p.CheckIP(netip.MustParseAddr(ip)), ip)
	}
}

func TestAllowList(t *testing.T) {
	p, err := NewPolicy([]string{"127.0.0.1", "10.10.0.0/16"})
	require.NoError(t, err)
	assert.NoError(t, p.CheckIP(netip.MustParseAddr("127.0.0.1")))
	assert.NoError(t, p.CheckIP(netip.MustParseAddr("10.10.5.5")))
	assert.Error(t, p.CheckIP(netip.MustParseAddr("127.0.0.2")))
	assert.Error(t, p.CheckIP(netip.MustParseAddr("10.11.0.1")))

	_, err = NewPolicy([]string{"not-an-ip"})
	assert.Error(t, err)
}

func TestCheckURL(t *testing.T) {
	p, _ := NewPolicy(nil)
	ctx := context.Background()
	_, err := p.CheckURL(ctx, "rtmp://127.0.0.1/live/x", "rtmp", "rtmps")
	assert.ErrorIs(t, err, ErrBlockedAddress)
	_, err = p.CheckURL(ctx, "rtmp://localhost/live/x", "rtmp")
	assert.ErrorIs(t, err, ErrBlockedAddress)
	_, err = p.CheckURL(ctx, "http://1.1.1.1/x.m3u8", "rtmp")
	assert.ErrorContains(t, err, "must use one of")
	_, err = p.CheckURL(ctx, "rtmp://1.1.1.1/live", "rtmp")
	assert.NoError(t, err)
}

func proxiedClient(proxy *EgressProxy) *http.Client {
	u, _ := url.Parse(proxy.URL())
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}}
}

func TestEgressProxyBlocksPrivateTargets(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "secret") }))
	defer upstream.Close()

	policy, _ := NewPolicy(nil)
	proxy, err := StartEgressProxy(policy, nil)
	require.NoError(t, err)
	defer proxy.Close(context.Background())

	resp, err := proxiedClient(proxy).Get(upstream.URL)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestEgressProxyAllowsAllowListedAndRequiresAuth(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer upstream.Close()

	policy, _ := NewPolicy([]string{"127.0.0.1"})
	proxy, err := StartEgressProxy(policy, nil)
	require.NoError(t, err)
	defer proxy.Close(context.Background())

	resp, err := proxiedClient(proxy).Get(upstream.URL)
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.Equal(t, "ok", string(body))

	noAuth, _ := url.Parse("http://" + proxy.listener.Addr().String())
	c := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(noAuth)}}
	resp, err = c.Get(upstream.URL)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusProxyAuthRequired, resp.StatusCode)
}

func TestProxyEnvStripsBypassVariables(t *testing.T) {
	policy, _ := NewPolicy(nil)
	proxy, err := StartEgressProxy(policy, nil)
	require.NoError(t, err)
	defer proxy.Close(context.Background())
	env := proxy.Env([]string{"PATH=/bin", "NO_PROXY=*", "https_proxy=http://x", "HTTP_PROXY=http://y"})
	assert.Equal(t, []string{"PATH=/bin", "http_proxy=" + proxy.URL()}, env)
}

// TestFFprobeHonorsProxy proves FFmpeg actually goes through the proxy:
// the same local HLS stream is blocked by default and reachable when allowed.
func TestFFprobeHonorsProxy(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	dir := t.TempDir()
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25",
		"-t", "2", "-c:v", "libx264", "-preset", "ultrafast", "-f", "hls", "-hls_time", "1", filepath.Join(dir, "s.m3u8")).CombinedOutput()
	require.NoError(t, err, string(out))
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	probe := func(allow []string) error {
		policy, _ := NewPolicy(allow)
		proxy, err := StartEgressProxy(policy, nil)
		require.NoError(t, err)
		defer proxy.Close(context.Background())
		cmd := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv", srv.URL+"/s.m3u8")
		cmd.Env = proxy.Env(os.Environ())
		return cmd.Run()
	}
	assert.Error(t, probe(nil), "private upstream must be blocked through the proxy")
	assert.NoError(t, probe([]string{"127.0.0.1"}), "allow-listed upstream must work through the proxy")
}
