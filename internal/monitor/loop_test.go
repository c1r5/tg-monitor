package monitor

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestLoop(t *testing.T) {
	for range 20 {
		got := Draw(fastMin, fastMax)
		if got < fastMin || got > fastMax || got%time.Second != 0 {
			t.Fatalf("sorteio: %s", got)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var draws [][2]time.Duration
	pace := NewPace(func(lo, hi time.Duration) time.Duration {
		draws = append(draws, [2]time.Duration{lo, hi})
		return lo
	})
	plan := []Round{
		{Recent: recentFast, Sampled: true},
		{Recent: 0, Sampled: false},
		{Recent: recentFast - 1, Sampled: true},
		{Recent: 0, Sampled: true},
		{Recent: recentFast, Sampled: true},
	}

	hold := make(chan struct{})
	entered := make(chan struct{})
	var mu sync.Mutex
	running := 0
	maxRunning := 0
	runs := 0
	run := func(context.Context) (Round, error) {
		mu.Lock()
		running++
		if running > maxRunning {
			maxRunning = running
		}
		n := runs
		round := plan[n]
		runs++
		mu.Unlock()
		if n == 0 {
			close(entered)
			<-hold
		}
		mu.Lock()
		running--
		mu.Unlock()
		return round, nil
	}

	waits := make(chan time.Duration)
	releaseWait := make(chan struct{})
	sleep := func(ctx context.Context, d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case waits <- d:
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-releaseWait:
			return nil
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Loop(ctx, pace, sleep, run)
	}()

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("primeira rodada não começou")
	}
	select {
	case got := <-waits:
		t.Fatalf("espera durante a rodada: %s", got)
	case <-time.After(100 * time.Millisecond):
	}
	hold <- struct{}{}

	want := [][2]time.Duration{
		{fastMin, fastMax},
		{fastMin, fastMax},
		{slowMin, slowMax},
		{slowMin, slowMax},
		{fastMin, fastMax},
	}
	for i, band := range want {
		var got time.Duration
		select {
		case got = <-waits:
		case <-time.After(time.Second):
			t.Fatalf("espera %d ausente", i)
		}
		if got != band[0] || draws[i] != band {
			t.Fatalf("espera %d: %s desenho %v", i, got, draws[i])
		}
		mu.Lock()
		gotRuns := runs
		mu.Unlock()
		if gotRuns != i+1 {
			t.Fatalf("rodadas durante a espera %d: %d", i, gotRuns)
		}
		if i == len(want)-1 {
			break
		}
		releaseWait <- struct{}{}
	}

	mu.Lock()
	gotMax := maxRunning
	mu.Unlock()
	if gotMax != 1 {
		t.Fatalf("sobreposição: %d", gotMax)
	}
	cancel()
	<-done
}
