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
	FindPeer(ctx context.Context, peerType string, peerID int64) (model.Chat, bool, error)
	List(ctx context.Context) ([]model.Chat, error)
	UpsertMember(ctx context.Context, peer model.Peer, now int64) (model.Chat, error)
	MarkMissingLeft(ctx context.Context, seen []model.Peer, now int64) error
	ListPending(ctx context.Context) ([]model.Chat, error)
	SaveJoined(ctx context.Context, id int64, peer model.Peer, description string, now int64) error
	MarkFailed(ctx context.Context, id int64, reason string, now int64) error
	ListActive(ctx context.Context) ([]model.Chat, error)
	SaveWatermark(ctx context.Context, id, messageID, messageAt, checkedAt int64, lastError string) error
}
