package contracts

import (
	"context"

	"github.com/c1r5/tg-monitor/core/model"
)

// ChatStore is the chats table.
type ChatStore interface {
	Migrate(ctx context.Context) error
	InsertPending(ctx context.Context, link string, now int64) (model.Chat, error)
	Get(ctx context.Context, id int64) (model.Chat, error)
	List(ctx context.Context) ([]model.Chat, error)
	UpsertMember(ctx context.Context, peer model.Peer, now int64) (model.Chat, error)
	MarkMissingLeft(ctx context.Context, seen []model.Peer, now int64) error
}
