package monitor

import (
	"math/rand/v2"
	"time"
)

const (
	fastMin      = 30 * time.Second
	fastMax      = 2 * time.Minute
	slowMin      = 90 * time.Second
	slowMax      = 2 * time.Minute
	stepMin      = 10 * time.Second
	stepMax      = 30 * time.Second
	capWait      = 5 * time.Minute
	pauseFor     = 10 * time.Minute
	pauseAfter   = 3
	recentWindow = int64(30)
	recentFast   = 5
)

// Round is what one pass publishes into the pace.
// Recent counts messages whose Telegram date falls in the 30s before the round clock.
// Sampled is false when the round only stored a first watermark.
type Round struct {
	Recent  int
	Sampled bool
}

// Pace chooses the wait after a round. It starts in the fast band.
type Pace struct {
	fast  bool
	fails int
	wait  time.Duration
	draw  func(lo, hi time.Duration) time.Duration
}

// NewPace uses draw for inclusive durations. A nil draw uses Draw.
func NewPace(draw func(lo, hi time.Duration) time.Duration) *Pace {
	if draw == nil {
		draw = Draw
	}
	return &Pace{fast: true, draw: draw}
}

// Draw returns a whole-second duration from lo through hi.
func Draw(lo, hi time.Duration) time.Duration {
	if hi < lo {
		lo, hi = hi, lo
	}
	span := int64((hi - lo) / time.Second)
	return lo + time.Duration(rand.Int64N(span+1))*time.Second
}

// Next is the wait after a round that returned err.
// A sampled round with fewer than five recent messages leaves the slow band.
// Consecutive errors add 10s to 30s, capped at 5min. The third waits 10min and clears the streak.
func (p *Pace) Next(round Round, err error) time.Duration {
	if err != nil {
		p.fails++
		if p.fails >= pauseAfter {
			p.fails = 0
			p.wait = 0
			return pauseFor
		}
		if p.wait == 0 {
			lo, hi := p.span()
			p.wait = p.draw(lo, hi)
		}
		p.wait += p.draw(stepMin, stepMax)
		if p.wait > capWait {
			p.wait = capWait
		}
		return p.wait
	}
	p.fails = 0
	if round.Sampled {
		p.fast = round.Recent >= recentFast
	}
	lo, hi := p.span()
	p.wait = p.draw(lo, hi)
	return p.wait
}

func (p *Pace) span() (time.Duration, time.Duration) {
	if p.fast {
		return fastMin, fastMax
	}
	return slowMin, slowMax
}
