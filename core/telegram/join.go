package telegram

import (
	"context"
	"fmt"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

var _ contracts.Joiner = (*TelegramClient)(nil)

// Join enters the chat named by link and returns its peer and description.
func (c *TelegramClient) Join(ctx context.Context, link model.Link) (model.Peer, string, error) {
	var peer model.Peer
	var about string
	err := c.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		var err error
		if link.Hash != "" {
			peer, err = importInvite(ctx, api, link.Hash)
		} else {
			peer, err = joinUsername(ctx, api, link.Username)
		}
		if err != nil {
			return err
		}
		about = chatAbout(ctx, api, peer)
		return nil
	})
	return peer, about, err
}

func joinUsername(ctx context.Context, api *tg.Client, username string) (model.Peer, error) {
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
	if err != nil {
		return model.Peer{}, err
	}
	switch p := res.Peer.(type) {
	case *tg.PeerChannel:
		var ch *tg.Channel
		for _, chat := range res.Chats {
			item, ok := chat.(*tg.Channel)
			if ok && item.ID == p.ChannelID {
				ch = item
				break
			}
		}
		if ch == nil {
			return model.Peer{}, fmt.Errorf("canal ausente")
		}
		_, err = api.ChannelsJoinChannel(ctx, &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash})
		if err != nil && !tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
			return model.Peer{}, err
		}
		peer, ok := peerFromChat(ch)
		if !ok {
			return model.Peer{}, fmt.Errorf("canal ausente")
		}
		return peer, nil
	case *tg.PeerChat:
		for _, chat := range res.Chats {
			item, ok := chat.(*tg.Chat)
			if ok && item.ID == p.ChatID {
				peer, ok := peerFromChat(item)
				if !ok {
					return model.Peer{}, fmt.Errorf("chat ausente")
				}
				return peer, nil
			}
		}
		return model.Peer{}, fmt.Errorf("chat ausente")
	default:
		return model.Peer{}, fmt.Errorf("não é grupo")
	}
}

func importInvite(ctx context.Context, api *tg.Client, hash string) (model.Peer, error) {
	upd, err := api.MessagesImportChatInvite(ctx, hash)
	if err != nil {
		if !tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
			return model.Peer{}, err
		}
		inv, err := api.MessagesCheckChatInvite(ctx, hash)
		if err != nil {
			return model.Peer{}, err
		}
		already, ok := inv.(*tg.ChatInviteAlready)
		if !ok || already.Chat == nil {
			return model.Peer{}, fmt.Errorf("convite sem chat")
		}
		peer, ok := peerFromChat(already.Chat)
		if !ok {
			return model.Peer{}, fmt.Errorf("convite sem chat")
		}
		return peer, nil
	}
	for _, chat := range updateChats(upd) {
		peer, ok := peerFromChat(chat)
		if ok {
			return peer, nil
		}
	}
	return model.Peer{}, fmt.Errorf("convite sem chat")
}

func updateChats(upd tg.UpdatesClass) []tg.ChatClass {
	switch x := upd.(type) {
	case *tg.Updates:
		return x.Chats
	case *tg.UpdatesCombined:
		return x.Chats
	default:
		return nil
	}
}

func chatAbout(ctx context.Context, api *tg.Client, peer model.Peer) string {
	switch peer.Type {
	case model.PeerChannel:
		full, err := api.ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: peer.ID, AccessHash: peer.AccessHash})
		if err != nil {
			return ""
		}
		if info, ok := full.FullChat.(*tg.ChannelFull); ok {
			return info.About
		}
	case model.PeerChat:
		full, err := api.MessagesGetFullChat(ctx, peer.ID)
		if err != nil {
			return ""
		}
		if info, ok := full.FullChat.(*tg.ChatFull); ok {
			return info.About
		}
	}
	return ""
}
