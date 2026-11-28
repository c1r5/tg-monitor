package monitor

import (
	"context"
	"time"
)

// Loop runs the round once, then again on each tick. The next tick waits until the round returns.
func Loop(ctx context.Context, ticks <-chan struct{}, run func(context.Context) error) error {
	_ = run(ctx)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, ok := <-ticks:
			if !ok {
				return nil
			}
			_ = run(ctx)
		}
	}
}

// Hourly sends a tick every hour until ctx is cancelled.
func Hourly(ctx context.Context) <-chan struct{} {
	ticks := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				select {
				case ticks <- struct{}{}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return ticks
}
