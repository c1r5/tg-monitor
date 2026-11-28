package monitor

import (
	"context"
	"errors"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/c1r5/tg-monitor/core/postgres"
	"github.com/c1r5/tg-monitor/pkgs/module"
	"github.com/jackc/pgx/v5"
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
	}}
	joiner := &fakeJoiner{
		peers: map[string]model.Peer{
			"InviteHash": {ID: 1, Type: model.PeerChannel, AccessHash: 99, Title: "A2", Username: "news"},
			"usuario":    {ID: 8, Type: model.PeerChannel, AccessHash: 77, Title: "Sala", Username: "usuario"},
		},
		about: map[string]string{"InviteHash": "sobre", "usuario": "sala"},
		fail:  map[string]error{"badhash": errors.New("convite recusado")},
	}
	mod := NewModule(module.ModuleOptions{Store: store, Dialogs: dialogs, Joiner: joiner})

	if err := mod.Run(ctx, 100); err != nil {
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

	if err := mod.Run(ctx, 200); err != nil {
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
	admin, err := pgx.Connect(ctx, "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(ctx) })
	const name = "tgmonitor_round"
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
			t.Fatal(err)
		}
	}
	store, err := postgres.Open(ctx, "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/"+name+"?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/"+name+"?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `TRUNCATE chats RESTART IDENTITY`); err != nil {
		t.Fatal(err)
	}
	return store
}
