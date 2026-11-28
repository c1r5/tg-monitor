package postgres

import (
	"context"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
	pgdriver "gorm.io/driver/postgres"
	"gorm.io/gorm"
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
	if err := store.db.Exec(`TRUNCATE chats RESTART IDENTITY`).Error; err != nil {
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
	admin, err := gorm.Open(pgdriver.Open("postgres://tgmonitor:tgmonitor@127.0.0.1:54329/postgres?sslmode=disable"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	var exists bool
	if err := admin.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = ?)`, name).Scan(&exists).Error; err != nil {
		t.Fatal(err)
	}
	if !exists {
		if err := admin.Exec(`CREATE DATABASE ` + name).Error; err != nil {
			t.Fatal(err)
		}
	}
	return "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/" + name + "?sslmode=disable"
}
