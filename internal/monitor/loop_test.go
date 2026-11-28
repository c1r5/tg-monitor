package monitor

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestLoop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ticks := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan int, 4)
	var mu sync.Mutex
	running := 0
	maxRunning := 0
	count := 0
	run := func(context.Context) error {
		mu.Lock()
		running++
		if running > maxRunning {
			maxRunning = running
		}
		count++
		n := count
		mu.Unlock()
		if n == 1 {
			<-release
		}
		mu.Lock()
		running--
		mu.Unlock()
		finished <- n
		return nil
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Loop(ctx, ticks, run)
	}()

	held := make(chan struct{})
	go func() {
		ticks <- struct{}{}
		close(held)
	}()
	select {
	case <-held:
		t.Fatal("tick entrou durante a rodada")
	case <-time.After(100 * time.Millisecond):
	}
	release <- struct{}{}
	if got := <-finished; got != 1 {
		t.Fatalf("primeira rodada: %d", got)
	}
	select {
	case <-held:
	case <-time.After(time.Second):
		t.Fatal("tick não entrou depois da rodada")
	}
	if got := <-finished; got != 2 {
		t.Fatalf("segunda rodada: %d", got)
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
