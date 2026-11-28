package contracts

import (
	"context"

	"github.com/c1r5/tg-monitor/core/model"
)

// HistorySource reads messages of one chat.
// baseline true asks only for the current top id and returns no messages.
type HistorySource interface {
	After(ctx context.Context, chat model.Chat, afterID int64, baseline bool) (model.History, error)
}

// Publisher sends one message to the broker.
type Publisher interface {
	Publish(ctx context.Context, msg model.Published) error
}
