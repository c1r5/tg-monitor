package telegram

import (
	"context"
	"strconv"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
)

const (
	dialogPage  = 100
	dialogPages = 50
)

var _ contracts.DialogSource = (*TelegramClient)(nil)

// Dialogs lists channels, supergroups, and basic groups in the main and archived folders.
// Users and bots are omitted.
func (c *TelegramClient) Dialogs(ctx context.Context) ([]model.Peer, error) {
	var peers []model.Peer
	err := c.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		seen := map[string]struct{}{}
		for _, folder := range []int{0, 1} {
			list, err := dialogPeers(ctx, api, folder)
			if err != nil {
				return err
			}
			for _, peer := range list {
				key := peer.Type + ":" + strconv.FormatInt(peer.ID, 10)
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				peers = append(peers, peer)
			}
		}
		return nil
	})
	return peers, err
}

func dialogPeers(ctx context.Context, api *tg.Client, folder int) ([]model.Peer, error) {
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	var offsetID, offsetDate int
	var out []model.Peer
	for page := 0; page < dialogPages; page++ {
		req := &tg.MessagesGetDialogsRequest{
			OffsetDate: offsetDate,
			OffsetID:   offsetID,
			OffsetPeer: offsetPeer,
			Limit:      dialogPage,
		}
		if folder != 0 {
			req.SetFolderID(folder)
		}
		res, err := api.MessagesGetDialogs(ctx, req)
		if err != nil {
			return nil, err
		}
		mod, ok := res.AsModified()
		if !ok {
			return out, nil
		}
		for _, chat := range mod.GetChats() {
			peer, ok := peerFromChat(chat)
			if ok {
				out = append(out, peer)
			}
		}
		list := mod.GetDialogs()
		_, sliced := res.(*tg.MessagesDialogsSlice)
		if !sliced || len(list) == 0 || len(list) < dialogPage {
			return out, nil
		}
		next, at, ok := nextDialogOffset(list[len(list)-1], mod.GetMessages(), mod.GetChats(), mod.GetUsers())
		if !ok {
			return out, nil
		}
		offsetPeer = next
		offsetID = at.id
		offsetDate = at.date
	}
	return out, nil
}

func peerFromChat(chat tg.ChatClass) (model.Peer, bool) {
	switch ch := chat.(type) {
	case *tg.Channel:
		if ch.Left {
			return model.Peer{}, false
		}
		username, _ := ch.GetUsername()
		return model.Peer{
			ID:         ch.ID,
			Type:       model.PeerChannel,
			AccessHash: ch.AccessHash,
			Title:      ch.Title,
			Username:   username,
		}, true
	case *tg.Chat:
		if ch.Left || ch.Deactivated {
			return model.Peer{}, false
		}
		return model.Peer{ID: ch.ID, Type: model.PeerChat, Title: ch.Title}, true
	default:
		return model.Peer{}, false
	}
}

type dialogOffset struct {
	id   int
	date int
}

func nextDialogOffset(dialog tg.DialogClass, messages []tg.MessageClass, chats []tg.ChatClass, users []tg.UserClass) (tg.InputPeerClass, dialogOffset, bool) {
	d, ok := dialog.(*tg.Dialog)
	if !ok || d.Peer == nil {
		return nil, dialogOffset{}, false
	}
	peer, ok := inputFromDialogPeer(d.Peer, chats, users)
	if !ok {
		return nil, dialogOffset{}, false
	}
	when := 0
	for _, item := range messages {
		msg, ok := item.(*tg.Message)
		if ok && msg.ID == d.TopMessage {
			when = msg.Date
			break
		}
	}
	return peer, dialogOffset{id: d.TopMessage, date: when}, true
}

func inputFromDialogPeer(peer tg.PeerClass, chats []tg.ChatClass, users []tg.UserClass) (tg.InputPeerClass, bool) {
	switch p := peer.(type) {
	case *tg.PeerChannel:
		for _, chat := range chats {
			ch, ok := chat.(*tg.Channel)
			if ok && ch.ID == p.ChannelID {
				return &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, true
			}
		}
		return nil, false
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}, true
	case *tg.PeerUser:
		for _, item := range users {
			user, ok := item.(*tg.User)
			if ok && user.ID == p.UserID {
				return &tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash}, true
			}
		}
		return nil, false
	default:
		return nil, false
	}
}
