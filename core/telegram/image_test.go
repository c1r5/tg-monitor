package telegram

import (
	"context"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
)

type imageCase struct {
	name  string
	media tg.MessageMediaClass
	want  *model.Image
}

func imageCases() []imageCase {
	return []imageCase{
		{
			name: "foto",
			media: &tg.MessageMediaPhoto{Photo: &tg.Photo{
				Sizes: []tg.PhotoSizeClass{
					&tg.PhotoSizeEmpty{Type: "s"},
					&tg.PhotoSize{Type: "m", W: 320, H: 240, Size: 1200},
					&tg.PhotoSizeProgressive{Type: "x", W: 1280, H: 853, Sizes: []int{900, 2400}},
				},
			}},
			want: &model.Image{MimeType: "image/jpeg", Width: 1280, Height: 853, Size: 2400},
		},
		{
			name: "documento de imagem",
			media: &tg.MessageMediaDocument{Document: &tg.Document{
				MimeType: "image/jpeg",
				Size:     4242,
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: "foto.jpg"},
					&tg.DocumentAttributeImageSize{W: 800, H: 600},
				},
			}},
			want: &model.Image{MimeType: "image/jpeg", Width: 800, Height: 600, Size: 4242, FileName: "foto.jpg"},
		},
		{name: "página", media: &tg.MessageMediaWebPage{Webpage: &tg.WebPageEmpty{ID: 1}}},
		{name: "enquete", media: &tg.MessageMediaPoll{}},
		{name: "sem mídia"},
		{
			name: "vídeo",
			media: &tg.MessageMediaDocument{Document: &tg.Document{
				MimeType: "video/mp4",
				Size:     999,
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: "clipe.mp4"},
					&tg.DocumentAttributeImageSize{W: 1920, H: 1080},
				},
			}},
		},
		{
			name:  "foto vazia",
			media: &tg.MessageMediaPhoto{Photo: &tg.PhotoEmpty{ID: 2}},
		},
	}
}

func TestMessageImage(t *testing.T) {
	cases := imageCases()
	peer := &tg.PeerChannel{ChannelID: 7}
	var liveUpdates []tg.UpdateClass
	for i, c := range cases {
		msg := &tg.Message{ID: 10 + i, Date: 100 + i, Message: c.name, PeerID: peer, Media: c.media}

		history, ok := firstHistory([]tg.MessageClass{msg})
		if !ok || history.ID != int64(msg.ID) || history.Date != int64(msg.Date) || history.Text != c.name {
			t.Fatalf("%s: histórico: %+v", c.name, history)
		}
		if history.HasAttachment != (c.media != nil) {
			t.Fatalf("%s: anexo no histórico: %v", c.name, history.HasAttachment)
		}
		assertImage(t, "histórico "+c.name, history.Image, c.want)

		liveUpdates = append(liveUpdates, &tg.UpdateNewChannelMessage{Message: msg})
	}

	client := NewTelegramClient(nil)
	var live []model.HistoryMessage
	client.HandleLive(func(_ context.Context, got model.Peer, msg model.HistoryMessage) error {
		if got.ID != 7 || got.Type != model.PeerChannel {
			t.Fatalf("peer ao vivo: %+v", got)
		}
		live = append(live, msg)
		return nil
	})
	err := (liveHandler{client: client}).Handle(context.Background(), &tg.Updates{
		Chats:   []tg.ChatClass{&tg.Channel{ID: 7, Title: "Com imagens"}},
		Updates: liveUpdates,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != len(cases) {
		t.Fatalf("mensagens ao vivo: %d, queria %d", len(live), len(cases))
	}
	for i, c := range cases {
		msg := live[i]
		if msg.ID != int64(10+i) || msg.Date != int64(100+i) || msg.Text != c.name {
			t.Fatalf("%s: ao vivo: %+v", c.name, msg)
		}
		if msg.HasAttachment != (c.media != nil) {
			t.Fatalf("%s: anexo ao vivo: %v", c.name, msg.HasAttachment)
		}
		assertImage(t, "ao vivo "+c.name, msg.Image, c.want)
	}
}

func assertImage(t *testing.T, what string, got, want *model.Image) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("%s: imagem inesperada: %+v", what, got)
		}
		return
	}
	if got == nil {
		t.Fatalf("%s: imagem ausente, queria %+v", what, want)
	}
	if *got != *want {
		t.Fatalf("%s: imagem %+v, queria %+v", what, *got, *want)
	}
}
