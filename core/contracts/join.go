package contracts

import (
	"context"

	"github.com/c1r5/tg-monitor/core/model"
)

// Joiner enters a chat from a parsed link and returns the peer plus its description.
type Joiner interface {
	Join(ctx context.Context, link model.Link) (model.Peer, string, error)
}
