package telegram

import (
	"context"
	"fmt"
	"io"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

var _ contracts.ImageStreamer = (*TelegramClient)(nil)

// Stream rereads the message and writes its image to w.
// It reads the media before touching w, so a message without an image leaves w empty.
func (c *TelegramClient) Stream(ctx context.Context, chat model.Chat, messageID int64, w io.Writer) (model.Image, error) {
	var out model.Image
	err := c.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		media, err := readMedia(ctx, api, chat, messageID)
		if err != nil {
			return err
		}
		src, ok := messageImageSource(media)
		if !ok {
			return ErrNoImage
		}
		location := fileLocation(src)
		if _, err := downloader.NewDownloader().Download(api, location).Stream(ctx, w); err != nil {
			return fileError(err)
		}
		out = *src.image
		return nil
	})
	if err != nil {
		return model.Image{}, err
	}
	return out, nil
}

// readMedia returns the media of one message. Channel messages need
// channels.getMessages; basic chats use messages.getMessages.
func readMedia(ctx context.Context, api *tg.Client, chat model.Chat, messageID int64) (tg.MessageMediaClass, error) {
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: int(messageID)}}

	var res tg.MessagesMessagesClass
	var err error
	if chat.PeerType == model.PeerChannel {
		res, err = api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{Channel: inputChannel(chat), ID: ids})
	} else {
		res, err = api.MessagesGetMessages(ctx, ids)
	}
	if err != nil {
		if tgerr.Is(err, tg.ErrMessageIDInvalid) {
			return nil, fmt.Errorf("%w: %s", ErrMessageGone, err)
		}
		return nil, fmt.Errorf("reler mensagem %d: %w", messageID, err)
	}

	for _, class := range historyClasses(res) {
		switch msg := class.(type) {
		case *tg.Message:
			if int64(msg.ID) == messageID {
				return msg.Media, nil
			}
		case *tg.MessageService:
			if int64(msg.ID) == messageID {
				return nil, nil
			}
		case *tg.MessageEmpty:
			if int64(msg.ID) == messageID {
				return nil, ErrMessageGone
			}
		}
	}
	return nil, ErrMessageGone
}

func inputChannel(chat model.Chat) tg.InputChannelClass {
	peer, ok := inputPeer(chat).(*tg.InputPeerChannel)
	if !ok {
		return &tg.InputChannelEmpty{}
	}
	return &tg.InputChannel{ChannelID: peer.ChannelID, AccessHash: peer.AccessHash}
}

func fileLocation(src imageSource) tg.InputFileLocationClass {
	if src.document != nil {
		return &tg.InputDocumentFileLocation{
			ID:            src.document.ID,
			AccessHash:    src.document.AccessHash,
			FileReference: src.document.FileReference,
			ThumbSize:     "",
		}
	}
	return &tg.InputPhotoFileLocation{
		ID:            src.photo.ID,
		AccessHash:    src.photo.AccessHash,
		FileReference: src.photo.FileReference,
		ThumbSize:     src.thumb,
	}
}

// fileError keeps the RPC error readable for the caller. A file reference that
// expired or became invalid arrives wrapped here and is retried by step 03.
func fileError(err error) error {
	switch {
	case tgerr.Is(err, tg.ErrFileReferenceExpired, tg.ErrFileReferenceInvalid):
		return fmt.Errorf("referência do arquivo inválida: %w", err)
	case tgerr.Is(err, tg.ErrMediaEmpty):
		return fmt.Errorf("%w: %s", ErrNoImage, err)
	default:
		return fmt.Errorf("baixar arquivo: %w", err)
	}
}
