package ffmpeg

import (
	"bufio"
	"io"
	"strconv"
	"strings"
	"time"
)

// Progress is one block of `-progress` output.
type Progress struct {
	Frame       int64         `json:"frame"`
	FPS         float64       `json:"fps"`
	BitrateKbps float64       `json:"bitrate_kbps"`
	TotalSize   int64         `json:"total_size"`
	OutTime     time.Duration `json:"out_time_ns"`
	Speed       float64       `json:"speed"`
	DupFrames   int64         `json:"dup_frames"`
	DropFrames  int64         `json:"drop_frames"`
	End         bool          `json:"end"`
	At          time.Time     `json:"at"`
}

// ReadProgress parses key=value blocks terminated by `progress=continue|end`
// and calls fn for each block until r is closed.
func ReadProgress(r io.Reader, fn func(Progress)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 64*1024)
	var p Progress
	for sc.Scan() {
		key, val, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch key {
		case "frame":
			p.Frame, _ = strconv.ParseInt(val, 10, 64)
		case "fps":
			p.FPS, _ = strconv.ParseFloat(val, 64)
		case "bitrate":
			// "4512.3kbits/s" or "N/A"
			p.BitrateKbps, _ = strconv.ParseFloat(strings.TrimSuffix(val, "kbits/s"), 64)
		case "total_size":
			p.TotalSize, _ = strconv.ParseInt(val, 10, 64)
		case "out_time_us":
			if us, err := strconv.ParseInt(val, 10, 64); err == nil && us >= 0 {
				p.OutTime = time.Duration(us) * time.Microsecond
			}
		case "speed":
			p.Speed, _ = strconv.ParseFloat(strings.TrimSuffix(val, "x"), 64)
		case "dup_frames":
			p.DupFrames, _ = strconv.ParseInt(val, 10, 64)
		case "drop_frames":
			p.DropFrames, _ = strconv.ParseInt(val, 10, 64)
		case "progress":
			p.End = val == "end"
			p.At = time.Now().UTC()
			fn(p)
			p = Progress{}
		}
	}
	return sc.Err()
}
