package contracts

import (
	"context"

	"github.com/c1r5/tg-monitor/core/model"
)

// SessionReader reads the account of the active Telegram session.
type SessionReader interface {
	Account(ctx context.Context) (model.Account, error)
}
