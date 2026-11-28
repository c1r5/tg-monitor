package contracts

import (
	"context"

	"github.com/c1r5/tg-monitor/core/model"
)

// DialogSource lists channels and basic groups the session is in.
type DialogSource interface {
	Dialogs(ctx context.Context) ([]model.Peer, error)
}
