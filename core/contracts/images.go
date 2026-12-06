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
