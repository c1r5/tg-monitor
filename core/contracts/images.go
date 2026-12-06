package contracts

import (
	"context"
	"io"

	"github.com/c1r5/tg-monitor/core/model"
)

// ImageStreamer writes one image attached to a message in the chat to w.
// It returns the image metadata read from the message.
type ImageStreamer interface {
	Stream(ctx context.Context, chat model.Chat, messageID int64, w io.Writer) (model.Image, error)
}

// ImageSource reads the metadata of an image before its bytes, so the caller
// can set the response headers ahead of the body.
type ImageSource interface {
	// Metadata reads (or serves from cache) the image metadata without downloading bytes.
	Metadata(ctx context.Context, chat model.Chat, messageID int64) (model.Image, error)
	// Open starts the download, returning the metadata read before the first byte.
	Open(ctx context.Context, chat model.Chat, messageID int64) (model.Image, io.ReadCloser, error)
}

// ImageRegistry maps an opaque id to the message that holds the image.
type ImageRegistry interface {
	// Save returns the id of the image, reusing the id already stored for the same message.
	Save(ctx context.Context, peerType string, peerID, messageID, now int64) (string, error)
	// Resolve returns the message behind the id. The bool is false when no row exists.
	Resolve(ctx context.Context, id string) (peerType string, peerID, messageID int64, found bool, err error)
}

// PeerFinder reads the chat row of a Telegram peer. The image server needs it
// because the registry stores only peer_type and peer_id, and a channel needs
// the access hash kept in chats to open the download.
type PeerFinder interface {
	FindPeer(ctx context.Context, peerType string, peerID int64) (model.Chat, bool, error)
}
