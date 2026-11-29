package monitor

import (
	"context"
	"strconv"
	"testing"

	"errors"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/c1r5/tg-monitor/core/postgres"
	"github.com/c1r5/tg-monitor/pkgs/module"
	pgdriver "gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRound(t *testing.T) {
	ctx := context.Background()
	store := openRoundDB(t)
	dialogs := &fakeDialogs{pages: [][]model.Peer{
		{
			{ID: 1, Type: model.PeerChannel, AccessHash: 99, Title: "A", Username: "news"},
			{ID: 2, Type: model.PeerChannel, AccessHash: 88, Title: "Mega"},
			{ID: 3, Type: model.PeerChat, Title: "Basic"},
			{ID: 4, Type: "user", Title: "Alice"},
		},
		{
			{ID: 1, Type: model.PeerChannel, AccessHash: 99, Title: "A2", Username: "news"},
			{ID: 2, Type: model.PeerChannel, AccessHash: 88, Title: "Mega"},
			{ID: 4, Type: "user", Title: "Alice"},
		},
		{
			{ID: 1, Type: model.PeerChannel, AccessHash: 99, Title: "A2", Username: "news"},
			{ID: 2, Type: model.PeerChannel, AccessHash: 88, Title: "Mega"},
			{ID: 8, Type: model.PeerChannel, AccessHash: 77, Title: "Sala", Username: "usuario"},
		},
	}}
	joiner := &fakeJoiner{
		peers: map[string]model.Peer{
			"InviteHash": {ID: 1, Type: model.PeerChannel, AccessHash: 99, Title: "A2", Username: "news"},
			"usuario":    {ID: 8, Type: model.PeerChannel, AccessHash: 77, Title: "Sala", Username: "usuario"},
		},
		about: map[string]string{"InviteHash": "sobre", "usuario": "sala"},
		fail:  map[string]error{"badhash": errors.New("convite recusado")},
	}
	history := &fakeHistory{
		baseline: map[string]model.History{
			"channel:1": {NewestID: 100, NewestAt: 1000},
			"channel:2": {NewestID: 100, NewestAt: 1000},
			"chat:3":    {NewestID: 100, NewestAt: 1000},
			"channel:8": {NewestID: 20, NewestAt: 2000},
		},
		next: map[string][]model.History{
			"channel:1": {{
				Messages: []model.HistoryMessage{
					{ID: 101, Date: 1101, Text: "ola", HasAttachment: true},
					{ID: 102, Date: 1102, Text: "dois"},
				},
			}},
			"channel:8": {{
				Messages: []model.HistoryMessage{
					{ID: 21, Date: 21, Text: "a"},
					{ID: 22, Date: 22, Text: "b"},
					{ID: 23, Date: 23, Text: "c"},
				},
			}},
		},
	}
	publisher := &fakePublisher{failOn: 22}
	mod := NewModule(module.ModuleOptions{
		Store: store, Dialogs: dialogs, Joiner: joiner, History: history, Publisher: publisher,
	})

	if _, err := mod.Run(ctx, 100); err != nil {
		t.Fatal(err)
	}
	rows, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("linhas: %+v", rows)
	}
	news := peerRow(t, rows, model.PeerChannel, 1)
	if news.Title != "A" || news.Username != "news" || news.AccessHash != 99 || news.Status != model.StatusActive {
		t.Fatalf("canal: %+v", news)
	}
	if news.LastMessageID != 100 || news.LastCheckedAt == nil || *news.LastCheckedAt != 100 || len(publisher.msgs) != 0 {
		t.Fatalf("primeira marca: %+v msgs=%d", news, len(publisher.msgs))
	}
	mega := peerRow(t, rows, model.PeerChannel, 2)
	if mega.Title != "Mega" || mega.AccessHash != 88 || mega.Status != model.StatusActive {
		t.Fatalf("supergrupo: %+v", mega)
	}
	basic := peerRow(t, rows, model.PeerChat, 3)
	if basic.Title != "Basic" || basic.Status != model.StatusActive || basic.AccessHash != 0 {
		t.Fatalf("grupo: %+v", basic)
	}

	if _, err := store.InsertPending(ctx, "https://t.me/+InviteHash", 150); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InsertPending(ctx, "@usuario", 150); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InsertPending(ctx, "https://t.me/joinchat/badhash", 150); err != nil {
		t.Fatal(err)
	}

	if _, err := mod.Run(ctx, 200); err != nil {
		t.Fatal(err)
	}
	rows, err = store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	news = peerRow(t, rows, model.PeerChannel, 1)
	if news.Title != "A2" || news.Status != model.StatusActive || news.Link != "https://t.me/+InviteHash" || news.Description != "sobre" {
		t.Fatalf("canal atualizado: %+v", news)
	}
	if peerRow(t, rows, model.PeerChat, 3).Status != model.StatusLeft {
		t.Fatalf("grupo que saiu: %+v", rows)
	}
	if peerRow(t, rows, model.PeerChannel, 2).Status != model.StatusActive {
		t.Fatalf("supergrupo: %+v", rows)
	}
	sala := peerRow(t, rows, model.PeerChannel, 8)
	if sala.Status != model.StatusActive || sala.Title != "Sala" || sala.Username != "usuario" || sala.Description != "sala" || sala.Link != "@usuario" {
		t.Fatalf("link novo: %+v", sala)
	}
	failed := linkRow(t, rows, "https://t.me/joinchat/badhash")
	if failed.Status != model.StatusFailed || failed.LastError != "convite recusado" || failed.PeerID != nil {
		t.Fatalf("link recusado: %+v", failed)
	}
	if len(joiner.got) != 3 || joiner.got[0].Hash != "InviteHash" || joiner.got[1].Username != "usuario" || joiner.got[2].Hash != "badhash" {
		t.Fatalf("joins: %+v", joiner.got)
	}
	rows, err = store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	news = peerRow(t, rows, model.PeerChannel, 1)
	sala = peerRow(t, rows, model.PeerChannel, 8)
	if news.LastMessageID != 102 || sala.LastMessageID != 20 {
		t.Fatalf("marcas: news=%d sala=%d", news.LastMessageID, sala.LastMessageID)
	}
	if len(publisher.msgs) != 2 || publisher.msgs[0].MessageID != 101 || publisher.msgs[1].MessageID != 102 {
		t.Fatalf("publicadas: %+v", publisher.msgs)
	}
	first := publisher.msgs[0]
	if first.Date != 1101 || first.Text != "ola" || !first.HasAttachment || first.PeerID != 1 || first.PeerType != model.PeerChannel || first.Title != "A2" || first.Username != "news" {
		t.Fatalf("payload: %+v", first)
	}

	if _, err := mod.Run(ctx, 300); err != nil {
		t.Fatal(err)
	}
	rows, err = store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sala = peerRow(t, rows, model.PeerChannel, 8)
	if sala.LastMessageID != 21 || sala.LastError != "broker fora" {
		t.Fatalf("falha no broker: %+v", sala)
	}
	if len(publisher.msgs) != 3 || publisher.msgs[2].MessageID != 21 {
		t.Fatalf("publicadas após falha: %+v", publisher.msgs)
	}
}

type fakeHistory struct {
	baseline map[string]model.History
	next     map[string][]model.History
}

func (f *fakeHistory) After(_ context.Context, chat model.Chat, _ int64, baseline bool) (model.History, error) {
	key := chat.PeerType + ":" + strconv.FormatInt(*chat.PeerID, 10)
	if baseline {
		return f.baseline[key], nil
	}
	queue := f.next[key]
	if len(queue) == 0 {
		return model.History{}, nil
	}
	f.next[key] = queue[1:]
	return queue[0], nil
}

type fakePublisher struct {
	failOn int64
	msgs   []model.Published
}

func (f *fakePublisher) Publish(_ context.Context, msg model.Published) error {
	if msg.MessageID == f.failOn {
		return errors.New("broker fora")
	}
	f.msgs = append(f.msgs, msg)
	return nil
}

type fakeJoiner struct {
	peers map[string]model.Peer
	about map[string]string
	fail  map[string]error
	got   []model.Link
}

func (f *fakeJoiner) Join(_ context.Context, link model.Link) (model.Peer, string, error) {
	f.got = append(f.got, link)
	key := link.Username
	if link.Hash != "" {
		key = link.Hash
	}
	if err := f.fail[key]; err != nil {
		return model.Peer{}, "", err
	}
	return f.peers[key], f.about[key], nil
}

func linkRow(t *testing.T, rows []model.Chat, link string) model.Chat {
	t.Helper()
	for _, row := range rows {
		if row.Link == link {
			return row
		}
	}
	t.Fatalf("link %s ausente em %+v", link, rows)
	return model.Chat{}
}

type fakeDialogs struct {
	pages [][]model.Peer
	n     int
}

func (f *fakeDialogs) Dialogs(context.Context) ([]model.Peer, error) {
	page := f.pages[f.n]
	if f.n+1 < len(f.pages) {
		f.n++
	}
	return page, nil
}

func peerRow(t *testing.T, rows []model.Chat, kind string, id int64) model.Chat {
	t.Helper()
	for _, row := range rows {
		if row.PeerType == kind && row.PeerID != nil && *row.PeerID == id {
			return row
		}
	}
	t.Fatalf("peer %s %d ausente em %+v", kind, id, rows)
	return model.Chat{}
}

func openRoundDB(t *testing.T) *postgres.Store {
	t.Helper()
	ctx := context.Background()
	admin, err := gorm.Open(pgdriver.Open("postgres://tgmonitor:tgmonitor@127.0.0.1:54329/postgres?sslmode=disable"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	const name = "tgmonitor_round"
	var exists bool
	if err := admin.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = ?)`, name).Scan(&exists).Error; err != nil {
		t.Fatal(err)
	}
	if !exists {
		if err := admin.Exec(`CREATE DATABASE ` + name).Error; err != nil {
			t.Fatal(err)
		}
	}
	dsn := "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/" + name + "?sslmode=disable"
	store, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(pgdriver.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	truncate, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer truncate.Close()
	if err := db.Exec(`TRUNCATE chats RESTART IDENTITY`).Error; err != nil {
		t.Fatal(err)
	}
	return store
}
