package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// streamRPC answers the two RPCs the stream path issues. Responses go through
// the real encoder so the client decodes them like it does over the wire.
// media answers per message id and takes precedence over reply. fileErrs fails
// one download attempt by index, which lets a test expire the file reference
// once. A chunk is served per successful download. beforeReply blocks a read
// while it runs, so a test can hold one read open.
type streamRPC struct {
	mu          sync.Mutex
	reply       tg.MessagesMessagesClass
	media       map[int]tg.MessageMediaClass
	replyErr    error
	beforeReply func()
	chunks      [][]byte
	fileErr     error
	fileErrs    []error
	calls       int
	messageIDs  []int
	channelIDs  []int64
	fileCalls   []*tg.UploadGetFileRequest
	served      int
}

func (s *streamRPC) Invoke(_ context.Context, input bin.Encoder, output bin.Decoder) error {
	if s.beforeReply != nil {
		s.beforeReply()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	switch req := input.(type) {
	case *tg.MessagesGetMessagesRequest:
		if len(req.ID) != 1 {
			return fmt.Errorf("ids da mensagem: %v", req.ID)
		}
		msg, ok := req.ID[0].(*tg.InputMessageID)
		if !ok {
			return fmt.Errorf("id da mensagem: %T", req.ID[0])
		}
		s.messageIDs = append(s.messageIDs, msg.ID)
		return s.replyTo(output, msg.ID)
	case *tg.ChannelsGetMessagesRequest:
		if len(req.ID) != 1 {
			return fmt.Errorf("ids da mensagem: %v", req.ID)
		}
		msg, ok := req.ID[0].(*tg.InputMessageID)
		if !ok {
			return fmt.Errorf("id da mensagem: %T", req.ID[0])
		}
		channel, ok := req.Channel.(*tg.InputChannel)
		if !ok {
			return fmt.Errorf("canal: %T", req.Channel)
		}
		s.messageIDs = append(s.messageIDs, msg.ID)
		s.channelIDs = append(s.channelIDs, channel.ChannelID)
		return s.replyTo(output, msg.ID)
	case *tg.UploadGetFileRequest:
		idx := len(s.fileCalls)
		s.fileCalls = append(s.fileCalls, req)
		if idx < len(s.fileErrs) && s.fileErrs[idx] != nil {
			return s.fileErrs[idx]
		}
		if s.fileErr != nil {
			return s.fileErr
		}
		file := &tg.UploadFile{Type: &tg.StorageFileUnknown{}}
		if s.served < len(s.chunks) {
			file.Bytes = s.chunks[s.served]
		}
		s.served++
		return respond(output, file)
	default:
		return fmt.Errorf("chamada inesperada: %T", input)
	}
}

func (s *streamRPC) replyTo(output bin.Decoder, id int) error {
	if s.replyErr != nil {
		return s.replyErr
	}
	if media, ok := s.media[id]; ok {
		msg := &tg.Message{ID: id, PeerID: &tg.PeerChannel{ChannelID: 7}, Media: media}
		return respond(output, &tg.MessagesChannelMessages{Messages: []tg.MessageClass{msg}})
	}
	return respond(output, s.reply)
}

func respond(output bin.Decoder, value bin.Encoder) error {
	var buf bin.Buffer
	if err := value.Encode(&buf); err != nil {
		return err
	}
	return output.Decode(&buf)
}

func TestStream(t *testing.T) {
	channelChat := model.Chat{PeerType: model.PeerChannel, PeerID: peerID(7), AccessHash: 70}
	basicChat := model.Chat{PeerType: model.PeerChat, PeerID: peerID(3)}

	photo := &tg.Message{
		ID: 100, Date: 10, PeerID: &tg.PeerChannel{ChannelID: 7},
		Media: &tg.MessageMediaPhoto{Photo: &tg.Photo{
			ID: 55, AccessHash: 555, FileReference: []byte{1, 2, 3},
			Sizes: []tg.PhotoSizeClass{
				&tg.PhotoSize{Type: "m", W: 320, H: 240, Size: 1200},
				&tg.PhotoSize{Type: "y", W: 1280, H: 853, Size: 4800},
			},
		}},
	}
	photoBytes := []byte("bytes-da-foto")

	rpc := &streamRPC{
		reply:  &tg.MessagesChannelMessages{Messages: []tg.MessageClass{photo}},
		chunks: [][]byte{photoBytes},
	}
	var buf bytes.Buffer
	image, err := newStreamClient(rpc).Stream(context.Background(), channelChat, 100, &buf)
	if err != nil {
		t.Fatalf("foto: %v", err)
	}
	wantPhoto := model.Image{MimeType: "image/jpeg", Width: 1280, Height: 853, Size: 4800}
	if image != wantPhoto {
		t.Fatalf("foto: imagem %+v, queria %+v", image, wantPhoto)
	}
	if !bytes.Equal(buf.Bytes(), photoBytes) {
		t.Fatalf("foto: bytes %q, queria %q", buf.Bytes(), photoBytes)
	}
	// One reread plus one download, both on the injected client, is the whole session path.
	if len(rpc.messageIDs) != 1 || rpc.messageIDs[0] != 100 {
		t.Fatalf("foto: ids relidos %v", rpc.messageIDs)
	}
	if len(rpc.channelIDs) != 1 || rpc.channelIDs[0] != 7 {
		t.Fatalf("foto: canais relidos %v", rpc.channelIDs)
	}
	if len(rpc.fileCalls) != 1 {
		t.Fatalf("foto: downloads %d", len(rpc.fileCalls))
	}
	if rpc.calls != 2 {
		t.Fatalf("foto: chamadas %d, queria 2 na mesma sessão", rpc.calls)
	}
	if rpc.fileCalls[0].Offset != 0 || rpc.fileCalls[0].Limit != 512*1024 {
		t.Fatalf("foto: parte offset %d limite %d", rpc.fileCalls[0].Offset, rpc.fileCalls[0].Limit)
	}
	photoLocation, ok := rpc.fileCalls[0].Location.(*tg.InputPhotoFileLocation)
	if !ok {
		t.Fatalf("foto: local %T", rpc.fileCalls[0].Location)
	}
	if photoLocation.ID != 55 || photoLocation.AccessHash != 555 || photoLocation.ThumbSize != "y" {
		t.Fatalf("foto: local %+v", photoLocation)
	}
	if !bytes.Equal(photoLocation.FileReference, []byte{1, 2, 3}) {
		t.Fatalf("foto: referência %v", photoLocation.FileReference)
	}

	documentBytes := append(bytes.Repeat([]byte{0xab}, 512*1024), bytes.Repeat([]byte{0xcd}, 1024)...)
	document := &tg.Message{
		ID: 200, Date: 20, PeerID: &tg.PeerChat{ChatID: 3},
		Media: &tg.MessageMediaDocument{Document: &tg.Document{
			ID: 66, AccessHash: 666, FileReference: []byte{4, 5}, MimeType: "image/jpeg",
			Size: int64(len(documentBytes)),
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "foto.jpg"},
				&tg.DocumentAttributeImageSize{W: 800, H: 600},
			},
		}},
	}
	rpc = &streamRPC{
		reply:  &tg.MessagesMessages{Messages: []tg.MessageClass{document}},
		chunks: [][]byte{documentBytes[:512*1024], documentBytes[512*1024:]},
	}
	buf.Reset()
	image, err = newStreamClient(rpc).Stream(context.Background(), basicChat, 200, &buf)
	if err != nil {
		t.Fatalf("documento: %v", err)
	}
	wantDocument := model.Image{
		MimeType: "image/jpeg", Width: 800, Height: 600,
		Size: int64(len(documentBytes)), FileName: "foto.jpg",
	}
	if image != wantDocument {
		t.Fatalf("documento: imagem %+v, queria %+v", image, wantDocument)
	}
	if !bytes.Equal(buf.Bytes(), documentBytes) {
		t.Fatalf("documento: %d bytes, queria %d", buf.Len(), len(documentBytes))
	}
	if len(rpc.messageIDs) != 1 || rpc.messageIDs[0] != 200 || len(rpc.channelIDs) != 0 {
		t.Fatalf("documento: ids relidos %v, canais %v", rpc.messageIDs, rpc.channelIDs)
	}
	if len(rpc.fileCalls) != 2 {
		t.Fatalf("documento: downloads %d", len(rpc.fileCalls))
	}
	if rpc.calls != 3 {
		t.Fatalf("documento: chamadas %d, queria 3 na mesma sessão", rpc.calls)
	}
	if rpc.fileCalls[1].Offset != 512*1024 || rpc.fileCalls[1].Limit != 512*1024 {
		t.Fatalf("documento: segunda parte offset %d limite %d", rpc.fileCalls[1].Offset, rpc.fileCalls[1].Limit)
	}
	docLocation, ok := rpc.fileCalls[0].Location.(*tg.InputDocumentFileLocation)
	if !ok {
		t.Fatalf("documento: local %T", rpc.fileCalls[0].Location)
	}
	if docLocation.ID != 66 || docLocation.AccessHash != 666 || docLocation.ThumbSize != "" {
		t.Fatalf("documento: local %+v", docLocation)
	}
	if !bytes.Equal(docLocation.FileReference, []byte{4, 5}) {
		t.Fatalf("documento: referência %v", docLocation.FileReference)
	}

	for _, tc := range []struct {
		name  string
		media tg.MessageMediaClass
	}{
		{name: "sem mídia"},
		{name: "vídeo", media: &tg.MessageMediaDocument{Document: &tg.Document{
			ID: 77, AccessHash: 777, MimeType: "video/mp4", Size: 900,
		}}},
	} {
		msg := &tg.Message{ID: 300, Date: 30, PeerID: &tg.PeerChannel{ChannelID: 7}, Media: tc.media}
		rpc := &streamRPC{reply: &tg.MessagesChannelMessages{Messages: []tg.MessageClass{msg}}}
		buf.Reset()
		image, err := newStreamClient(rpc).Stream(context.Background(), channelChat, 300, &buf)
		if !errors.Is(err, ErrNoImage) {
			t.Fatalf("%s: erro %v", tc.name, err)
		}
		if image != (model.Image{}) {
			t.Fatalf("%s: imagem %+v", tc.name, image)
		}
		if buf.Len() != 0 {
			t.Fatalf("%s: writer recebeu %q", tc.name, buf.String())
		}
		if len(rpc.fileCalls) != 0 {
			t.Fatalf("%s: download iniciado", tc.name)
		}
		if len(rpc.messageIDs) != 1 || rpc.messageIDs[0] != 300 {
			t.Fatalf("%s: ids relidos %v", tc.name, rpc.messageIDs)
		}
	}

	for _, tc := range []struct {
		name  string
		reply tg.MessagesMessagesClass
		err   error
	}{
		{name: "lista vazia", reply: &tg.MessagesMessages{}},
		{name: "id inválido", err: tgerr.New(400, tg.ErrMessageIDInvalid)},
	} {
		rpc := &streamRPC{reply: tc.reply, replyErr: tc.err}
		buf.Reset()
		image, err := newStreamClient(rpc).Stream(context.Background(), channelChat, 400, &buf)
		if !errors.Is(err, ErrMessageGone) {
			t.Fatalf("%s: erro %v", tc.name, err)
		}
		if image != (model.Image{}) {
			t.Fatalf("%s: imagem %+v", tc.name, image)
		}
		if buf.Len() != 0 {
			t.Fatalf("%s: writer recebeu %q", tc.name, buf.String())
		}
		if len(rpc.fileCalls) != 0 {
			t.Fatalf("%s: download iniciado", tc.name)
		}
	}

	rpc = &streamRPC{
		reply:   &tg.MessagesChannelMessages{Messages: []tg.MessageClass{photo}},
		fileErr: tgerr.New(400, tg.ErrFileReferenceExpired),
	}
	buf.Reset()
	image, err = newStreamClient(rpc).Stream(context.Background(), channelChat, 100, &buf)
	if !tgerr.Is(err, tg.ErrFileReferenceExpired) {
		t.Fatalf("referência vencida: erro %v", err)
	}
	if image != (model.Image{}) {
		t.Fatalf("referência vencida: imagem %+v", image)
	}
	if buf.Len() != 0 {
		t.Fatalf("referência vencida: writer recebeu %q", buf.String())
	}
	// The cache entry is dropped and the read happens once more before the error sticks.
	if len(rpc.messageIDs) != 2 || len(rpc.fileCalls) != 2 {
		t.Fatalf("referência vencida: leituras %d, downloads %d", len(rpc.messageIDs), len(rpc.fileCalls))
	}
}

func newStreamClient(rpc *streamRPC) *TelegramClient {
	c := NewTelegramClient(nil)
	c.setCurrent(tg.NewClient(rpc))
	return c
}

func peerID(id int64) *int64 { return &id }
