package telegram

import (
	"context"

	"github.com/c1r5/tg-monitor/core/model"
	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

// LiveFunc receives one channel or basic-group message from the open connection.
type LiveFunc func(ctx context.Context, peer model.Peer, msg model.HistoryMessage) error

// GapFunc recovers one channel after updateChannelTooLong or channelDifferenceTooLong.
type GapFunc func(ctx context.Context, channelID int64) error

// HandleLive sets the callback used for the next connection.
// A nil callback drops the message after the manager accepts it.
func (c *TelegramClient) HandleLive(fn LiveFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onLive = fn
}

// HandleGap sets the callback for a channel gap the manager cannot fill.
func (c *TelegramClient) HandleGap(fn GapFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onGap = fn
}

func (c *TelegramClient) gap() GapFunc {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.onGap
}

type liveHandler struct {
	client *TelegramClient
}

func (h liveHandler) Handle(ctx context.Context, u tg.UpdatesClass) error {
	updates, chats := liveBatch(u)
	fn := h.client.live()
	if fn == nil {
		return nil
	}
	for _, item := range updates {
		peer, msg, ok := liveMessage(item, chats)
		if !ok {
			continue
		}
		if err := fn(ctx, peer, msg); err != nil {
			return err
		}
	}
	return nil
}

func (c *TelegramClient) live() LiveFunc {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.onLive
}

func liveBatch(u tg.UpdatesClass) ([]tg.UpdateClass, []tg.ChatClass) {
	switch u := u.(type) {
	case *tg.Updates:
		return u.Updates, u.Chats
	case *tg.UpdatesCombined:
		return u.Updates, u.Chats
	default:
		return nil, nil
	}
}

func liveMessage(update tg.UpdateClass, chats []tg.ChatClass) (model.Peer, model.HistoryMessage, bool) {
	var class tg.MessageClass
	switch update := update.(type) {
	case *tg.UpdateNewMessage:
		class = update.Message
	case *tg.UpdateNewChannelMessage:
		class = update.Message
	default:
		return model.Peer{}, model.HistoryMessage{}, false
	}
	id, date, text, media, peer, ok := liveFields(class)
	if !ok || peer == nil {
		return model.Peer{}, model.HistoryMessage{}, false
	}
	mapped, ok := livePeer(peer, chats)
	if !ok {
		return model.Peer{}, model.HistoryMessage{}, false
	}
	return mapped, model.HistoryMessage{
		ID:            int64(id),
		Date:          int64(date),
		Text:          text,
		HasAttachment: media.attach,
		Image:         media.image,
	}, true
}

// liveMedia carries what the live path derives from the media field.
type liveMedia struct {
	attach bool
	image  *model.Image
}

func liveFields(class tg.MessageClass) (id, date int, text string, media liveMedia, peer tg.PeerClass, ok bool) {
	switch m := class.(type) {
	case *tg.Message:
		return m.ID, m.Date, m.Message, liveMedia{attach: m.Media != nil, image: messageImage(m.Media)}, m.PeerID, true
	case *tg.MessageService:
		return m.ID, m.Date, "", liveMedia{}, m.PeerID, true
	default:
		return 0, 0, "", liveMedia{}, nil, false
	}
}

func livePeer(peer tg.PeerClass, chats []tg.ChatClass) (model.Peer, bool) {
	switch peer := peer.(type) {
	case *tg.PeerChannel:
		out := model.Peer{ID: peer.ChannelID, Type: model.PeerChannel}
		for _, chat := range chats {
			ch, ok := chat.(*tg.Channel)
			if !ok || ch.ID != peer.ChannelID {
				continue
			}
			out.Title = ch.Title
			out.AccessHash, _ = ch.GetAccessHash()
			out.Username, _ = ch.GetUsername()
		}
		return out, true
	case *tg.PeerChat:
		out := model.Peer{ID: peer.ChatID, Type: model.PeerChat}
		for _, chat := range chats {
			ch, ok := chat.(*tg.Chat)
			if ok && ch.ID == peer.ChatID {
				out.Title = ch.Title
			}
		}
		return out, true
	default:
		return model.Peer{}, false
	}
}

var _ gotd.UpdateHandler = liveHandler{}
