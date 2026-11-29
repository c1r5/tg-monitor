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
		got := Draw(stepMin, stepMax)
		if got < stepMin || got > stepMax || got%time.Second != 0 {
			t.Fatalf("sorteio: %s", got)
		}
	}
	fresh := NewPace(func(lo, hi time.Duration) time.Duration { return lo })
	if got := fresh.Next(errors.New("rede")); got != capWait {
		t.Fatalf("primeira espera de erro: %s", got)
	}
	capped := NewPace(func(lo, hi time.Duration) time.Duration { return hi })
	capped.wait = capWait - 15*time.Second
	if got := capped.Next(errors.New("rede")); got != capWait {
		t.Fatalf("teto: %s", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var draws [][2]time.Duration
	pace := NewPace(func(lo, hi time.Duration) time.Duration {
		draws = append(draws, [2]time.Duration{lo, hi})
		return lo
	})
	roundErr := errors.New("rede")

	hold := make(chan struct{})
	entered := make(chan struct{})
	var mu sync.Mutex
	running := 0
	maxRunning := 0
	runs := 0
	run := func(context.Context) error {
		mu.Lock()
		running++
		if running > maxRunning {
			maxRunning = running
		}
		n := runs
		runs++
		mu.Unlock()
		if n == 0 {
			close(entered)
			<-hold
		}
		mu.Lock()
		running--
		mu.Unlock()
		if n >= 2 && n <= 4 {
			return roundErr
		}
		return nil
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
		t.Fatal("primeira sincronização não começou")
	}
	select {
	case got := <-waits:
		t.Fatalf("espera durante a sincronização: %s", got)
	case <-time.After(100 * time.Millisecond):
	}
	hold <- struct{}{}

	want := []struct {
		wait time.Duration
		draw bool
	}{
		{memberEvery, false},
		{memberEvery, false},
		{capWait, true},
		{capWait, true},
		{pauseFor, false},
		{memberEvery, false},
	}
	for i, band := range want {
		var got time.Duration
		select {
		case got = <-waits:
		case <-time.After(time.Second):
			t.Fatalf("espera %d ausente", i)
		}
		if band.draw {
			if len(draws) == 0 || draws[0] != [2]time.Duration{stepMin, stepMax} {
				t.Fatalf("espera %d: desenho %v", i, draws)
			}
			draws = draws[1:]
		}
		if got != band.wait {
			t.Fatalf("espera %d: %s", i, got)
		}
		mu.Lock()
		gotRuns := runs
		mu.Unlock()
		if gotRuns != i+1 {
			t.Fatalf("sincronizações durante a espera %d: %d", i, gotRuns)
		}
		if i == len(want)-1 {
			break
		}
		releaseWait <- struct{}{}
	}
	if len(draws) != 0 {
		t.Fatalf("sorteios restantes: %v", draws)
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
