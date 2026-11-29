package telegram

import (
	"context"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func TestRunReusesTheOpenClient(t *testing.T) {
	c := NewTelegramClient(nil)
	sentinel := tg.NewClient(reuseInvoker{})
	c.setCurrent(sentinel)

	var seen int
	err := c.Run(context.Background(), func(ctx context.Context) error {
		for range 2 {
			if err := c.withAPI(ctx, func(_ context.Context, api *tg.Client) error {
				if api != sentinel {
					t.Fatal("abriu outro cliente")
				}
				seen++
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != 2 {
		t.Fatalf("chamadas: %d", seen)
	}
}

type reuseInvoker struct{}

func (reuseInvoker) Invoke(context.Context, bin.Encoder, bin.Decoder) error { return nil }
