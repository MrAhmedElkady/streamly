package services

import (
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/spf13/cast"

	"streamly/app/facades"
)

// IPTV accounts usually allow one connection at a time: a second one (a
// preview while a broadcast runs, two broadcasts, a probe) gets refused or
// kicks the first off the air. The guard counts Streamly's own connections
// per account and keeps them within the limit (STREAMLY_IPTV_MAX_CONNECTIONS,
// default 1). Broadcasts come first: starting one stops previews on the same
// account; previews and checks wait their turn.

// Connection kinds, by priority.
const (
	ConnBroadcast = "broadcast"
	ConnPreview   = "preview"
	ConnProbe     = "probe"
)

type connHolder struct {
	id   string // run id, preview key, probe id
	kind string
	name string
	stop func() // previews: stops the process (set by the holder)
	// share, for broadcasts, names the one connection several runs read
	// together (same stream on the same server, through a source relay).
	share string
}

// slot is the connection a holder uses: holders with the same share use one.
func (h *connHolder) slot() string {
	if h.share != "" {
		return "share:" + h.share
	}
	return "id:" + h.id
}

func slotCount(list []*connHolder) int {
	seen := map[string]bool{}
	for _, h := range list {
		seen[h.slot()] = true
	}
	return len(seen)
}

type iptvGuard struct {
	mu   sync.Mutex
	held map[string][]*connHolder
}

var guard = &iptvGuard{held: map[string][]*connHolder{}}

// IPTVGuard is the process-wide connection guard.
func IPTVGuard() *iptvGuard { return guard }

func (g *iptvGuard) limit() int {
	n := cast.ToInt(facades.Config().Env("STREAMLY_IPTV_MAX_CONNECTIONS", 1))
	if n < 1 {
		return 1
	}
	return n
}

// AccountKey identifies the IPTV account a stream URL belongs to, from the
// Xtream Codes layouts (/live/USER/PASS/ID, /USER/PASS/ID, ?username=), or
// "" when the URL is not an account stream (no limit then).
func AccountKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Host)
	if user := u.Query().Get("username"); user != "" {
		return host + "|" + user
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case len(parts) == 4 && (parts[0] == "live" || parts[0] == "movie" || parts[0] == "series" || parts[0] == "timeshift"):
		return host + "|" + parts[1]
	case len(parts) == 3 && isStreamID(parts[2]):
		return host + "|" + parts[0]
	}
	return ""
}

// Acquire takes a connection on the account of rawURL. A broadcast stops
// previews in its way; anything else fails with a ConflictError naming who
// holds the account. The returned release is safe to call more than once.
func (g *iptvGuard) Acquire(rawURL, kind, id, name string, stop func()) (func(), error) {
	return g.AcquireShared(rawURL, kind, id, name, "", stop)
}

// AcquireShared is Acquire for a holder that can share its connection:
// holders with the same non-empty share key (one stream relayed on one
// server) count as one connection.
func (g *iptvGuard) AcquireShared(rawURL, kind, id, name, share string, stop func()) (func(), error) {
	key := AccountKey(rawURL)
	if key == "" {
		return func() {}, nil
	}
	g.mu.Lock()
	list := g.held[key]
	for _, h := range list {
		if h.id == id { // already holds it (a restart of the same run/preview)
			g.mu.Unlock()
			return g.releaser(key, id), nil
		}
	}
	if share != "" {
		for _, h := range list {
			if h.share == share { // rides on a connection already open
				g.held[key] = append(list, &connHolder{id: id, kind: kind, name: name, stop: stop, share: share})
				g.mu.Unlock()
				return g.releaser(key, id), nil
			}
		}
	}
	var evict []*connHolder
	if slotCount(list) >= g.limit() {
		if kind != ConnBroadcast {
			holder := list[0]
			g.mu.Unlock()
			return nil, &ConflictError{Message: busyMessage(holder, g.limit())}
		}
		used := slotCount(list)
		for _, h := range list {
			if h.kind != ConnBroadcast && used >= g.limit() {
				evict = append(evict, h)
				used-- // previews and checks never share
			}
		}
		if used >= g.limit() {
			holder := list[0]
			g.mu.Unlock()
			return nil, &ConflictError{Message: busyMessage(holder, g.limit())}
		}
		kept := list[:0:0]
		for _, h := range list {
			if !containsHolder(evict, h) {
				kept = append(kept, h)
			}
		}
		list = kept
	}
	g.held[key] = append(list, &connHolder{id: id, kind: kind, name: name, stop: stop, share: share})
	g.mu.Unlock()
	for _, h := range evict {
		if h.stop != nil {
			h.stop()
		}
	}
	return g.releaser(key, id), nil
}

func containsHolder(list []*connHolder, h *connHolder) bool {
	for _, x := range list {
		if x == h {
			return true
		}
	}
	return false
}

func (g *iptvGuard) releaser(key, id string) func() {
	var once sync.Once
	return func() {
		once.Do(func() { g.release(key, id) })
	}
}

func (g *iptvGuard) release(key, id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	list := g.held[key]
	for i, h := range list {
		if h.id == id {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(g.held, key)
	} else {
		g.held[key] = list
	}
}

// ReleaseID drops whatever id holds (a run that ended).
func (g *iptvGuard) ReleaseID(id string) {
	g.mu.Lock()
	var keys []string
	for key, list := range g.held {
		for _, h := range list {
			if h.id == id {
				keys = append(keys, key)
			}
		}
	}
	g.mu.Unlock()
	for _, k := range keys {
		g.release(k, id)
	}
}

func busyMessage(h *connHolder, limit int) string {
	who := map[string]string{ConnBroadcast: "the broadcast", ConnPreview: "a preview", ConnProbe: "a check"}[h.kind]
	if h.name != "" {
		who += " " + fmt.Sprintf("%q", h.name)
	}
	conns := "one connection"
	if limit > 1 {
		conns = fmt.Sprintf("%d connections", limit)
	}
	return fmt.Sprintf("This IPTV account allows %s at a time, and %s is using it. Broadcasts of the same channel on the same server share one connection; for another channel, stop it first or raise STREAMLY_IPTV_MAX_CONNECTIONS if your plan allows more.", conns, who)
}
