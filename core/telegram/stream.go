package telegram

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

var (
	_ contracts.ImageStreamer = (*TelegramClient)(nil)
	_ contracts.ImageSource   = (*TelegramClient)(nil)
)

// Stream rereads the message and writes its image to w.
// It reads the media before touching w, so a message without an image leaves w empty.
func (c *TelegramClient) Stream(ctx context.Context, chat model.Chat, messageID int64, w io.Writer) (model.Image, error) {
	var out model.Image
	err := c.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		cache := c.mediaCache()
		src, err := c.resolveImage(ctx, api, cache, chat, messageID)
		if err != nil {
			return err
		}
		src, err = c.download(ctx, api, cache, chat, messageID, src, w, false)
		if err != nil {
			return err
		}
		out = *src.image
		return nil
	})
	if err != nil {
		return model.Image{}, err
	}
	return out, nil
}

// Metadata reads the image metadata without downloading the body.
func (c *TelegramClient) Metadata(ctx context.Context, chat model.Chat, messageID int64) (model.Image, error) {
	var out model.Image
	err := c.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		src, err := c.resolveImage(ctx, api, c.mediaCache(), chat, messageID)
		if err != nil {
			return err
		}
		out = *src.image
		return nil
	})
	if err != nil {
		return model.Image{}, err
	}
	return out, nil
}

// Open starts the download and returns the metadata read before the first byte.
// Close cancels the download and waits for its goroutine to stop.
func (c *TelegramClient) Open(ctx context.Context, chat model.Chat, messageID int64) (model.Image, io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	pr, pw := io.Pipe()
	body := &imageBody{reader: pr, cancel: cancel, done: make(chan struct{})}
	ready := make(chan openResult, 1)

	go func() {
		defer close(body.done)
		defer func() { _ = pw.Close() }()

		announced := false
		err := c.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
			cache := c.mediaCache()
			src, err := c.resolveImage(ctx, api, cache, chat, messageID)
			if err != nil {
				return err
			}
			ready <- openResult{image: *src.image}
			announced = true
			_, err = c.download(ctx, api, cache, chat, messageID, src, pw, true)
			return err
		})
		if err == nil {
			return
		}
		if !announced {
			ready <- openResult{err: err}
			return
		}
		_ = pw.CloseWithError(err)
	}()

	select {
	case <-ctx.Done():
		cancel()
		_ = pr.Close()
		<-body.done
		return model.Image{}, nil, ctx.Err()
	case res := <-ready:
		if res.err != nil {
			cancel()
			_ = pr.Close()
			<-body.done
			return model.Image{}, nil, res.err
		}
		return res.image, body, nil
	}
}

type openResult struct {
	image model.Image
	err   error
}

type imageBody struct {
	reader *io.PipeReader
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func (b *imageBody) Read(p []byte) (int, error) {
	return b.reader.Read(p)
}

func (b *imageBody) Close() error {
	b.once.Do(func() {
		b.cancel()
		_ = b.reader.Close()
		<-b.done
	})
	return nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// resolveImage serves the cached source or rereads the message once.
func (c *TelegramClient) resolveImage(ctx context.Context, api *tg.Client, cache *mediaCache, chat model.Chat, messageID int64) (imageSource, error) {
	return cache.load(ctx, mediaKey(chat, messageID), func(ctx context.Context) (imageSource, error) {
		media, err := readMedia(ctx, api, chat, messageID)
		if err != nil {
			return imageSource{}, err
		}
		src, ok := messageImageSource(media)
		if !ok {
			return imageSource{}, ErrNoImage
		}
		return src, nil
	})
}

// download writes the body to w. A dead file reference drops the cached entry
// and is retried once with a fresh read. Stream writes straight to the caller
// writer, so a retry only happens while w received no byte; after a partial
// write the error reaches the caller, which discards the body.
// verifySize rejects a body whose length differs from the metadata announced.
func (c *TelegramClient) download(ctx context.Context, api *tg.Client, cache *mediaCache, chat model.Chat, messageID int64, src imageSource, w io.Writer, verifySize bool) (imageSource, error) {
	written, err := downloadAttempt(ctx, api, src, w)
	if err == nil {
		return src, sizeError(src, written, verifySize)
	}
	if !isFileReference(err) {
		return src, err
	}

	cache.remove(mediaKey(chat, messageID))
	if written > 0 {
		return src, err
	}

	next, err := c.resolveImage(ctx, api, cache, chat, messageID)
	if err != nil {
		return src, err
	}
	written, err = downloadAttempt(ctx, api, next, w)
	if err != nil {
		return next, err
	}
	return next, sizeError(next, written, verifySize)
}

func downloadAttempt(ctx context.Context, api *tg.Client, src imageSource, w io.Writer) (int64, error) {
	counter := &countingWriter{w: w}
	err := downloadFile(ctx, api, src, counter)
	return counter.n, err
}

func sizeError(src imageSource, written int64, verify bool) error {
	if !verify || src.image.Size == 0 || written == src.image.Size {
		return nil
	}
	return fmt.Errorf("imagem com %d bytes, esperado %d", written, src.image.Size)
}

func downloadFile(ctx context.Context, api *tg.Client, src imageSource, w io.Writer) error {
	if _, err := downloader.NewDownloader().Download(api, fileLocation(src)).Stream(ctx, w); err != nil {
		return fileError(err)
	}
	return nil
}

func isFileReference(err error) bool {
	return tgerr.Is(err, tg.ErrFileReferenceExpired, tg.ErrFileReferenceInvalid)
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
// expired or became invalid arrives wrapped here and is retried once.
func fileError(err error) error {
	switch {
	case isFileReference(err):
		return fmt.Errorf("referência do arquivo inválida: %w", err)
	case tgerr.Is(err, tg.ErrMediaEmpty):
		return fmt.Errorf("%w: %s", ErrNoImage, err)
	default:
		return fmt.Errorf("baixar arquivo: %w", err)
	}
}
