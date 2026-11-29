package monitor

import (
	"context"
	"time"
)

// Loop runs the round on startup, then again after each wait from pace.
// sleep blocks for that wait. The next round starts only after sleep returns.
func Loop(ctx context.Context, pace *Pace, sleep func(context.Context, time.Duration) error, run func(context.Context) (Round, error)) error {
	if sleep == nil {
		sleep = Sleep
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		round, err := run(ctx)
		if err := sleep(ctx, pace.Next(round, err)); err != nil {
			return err
		}
	}
}

// Sleep waits for d or returns when ctx is cancelled.
func Sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
