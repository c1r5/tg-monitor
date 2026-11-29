package monitor

import (
	"math/rand/v2"
	"time"
)

const (
	memberEvery = 15 * time.Minute
	stepMin     = 10 * time.Second
	stepMax     = 30 * time.Second
	capWait     = 5 * time.Minute
	pauseFor    = 10 * time.Minute
	pauseAfter  = 3
)

// Pace waits 15 minutes after a member sync. Consecutive errors add 10s to 30s, capped at 5min.
// The third error waits 10min and clears the streak.
type Pace struct {
	fails int
	wait  time.Duration
	draw  func(lo, hi time.Duration) time.Duration
}

// NewPace uses draw for inclusive durations. A nil draw uses Draw.
func NewPace(draw func(lo, hi time.Duration) time.Duration) *Pace {
	if draw == nil {
		draw = Draw
	}
	return &Pace{draw: draw}
}

// Draw returns a whole-second duration from lo through hi.
func Draw(lo, hi time.Duration) time.Duration {
	if hi < lo {
		lo, hi = hi, lo
	}
	span := int64((hi - lo) / time.Second)
	return lo + time.Duration(rand.Int64N(span+1))*time.Second
}

// Next is the wait after a sync that returned err.
func (p *Pace) Next(err error) time.Duration {
	if err != nil {
		p.fails++
		if p.fails >= pauseAfter {
			p.fails = 0
			p.wait = 0
			return pauseFor
		}
		if p.wait == 0 {
			p.wait = memberEvery
		}
		p.wait += p.draw(stepMin, stepMax)
		if p.wait > capWait {
			p.wait = capWait
		}
		return p.wait
	}
	p.fails = 0
	p.wait = memberEvery
	return memberEvery
}
