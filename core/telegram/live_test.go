package telegram

import (
	"context"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
)

func TestLiveUpdate(t *testing.T) {
	c := NewTelegramClient(nil)
	var got []model.Peer
	var texts []string
	c.HandleLive(func(_ context.Context, peer model.Peer, msg model.HistoryMessage) error {
		got = append(got, peer)
		texts = append(texts, msg.Text)
		return nil
	})
	err := (liveHandler{client: c}).Handle(context.Background(), &tg.Updates{
		Chats: []tg.ChatClass{
			func() *tg.Channel {
				ch := &tg.Channel{ID: 7, Title: "Ao vivo"}
				ch.SetAccessHash(70)
				ch.SetUsername("vivo")
				return ch
			}(),
			&tg.Chat{ID: 3, Title: "Basic"},
		},
		Updates: []tg.UpdateClass{
			&tg.UpdateNewChannelMessage{Message: &tg.Message{
				ID: 50, Date: 500, Message: "oi", PeerID: &tg.PeerChannel{ChannelID: 7},
			}},
			&tg.UpdateNewMessage{Message: &tg.Message{
				ID: 8, Date: 80, Message: "grupo", PeerID: &tg.PeerChat{ChatID: 3},
			}},
			&tg.UpdateNewMessage{Message: &tg.Message{
				ID: 1, Date: 1, Message: "pessoa", PeerID: &tg.PeerUser{UserID: 9},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Type != model.PeerChannel || got[0].ID != 7 || got[0].Title != "Ao vivo" || got[0].AccessHash != 70 || got[0].Username != "vivo" || texts[0] != "oi" {
		t.Fatalf("canal: %+v %v", got, texts)
	}
	if got[1].Type != model.PeerChat || got[1].ID != 3 || got[1].Title != "Basic" || texts[1] != "grupo" {
		t.Fatalf("grupo: %+v %v", got, texts)
	}
}
