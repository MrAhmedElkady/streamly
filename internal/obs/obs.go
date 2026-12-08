// Package obs holds process-wide observability state: background job health,
// readiness, and a small Prometheus text-format writer. It has no
// dependencies on the framework so the agent binary can use it too.
package obs

import (
	"fmt"
	"io"
	"log/slog"
	"math"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// JobStats describes one background loop (reconcile, schedules, …).
type JobStats struct {
	Runs        uint64
	Failures    uint64 // panics recovered
	LastSuccess time.Time
	LastRun     time.Duration
}

var (
	jobsMu   sync.Mutex
	jobs     = map[string]*JobStats{}
	draining atomic.Bool
	started  = time.Now()
)

// Track runs fn as one iteration of the named job. A panic is logged and
// counted instead of killing the loop that called it: one bad row must not
// stop schedules or reconciliation for every broadcast.
func Track(name string, log *slog.Logger, fn func()) {
	t0 := time.Now()
	ok := false
	defer func() {
		if r := recover(); r != nil && log != nil {
			log.Error("background job panicked", "job", name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
		jobsMu.Lock()
		defer jobsMu.Unlock()
		s := jobs[name]
		if s == nil {
			s = &JobStats{}
			jobs[name] = s
		}
		s.Runs++
		s.LastRun = time.Since(t0)
		if ok {
			s.LastSuccess = time.Now()
		} else {
			s.Failures++
		}
	}()
	fn()
	ok = true
}

// Jobs returns a copy of every job's stats.
func Jobs() map[string]JobStats {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	out := make(map[string]JobStats, len(jobs))
	for k, v := range jobs {
		out[k] = *v
	}
	return out
}

// Dependency health as last probed. Unknown dependencies count as up, so a
// probe that has not run yet never blocks traffic.
var deps sync.Map // name -> bool

func SetDependency(name string, up bool) { deps.Store(name, up) }

func DependencyUp(name string) bool {
	v, ok := deps.Load(name)
	return !ok || v.(bool)
}

// SetDraining marks the process as shutting down; readiness then fails so a
// load balancer stops sending new requests while runs stop gracefully.
func SetDraining()   { draining.Store(true) }
func Draining() bool { return draining.Load() }

// StartedAt is when the process started.
func StartedAt() time.Time { return started }

// Writer collects samples and emits the Prometheus text exposition format
// (version 0.0.4) on Flush. Samples are grouped by metric family, as the
// format requires, whatever order they were added in.
type Writer struct {
	w        io.Writer
	order    []string
	families map[string]*family
}

type family struct {
	typ, help string
	lines     []string
}

func NewWriter(w io.Writer) *Writer { return &Writer{w: w, families: map[string]*family{}} }

// Labels is a label set; keys are sorted on output.
type Labels map[string]string

// Gauge adds one sample of a value that can go up and down.
func (m *Writer) Gauge(name, help string, v float64, l Labels) { m.sample(name, "gauge", help, v, l) }

// Counter adds one sample of a monotonically increasing value.
func (m *Writer) Counter(name, help string, v float64, l Labels) {
	m.sample(name, "counter", help, v, l)
}

func (m *Writer) sample(name, typ, help string, v float64, l Labels) {
	f := m.families[name]
	if f == nil {
		f = &family{typ: typ, help: help}
		m.families[name] = f
		m.order = append(m.order, name)
	}
	f.lines = append(f.lines, name+formatLabels(l)+" "+formatValue(v))
}

// Flush writes every family in the order it was first seen.
func (m *Writer) Flush() error {
	for _, name := range m.order {
		f := m.families[name]
		if _, err := fmt.Fprintf(m.w, "# HELP %s %s\n# TYPE %s %s\n%s\n", name, escapeHelp(f.help), name, f.typ, strings.Join(f.lines, "\n")); err != nil {
			return err
		}
	}
	return nil
}

func formatLabels(l Labels) string {
	if len(l) == 0 {
		return ""
	}
	keys := make([]string, 0, len(l))
	for k := range l {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(k)
		b.WriteString(`="`)
		b.WriteString(escapeLabel(l[k]))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
var helpEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`)

func escapeLabel(s string) string { return labelEscaper.Replace(s) }
func escapeHelp(s string) string  { return helpEscaper.Replace(s) }

func formatValue(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
