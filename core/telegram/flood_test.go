package telegram

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func TestFloodWaitRetries(t *testing.T) {
	flood := tgerr.New(420, tgerr.ErrFloodWait)
	flood.Argument = 24
	other := errors.New("rpc")

	t.Run("retries after the server wait", func(t *testing.T) {
		next := &scriptInvoker{errs: []error{flood, nil}}
		var waited []time.Duration
		err := (floodWait{sleep: func(_ context.Context, d time.Duration) error {
			waited = append(waited, d)
			return nil
		}}).Handle(next)(context.Background(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if next.n != 2 {
			t.Fatalf("chamadas: %d", next.n)
		}
		if len(waited) != 1 || waited[0] != 25*time.Second {
			t.Fatalf("esperas: %v", waited)
		}
	})

	t.Run("returns a non-flood error", func(t *testing.T) {
		next := &scriptInvoker{errs: []error{other}}
		err := (floodWait{sleep: func(context.Context, time.Duration) error {
			t.Fatal("esperou")
			return nil
		}}).Handle(next)(context.Background(), nil, nil)
		if !errors.Is(err, other) {
			t.Fatalf("erro: %v", err)
		}
		if next.n != 1 {
			t.Fatalf("chamadas: %d", next.n)
		}
	})

	t.Run("stops after the retry budget", func(t *testing.T) {
		next := &scriptInvoker{}
		for range floodTries {
			next.errs = append(next.errs, flood)
		}
		waits := 0
		err := (floodWait{sleep: func(context.Context, time.Duration) error {
			waits++
			return nil
		}}).Handle(next)(context.Background(), nil, nil)
		if _, ok := tgerr.AsFloodWait(err); !ok {
			t.Fatalf("erro: %v", err)
		}
		if next.n != floodTries || waits != floodTries-1 {
			t.Fatalf("chamadas %d esperas %d", next.n, waits)
		}
	})
}

type scriptInvoker struct {
	errs []error
	n    int
}

func (s *scriptInvoker) Invoke(context.Context, bin.Encoder, bin.Decoder) error {
	s.n++
	if len(s.errs) == 0 {
		return nil
	}
	err := s.errs[0]
	s.errs = s.errs[1:]
	return err
}

var _ tg.Invoker = (*scriptInvoker)(nil)
