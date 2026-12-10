package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccountKey(t *testing.T) {
	for raw, want := range map[string]string{
		"http://vpn.example.net:80/dcf4979ea1/50333341e0/1836254": "vpn.example.net:80|dcf4979ea1",
		"http://x.com:8080/live/bob/secret/12.ts":                 "x.com:8080|bob",
		"http://X.com:8080/movie/bob/secret/9.mkv":                "x.com:8080|bob",
		"http://x.com/get.php?username=bob&password=p":            "x.com|bob",
		"https://cdn.example.com/hls/news/index.m3u8":             "",
		"https://bein.example.tv/playlist.m3u8":                   "",
	} {
		assert.Equal(t, want, AccountKey(raw), raw)
	}
}

func TestGuardOneConnectionPerAccount(t *testing.T) {
	g := &iptvGuard{held: map[string][]*connHolder{}}
	a := "http://x.com/live/bob/secret/1.ts"
	b := "http://x.com/live/bob/secret/2.ts" // same account, other channel

	stopped := false
	relPreview, err := g.Acquire(a, ConnPreview, "preview:1", "Ch 1", func() { stopped = true })
	require.NoError(t, err)

	// A probe waits its turn.
	_, err = g.Acquire(b, ConnProbe, "probe:2", "Ch 2", nil)
	assert.ErrorContains(t, err, "a preview")

	// A broadcast takes over and stops the preview.
	relRun, err := g.Acquire(b, ConnBroadcast, "run1", "Evening", nil)
	require.NoError(t, err)
	assert.True(t, stopped)
	relPreview() // the stopped preview releasing late does not free the run's slot

	// A second broadcast or a preview is refused while it runs.
	_, err = g.Acquire(a, ConnBroadcast, "run2", "Other", nil)
	assert.ErrorContains(t, err, `the broadcast "Evening"`)
	_, err = g.Acquire(a, ConnPreview, "preview:1", "Ch 1", nil)
	assert.Error(t, err)

	// Other accounts and plain links are not limited.
	_, err = g.Acquire("http://x.com/live/alice/pw/1.ts", ConnPreview, "preview:3", "", nil)
	assert.NoError(t, err)
	_, err = g.Acquire("https://cdn.example.com/a.m3u8", ConnBroadcast, "run3", "", nil)
	assert.NoError(t, err)

	relRun()
	_, err = g.Acquire(a, ConnBroadcast, "run2", "Other", nil)
	assert.NoError(t, err)
	g.ReleaseID("run2")
	assert.Empty(t, g.held["x.com|bob"])
}

func TestGuardSharedBroadcastsUseOneConnection(t *testing.T) {
	g := &iptvGuard{held: map[string][]*connHolder{}}
	a := "http://x.com/live/bob/secret/1.ts"
	b := "http://x.com/live/bob/secret/2.ts"
	shareA := "local\x00" + a

	_, err := g.AcquireShared(a, ConnBroadcast, "run1", "Studio 1", shareA, nil)
	require.NoError(t, err)
	// Same channel, same server: rides on the open connection.
	_, err = g.AcquireShared(a, ConnBroadcast, "run2", "Studio 2", shareA, nil)
	require.NoError(t, err)
	// Same channel on another server, or another channel: a second connection.
	_, err = g.AcquireShared(a, ConnBroadcast, "run3", "Remote", "node2\x00"+a, nil)
	assert.ErrorContains(t, err, "Studio 1")
	_, err = g.AcquireShared(b, ConnBroadcast, "run4", "Other", "local\x00"+b, nil)
	assert.Error(t, err)

	// The connection stays held until both runs end.
	g.ReleaseID("run1")
	_, err = g.Acquire(b, ConnPreview, "preview:2", "", nil)
	assert.Error(t, err)
	g.ReleaseID("run2")
	_, err = g.AcquireShared(b, ConnBroadcast, "run4", "Other", "local\x00"+b, nil)
	assert.NoError(t, err)
}
