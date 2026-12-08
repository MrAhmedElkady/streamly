package obs

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestTrackRecoversPanics(t *testing.T) {
	Track("t-ok", nil, func() {})
	Track("t-bad", nil, func() { panic("boom") })
	j := Jobs()
	if j["t-ok"].Runs != 1 || j["t-ok"].Failures != 0 || time.Since(j["t-ok"].LastSuccess) > time.Second {
		t.Fatalf("ok job: %+v", j["t-ok"])
	}
	if j["t-bad"].Failures != 1 || !j["t-bad"].LastSuccess.IsZero() {
		t.Fatalf("bad job: %+v", j["t-bad"])
	}
}

func TestWriterFormat(t *testing.T) {
	var b bytes.Buffer
	w := NewWriter(&b)
	w.Gauge("x_up", "Up.\nTwo lines", 1, nil)
	w.Gauge("x_up", "ignored", 0, Labels{"b": `q"uo\te`, "a": "1"})
	w.Counter("x_total", "Total.", 3, nil)
	w.Gauge("x_up", "", 2, Labels{"a": "2"}) // interleaved: must be grouped
	_ = w.Flush()
	want := "# HELP x_up Up.\\nTwo lines\n# TYPE x_up gauge\nx_up 1\nx_up{a=\"1\",b=\"q\\\"uo\\\\te\"} 0\nx_up{a=\"2\"} 2\n# HELP x_total Total.\n# TYPE x_total counter\nx_total 3\n"
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b.String(), want)
	}
	if !strings.Contains(formatValue(1.5e9), "1.5e+09") {
		t.Fatal(formatValue(1.5e9))
	}
}
