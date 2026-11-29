package monitor

import (
	"context"
	"errors"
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
	fresh := NewPace(func(lo, hi time.Duration) time.Duration { return lo })
	if got := fresh.Next(Round{}, errors.New("rede")); got != fastMin+stepMin {
		t.Fatalf("primeira espera de erro: %s", got)
	}
	capped := NewPace(func(lo, hi time.Duration) time.Duration { return hi })
	capped.wait = capWait - 15*time.Second
	if got := capped.Next(Round{}, errors.New("rede")); got != capWait {
		t.Fatalf("teto: %s", got)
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
		{},
		{},
		{},
		{Recent: recentFast, Sampled: true},
	}
	roundErr := errors.New("rede")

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
		if n >= 5 && n <= 7 {
			return round, roundErr
		}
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

	want := []struct {
		wait time.Duration
		draw [2]time.Duration
		has  bool
	}{
		{fastMin, [2]time.Duration{fastMin, fastMax}, true},
		{fastMin, [2]time.Duration{fastMin, fastMax}, true},
		{slowMin, [2]time.Duration{slowMin, slowMax}, true},
		{slowMin, [2]time.Duration{slowMin, slowMax}, true},
		{fastMin, [2]time.Duration{fastMin, fastMax}, true},
		{fastMin + stepMin, [2]time.Duration{stepMin, stepMax}, true},
		{fastMin + 2*stepMin, [2]time.Duration{stepMin, stepMax}, true},
		{pauseFor, [2]time.Duration{}, false},
		{fastMin, [2]time.Duration{fastMin, fastMax}, true},
	}
	drawAt := 0
	for i, band := range want {
		var got time.Duration
		select {
		case got = <-waits:
		case <-time.After(time.Second):
			t.Fatalf("espera %d ausente", i)
		}
		if band.has {
			if draws[drawAt] != band.draw {
				t.Fatalf("espera %d: desenho %v", i, draws[drawAt])
			}
			drawAt++
		}
		if got != band.wait {
			t.Fatalf("espera %d: %s", i, got)
		}
		if got > capWait && got != pauseFor {
			t.Fatalf("espera %d passou do teto: %s", i, got)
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
