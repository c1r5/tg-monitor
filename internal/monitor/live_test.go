package monitor

import (
	"context"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/c1r5/tg-monitor/pkgs/module"
)

func TestLive(t *testing.T) {
	ctx := context.Background()
	store := openRoundDB(t)
	history := &fakeHistory{baseline: map[string]model.History{
		"chat:3": {NewestID: 7, NewestAt: 70},
	}}
	publisher := &fakePublisher{failOn: 52}
	mod := NewModule(module.ModuleOptions{
		Store: store, Dialogs: &fakeDialogs{}, Joiner: &fakeJoiner{}, History: history, Publisher: publisher,
	})
	peer := model.Peer{ID: 7, Type: model.PeerChannel, AccessHash: 70, Title: "Ao vivo", Username: "vivo"}
	msg := model.HistoryMessage{ID: 50, Date: 500, Text: "oi", HasAttachment: true}

	if err := mod.Live(ctx, peer, msg, 1000); err != nil {
		t.Fatal(err)
	}
	rows, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	row := peerRow(t, rows, model.PeerChannel, 7)
	if row.Status != model.StatusActive || row.Title != "Ao vivo" || row.Username != "vivo" || row.AccessHash != 70 {
		t.Fatalf("chat novo: %+v", row)
	}
	if row.LastMessageID != 50 || row.LastCheckedAt == nil || *row.LastCheckedAt != 1000 || row.LastError != "" {
		t.Fatalf("marca: %+v", row)
	}
	if len(publisher.msgs) != 1 {
		t.Fatalf("publicadas: %+v", publisher.msgs)
	}
	got := publisher.msgs[0]
	if got.MessageID != 50 || got.Date != 500 || got.Text != "oi" || !got.HasAttachment || got.PeerID != 7 || got.PeerType != model.PeerChannel || got.Title != "Ao vivo" || got.Username != "vivo" {
		t.Fatalf("payload: %+v", got)
	}

	if err := mod.Live(ctx, peer, msg, 1001); err != nil {
		t.Fatal(err)
	}
	if err := mod.Live(ctx, peer, model.HistoryMessage{ID: 40, Date: 400, Text: "velha"}, 1002); err != nil {
		t.Fatal(err)
	}
	if len(publisher.msgs) != 1 {
		t.Fatalf("id antigo: %+v", publisher.msgs)
	}

	if err := mod.Live(ctx, peer, model.HistoryMessage{ID: 51, Date: 510, Text: "nova"}, 1100); err != nil {
		t.Fatal(err)
	}
	rows, err = store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	row = peerRow(t, rows, model.PeerChannel, 7)
	if row.LastMessageID != 51 || len(publisher.msgs) != 2 || publisher.msgs[1].Text != "nova" || publisher.msgs[1].Title != "Ao vivo" {
		t.Fatalf("seguinte: %+v msgs=%+v", row, publisher.msgs)
	}

	if err := mod.Live(ctx, model.Peer{ID: 9, Type: "user", Title: "Alice"}, model.HistoryMessage{ID: 1, Date: 1, Text: "oi"}, 1101); err != nil {
		t.Fatal(err)
	}
	rows, err = store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(publisher.msgs) != 2 {
		t.Fatalf("usuário: linhas=%d msgs=%d", len(rows), len(publisher.msgs))
	}

	if err := mod.Live(ctx, peer, model.HistoryMessage{ID: 52, Date: 520, Text: "falha"}, 1200); err != nil {
		t.Fatal(err)
	}
	rows, err = store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	row = peerRow(t, rows, model.PeerChannel, 7)
	if row.LastMessageID != 51 || row.LastError != "broker fora" || len(publisher.msgs) != 2 {
		t.Fatalf("falha no broker: %+v msgs=%d", row, len(publisher.msgs))
	}

	dialogs := &fakeDialogs{pages: [][]model.Peer{
		{peer, {ID: 3, Type: model.PeerChat, Title: "Basic"}},
	}}
	mod = NewModule(module.ModuleOptions{
		Store: store, Dialogs: dialogs, Joiner: &fakeJoiner{}, History: history, Publisher: publisher,
	})
	if err := mod.Run(ctx, 1300); err != nil {
		t.Fatal(err)
	}
	if history.fetched != 0 {
		t.Fatalf("getHistory do chat com marca: %d", history.fetched)
	}
	rows, err = store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	basic := peerRow(t, rows, model.PeerChat, 3)
	if basic.LastMessageID != 7 || basic.LastCheckedAt == nil {
		t.Fatalf("baseline do chat sem marca: %+v", basic)
	}
	row = peerRow(t, rows, model.PeerChannel, 7)
	if row.LastMessageID != 51 {
		t.Fatalf("marca ao vivo preservada: %+v", row)
	}
}

func TestCatchUp(t *testing.T) {
	ctx := context.Background()
	store := openRoundDB(t)
	history := &fakeHistory{next: map[string][]model.History{
		"channel:7": {{
			Messages: []model.HistoryMessage{
				{ID: 10, Date: 100, Text: "velha"},
				{ID: 11, Date: 110, Text: "a"},
				{ID: 12, Date: 120, Text: "b", HasAttachment: true},
			},
		}},
		"channel:4": {{
			Messages: []model.HistoryMessage{{ID: 3, Date: 30, Text: "nao"}},
		}},
	}}
	publisher := &fakePublisher{}
	mod := NewModule(module.ModuleOptions{
		Store: store, Dialogs: &fakeDialogs{}, Joiner: &fakeJoiner{}, History: history, Publisher: publisher,
	})
	peer := model.Peer{ID: 7, Type: model.PeerChannel, AccessHash: 70, Title: "Ao vivo", Username: "vivo"}
	if err := mod.Live(ctx, peer, model.HistoryMessage{ID: 10, Date: 100, Text: "marca"}, 1000); err != nil {
		t.Fatal(err)
	}
	if err := mod.CatchUp(ctx, 7, 1100); err != nil {
		t.Fatal(err)
	}
	if history.fetched != 1 {
		t.Fatalf("leituras: %d", history.fetched)
	}
	rows, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	row := peerRow(t, rows, model.PeerChannel, 7)
	if row.LastMessageID != 12 || row.LastError != "" {
		t.Fatalf("marca: %+v", row)
	}
	if len(publisher.msgs) != 3 || publisher.msgs[1].MessageID != 11 || publisher.msgs[2].MessageID != 12 || publisher.msgs[2].Text != "b" || !publisher.msgs[2].HasAttachment || publisher.msgs[2].Title != "Ao vivo" {
		t.Fatalf("publicadas: %+v", publisher.msgs)
	}

	if _, err := store.UpsertMember(ctx, model.Peer{ID: 4, Type: model.PeerChannel, Title: "sem"}, 1200); err != nil {
		t.Fatal(err)
	}
	if err := mod.CatchUp(ctx, 4, 1200); err != nil {
		t.Fatal(err)
	}
	if err := mod.CatchUp(ctx, 99, 1200); err != nil {
		t.Fatal(err)
	}
	if history.fetched != 1 || len(publisher.msgs) != 3 {
		t.Fatalf("sem marca: leituras=%d msgs=%d", history.fetched, len(publisher.msgs))
	}
}
