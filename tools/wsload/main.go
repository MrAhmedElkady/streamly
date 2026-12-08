// Command wsload opens many realtime WebSocket clients against a running
// Streamly and reports delivery: messages per second, end-to-end latency
// (server event timestamp to client receipt; run it on the same host), and
// disconnects.
//
//	go run ./tools/wsload -cookiejar cookies.txt -n 500 -topics overview,broadcast:<id> -d 60s
//
// The cookie jar is a curl (Netscape format) file holding a signed-in session.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

func main() {
	var (
		url     = flag.String("url", "ws://127.0.0.1:3000/ws", "WebSocket URL")
		origin  = flag.String("origin", "http://127.0.0.1:3000", "Origin header (must match APP_URL's host)")
		jar     = flag.String("cookiejar", "", "curl cookie jar with a signed-in session")
		n       = flag.Int("n", 100, "clients")
		topics  = flag.String("topics", "overview", "comma-separated topics")
		dur     = flag.Duration("d", 30*time.Second, "test duration after all clients connect")
		rampGap = flag.Duration("ramp", 2*time.Millisecond, "delay between client connects")
	)
	flag.Parse()
	cookie, err := readJar(*jar)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cookiejar:", err)
		os.Exit(2)
	}

	var (
		connected, failed, dropped atomic.Int64
		msgs                       atomic.Int64
		mu                         sync.Mutex
		lat                        []time.Duration
		byType                     = map[string]int64{}
		wg                         sync.WaitGroup
	)
	ctx, cancel := context.WithCancel(context.Background())
	measuring := atomic.Bool{}

	t0 := time.Now()
	for i := 0; i < *n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := http.Header{"Cookie": {cookie}, "Origin": {*origin}}
			dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
			c, _, err := websocket.Dial(dctx, *url, &websocket.DialOptions{HTTPHeader: h})
			dcancel()
			if err != nil {
				failed.Add(1)
				return
			}
			c.SetReadLimit(1 << 20)
			defer c.CloseNow()
			connected.Add(1)
			for _, t := range strings.Split(*topics, ",") {
				b, _ := json.Marshal(map[string]string{"type": "subscribe", "topic": t})
				_ = c.Write(ctx, websocket.MessageText, b)
			}
			for {
				_, data, err := c.Read(ctx)
				if err != nil {
					if ctx.Err() == nil {
						dropped.Add(1)
					}
					return
				}
				now := time.Now()
				var ev struct {
					Type string    `json:"type"`
					TS   time.Time `json:"ts"`
				}
				if json.Unmarshal(data, &ev) != nil || ev.TS.IsZero() || !measuring.Load() {
					continue
				}
				msgs.Add(1)
				mu.Lock()
				lat = append(lat, now.Sub(ev.TS))
				byType[ev.Type]++
				mu.Unlock()
			}
		}()
		time.Sleep(*rampGap)
	}
	for deadline := time.Now().Add(15 * time.Second); connected.Load()+failed.Load() < int64(*n) && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Printf("connected %d/%d in %s (failed %d)\n", connected.Load(), *n, time.Since(t0).Round(time.Millisecond), failed.Load())
	measuring.Store(true)
	time.Sleep(*dur)
	measuring.Store(false)
	cancel()
	wg.Wait()

	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	pct := func(p float64) time.Duration {
		if len(lat) == 0 {
			return 0
		}
		return lat[int(p*float64(len(lat)-1))].Round(100 * time.Microsecond)
	}
	fmt.Printf("received %d events in %s (%.0f/s across all clients)\n", msgs.Load(), *dur, float64(msgs.Load())/dur.Seconds())
	fmt.Printf("latency p50 %s  p95 %s  p99 %s  max %s\n", pct(.5), pct(.95), pct(.99), pct(1))
	fmt.Printf("disconnected by server during test: %d\n", dropped.Load())
	for t, c := range byType {
		fmt.Printf("  %-20s %d\n", t, c)
	}
}

// readJar returns "name=value; …" for every cookie in a curl cookie jar.
func readJar(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var parts []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimPrefix(s.Text(), "#HttpOnly_")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) == 7 {
			parts = append(parts, f[5]+"="+f[6])
		}
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("no cookies in %s", path)
	}
	return strings.Join(parts, "; "), nil
}
