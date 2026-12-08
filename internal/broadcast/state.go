// Package broadcast holds the broadcast lifecycle: the status state machine,
// recovery backoff, and the per-node Engine that runs FFmpeg pipelines.
package broadcast

import (
	"fmt"
	"math/rand/v2"
	"time"
)

type Status string

const (
	Draft        Status = "draft"
	Scheduled    Status = "scheduled"
	Starting     Status = "starting"
	Live         Status = "live"
	Reconnecting Status = "reconnecting"
	Stopping     Status = "stopping"
	Stopped      Status = "stopped"
	Failed       Status = "failed"
)

var transitions = map[Status][]Status{
	Draft:        {Scheduled, Starting},
	Scheduled:    {Draft, Starting, Stopped},
	Starting:     {Live, Failed, Stopping, Reconnecting},
	Live:         {Reconnecting, Stopping, Failed, Stopped},
	Reconnecting: {Starting, Live, Failed, Stopping, Stopped},
	Stopping:     {Stopped, Failed},
	Stopped:      {Starting, Scheduled, Draft},
	Failed:       {Starting, Scheduled, Stopped, Draft},
}

// CanTransition reports whether from → to is a legal move.
func CanTransition(from, to Status) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

func Transition(from, to Status) error {
	if !CanTransition(from, to) {
		return fmt.Errorf("cannot change broadcast from %s to %s", from, to)
	}
	return nil
}

// IsActive reports whether a status means a process is (or is about to be) running.
func (s Status) IsActive() bool {
	return s == Starting || s == Live || s == Reconnecting || s == Stopping
}

// CanStart reports whether a broadcast in this status may be started.
func (s Status) CanStart() bool { return CanTransition(s, Starting) && s != Reconnecting }

// Backoff returns the delay before recovery attempt n (1-based): exponential
// from initial, capped at max, with ±20% jitter so many broadcasts failing
// together do not retry in lockstep.
func Backoff(attempt int, initial, max time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if initial <= 0 {
		initial = 2 * time.Second
	}
	if max < initial {
		max = initial
	}
	d := initial
	for i := 1; i < attempt && d < max; i++ {
		d *= 2
	}
	if d > max {
		d = max
	}
	jitter := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(d) * jitter)
}
