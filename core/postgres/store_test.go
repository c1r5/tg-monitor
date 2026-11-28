package postgres

import (
	"context"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/jackc/pgx/v5"
)

func TestInsertPending(t *testing.T) {
	ctx := context.Background()
	dsn := testDatabase(t, "tgmonitor_store")
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx, `TRUNCATE chats RESTART IDENTITY`); err != nil {
		t.Fatal(err)
	}

	const link = "https://t.me/+AbCd"
	const now int64 = 1_700_000_000
	inserted, err := store.InsertPending(ctx, link, now)
	if err != nil {
		t.Fatal(err)
	}
	if inserted.Link != link || inserted.Status != model.StatusPending {
		t.Fatalf("inserido: %+v", inserted)
	}

	got, err := store.Get(ctx, inserted.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != inserted.ID || got.Link != link || got.Status != model.StatusPending {
		t.Fatalf("lido: %+v", got)
	}
	if got.PeerID != nil || got.PeerType != "" || got.AccessHash != 0 {
		t.Fatalf("peer preenchido: %+v", got)
	}
	if got.Title != "" || got.Username != "" || got.Description != "" || got.LastError != "" {
		t.Fatalf("texto preenchido: %+v", got)
	}
	if got.LastMessageID != 0 || got.LastMessageAt != nil || got.LastCheckedAt != nil {
		t.Fatalf("marca preenchida: %+v", got)
	}
	if got.CreatedAt != now || got.UpdatedAt != now {
		t.Fatalf("datas: %+v", got)
	}
}

func testDatabase(t *testing.T, name string) string {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(ctx) })
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
			t.Fatal(err)
		}
	}
	return "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/" + name + "?sslmode=disable"
}
