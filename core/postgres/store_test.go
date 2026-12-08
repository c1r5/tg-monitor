package postgres

import (
	"context"
	"slices"
	"strings"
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
	if err := migrations.Rollback(store.db, schemaVersion, 0); err != nil {
		t.Fatal(err)
	}
	if chatsTable(t, store) {
		t.Fatal("chats ainda existe depois do Down")
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if !chatsTable(t, store) {
		t.Fatal("chats ausente")
	}
	gotColumns := columnNames(t, store)
	wantColumns := []string{
		"access_hash", "created_at", "description", "id", "last_checked_at", "last_error",
		"last_message_at", "last_message_id", "link", "peer_id", "peer_type", "status",
		"title", "updated_at", "username",
	}
	if !slices.Equal(gotColumns, wantColumns) {
		t.Fatalf("colunas: %v", gotColumns)
	}
	gotIndexes := indexNames(t, store)
	wantIndexes := []string{"chats_link_uidx", "chats_peer_uidx", "chats_pkey"}
	if !slices.Equal(gotIndexes, wantIndexes) {
		t.Fatalf("índices: %v", gotIndexes)
	}
	defs := indexDefs(t, store)
	if !strings.Contains(defs["chats_link_uidx"], "WHERE (link <> ''::text)") {
		t.Fatalf("índice do link: %s", defs["chats_link_uidx"])
	}
	if !strings.Contains(defs["chats_peer_uidx"], "(peer_type, peer_id)") || !strings.Contains(defs["chats_peer_uidx"], "WHERE (peer_id IS NOT NULL)") {
		t.Fatalf("índice do peer: %s", defs["chats_peer_uidx"])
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

func chatsTable(t *testing.T, store *Store) bool {
	t.Helper()
	var count int64
	err := store.db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'chats'`).Scan(&count).Error
	if err != nil {
		t.Fatal(err)
	}
	return count == 1
}

func columnNames(t *testing.T, store *Store) []string {
	t.Helper()
	var names []string
	err := store.db.Raw(`SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'chats' ORDER BY column_name`).Scan(&names).Error
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func indexDefs(t *testing.T, store *Store) map[string]string {
	t.Helper()
	var rows []struct {
		Indexname string
		Indexdef  string
	}
	err := store.db.Raw(`SELECT indexname, indexdef FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'chats'`).Scan(&rows).Error
	if err != nil {
		t.Fatal(err)
	}
	defs := make(map[string]string, len(rows))
	for _, row := range rows {
		defs[row.Indexname] = row.Indexdef
	}
	return defs
}

func indexNames(t *testing.T, store *Store) []string {
	t.Helper()
	var names []string
	err := store.db.Raw(`SELECT indexname FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'chats' ORDER BY indexname`).Scan(&names).Error
	if err != nil {
		t.Fatal(err)
	}
	return names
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
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("fecha conexão: %v", err)
		}
	})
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
