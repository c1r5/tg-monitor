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
