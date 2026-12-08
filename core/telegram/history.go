package telegram

import (
	"context"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
)

const historyPage = 100

var _ contracts.HistorySource = (*TelegramClient)(nil)

// After reads messages newer than afterID, oldest first.
// baseline asks only for the current top message and returns no body.
func (c *TelegramClient) After(ctx context.Context, chat model.Chat, afterID int64, baseline bool) (model.History, error) {
	var out model.History
	err := c.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		peer := inputPeer(chat)
		if baseline {
			res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, Limit: 1})
			if err != nil {
				return err
			}
			if msg, ok := firstHistory(historyClasses(res)); ok {
				out.NewestID = msg.ID
				out.NewestAt = msg.Date
			}
			return nil
		}
		var newer []model.HistoryMessage
		var offset int
		for page := 0; page < dialogPages; page++ {
			res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
				Peer:     peer,
				OffsetID: offset,
				Limit:    historyPage,
			})
			if err != nil {
				return err
			}
			classes := historyClasses(res)
			if len(classes) == 0 {
				break
			}
			stop := false
			var oldest int
			for _, item := range classes {
				msg, ok := firstHistory([]tg.MessageClass{item})
				if !ok {
					continue
				}
				oldest = int(msg.ID)
				if msg.ID <= afterID {
					stop = true
					break
				}
				if out.NewestID == 0 {
					out.NewestID = msg.ID
					out.NewestAt = msg.Date
				}
				newer = append(newer, msg)
			}
			if stop || len(classes) < historyPage || oldest == 0 || oldest == offset {
				break
			}
			offset = oldest
		}
		for i, j := 0, len(newer)-1; i < j; i, j = i+1, j-1 {
			newer[i], newer[j] = newer[j], newer[i]
		}
		out.Messages = newer
		return nil
	})
	return out, err
}

func inputPeer(chat model.Chat) tg.InputPeerClass {
	if chat.PeerID == nil {
		return &tg.InputPeerEmpty{}
	}
	switch chat.PeerType {
	case model.PeerChannel:
		return &tg.InputPeerChannel{ChannelID: *chat.PeerID, AccessHash: chat.AccessHash}
	case model.PeerChat:
		return &tg.InputPeerChat{ChatID: *chat.PeerID}
	default:
		return &tg.InputPeerEmpty{}
	}
}

func historyClasses(res tg.MessagesMessagesClass) []tg.MessageClass {
	switch m := res.(type) {
	case *tg.MessagesMessages:
		return m.Messages
	case *tg.MessagesMessagesSlice:
		return m.Messages
	case *tg.MessagesChannelMessages:
		return m.Messages
	default:
		return nil
	}
}

func firstHistory(items []tg.MessageClass) (model.HistoryMessage, bool) {
	for _, item := range items {
		switch m := item.(type) {
		case *tg.Message:
			return model.HistoryMessage{
				ID:            int64(m.ID),
				Date:          int64(m.Date),
				Text:          m.Message,
				HasAttachment: m.Media != nil,
				Image:         messageImage(m.Media),
			}, true
		case *tg.MessageService:
			return model.HistoryMessage{ID: int64(m.ID), Date: int64(m.Date)}, true
		}
	}
	return model.HistoryMessage{}, false
}
