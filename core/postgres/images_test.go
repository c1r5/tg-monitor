package postgres

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
)

func TestImageRegistry(t *testing.T) {
	ctx := context.Background()
	dsn := testDatabase(t, "tgmonitor_images")
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if !imagesTable(t, store) {
		t.Fatal("images ausente depois da migração para a versão 2")
	}
	if err := migrations.Rollback(store.db, schemaVersion, 0); err != nil {
		t.Fatal(err)
	}
	if imagesTable(t, store) || chatsTable(t, store) {
		t.Fatal("tabelas ainda existem depois do Down")
	}

	// A database already at version 1: chats exists, images does not. dbamig
	// only runs contiguous versions, so the version 1 Up is applied by itself
	// and then the full Migrate has to add only the table of version 2.
	if err := upChats(store.db); err != nil {
		t.Fatal(err)
	}
	if !chatsTable(t, store) {
		t.Fatal("chats ausente na versão 1")
	}
	if imagesTable(t, store) {
		t.Fatal("images criada antes da versão 2")
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if !imagesTable(t, store) {
		t.Fatal("images ausente depois de migrar da versão 1 para a 2")
	}

	gotColumns := imageColumnNames(t, store)
	wantColumns := []string{"created_at", "id", "message_id", "peer_id", "peer_type"}
	if !slices.Equal(gotColumns, wantColumns) {
		t.Fatalf("colunas: %v", gotColumns)
	}
	if dataType := imageIDType(t, store); dataType != "uuid" {
		t.Fatalf("tipo do id: %q", dataType)
	}
	defs := imageIndexDefs(t, store)
	if len(defs) != 2 {
		t.Fatalf("índices: %v", defs)
	}
	if def := defs["images_message_uidx"]; !strings.Contains(def, "UNIQUE INDEX") ||
		!strings.Contains(def, "(peer_type, peer_id, message_id)") {
		t.Fatalf("índice da mensagem: %s", def)
	}
	if def, ok := defs["images_pkey"]; !ok || !strings.Contains(def, "(id)") {
		t.Fatalf("chave primária: %s", def)
	}
	if refs := foreignKeys(t, store); refs != 0 {
		t.Fatalf("images tem %d chave estrangeira(s)", refs)
	}

	if err := store.db.Exec(`TRUNCATE images, chats RESTART IDENTITY`).Error; err != nil {
		t.Fatal(err)
	}

	channel, err := store.UpsertMember(ctx, model.Peer{Type: model.PeerChannel, ID: -1001234567890, Title: "canal"}, 1_700_000_000)
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.UpsertMember(ctx, model.Peer{Type: model.PeerChat, ID: 456, Title: "grupo"}, 1_700_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if channel.PeerType != model.PeerChannel || channel.PeerID == nil || *channel.PeerID != -1001234567890 {
		t.Fatalf("canal: %+v", channel)
	}
	if group.PeerType != model.PeerChat || group.PeerID == nil || *group.PeerID != 456 {
		t.Fatalf("grupo: %+v", group)
	}

	const now int64 = 1_700_000_100
	format := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	id, err := store.Save(ctx, channel.PeerType, *channel.PeerID, 8123, now)
	if err != nil {
		t.Fatal(err)
	}
	if !format.MatchString(id) {
		t.Fatalf("id fora do formato de uuid: %q", id)
	}
	if count := countImages(t, store); count != 1 {
		t.Fatalf("linhas depois do primeiro Save: %d", count)
	}

	again, err := store.Save(ctx, channel.PeerType, *channel.PeerID, 8123, now+1)
	if err != nil {
		t.Fatal(err)
	}
	if again != id {
		t.Fatalf("segundo Save mudou o id: %q != %q", again, id)
	}
	if count := countImages(t, store); count != 1 {
		t.Fatalf("linhas depois do segundo Save: %d", count)
	}

	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
		ids   [2]string
		errs  [2]error
		saves = [2]int64{now + 2, now + 3}
	)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ids[i], errs[i] = store.Save(ctx, channel.PeerType, *channel.PeerID, 8123, saves[i])
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range ids {
		if errs[i] != nil {
			t.Fatalf("Save simultâneo %d: %v", i, errs[i])
		}
		if ids[i] != id {
			t.Fatalf("Save simultâneo %d devolveu %q, esperado %q", i, ids[i], id)
		}
	}
	if count := countImages(t, store); count != 1 {
		t.Fatalf("linhas depois do Save simultâneo: %d", count)
	}

	peerType, peerID, messageID, found, err := store.Resolve(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("id salvo não resolvido")
	}
	if peerType != channel.PeerType || peerID != *channel.PeerID || messageID != 8123 {
		t.Fatalf("resolvido: %q %d %d", peerType, peerID, messageID)
	}

	unknown := "6f1c2a54-8b1e-4c47-9f0d-2d0e6b8f3a11"
	peerType, peerID, messageID, found, err = store.Resolve(ctx, unknown)
	if err != nil {
		t.Fatalf("uuid desconhecido: %v", err)
	}
	if found || peerType != "" || peerID != 0 || messageID != 0 {
		t.Fatalf("uuid desconhecido devolveu %q %d %d %v", peerType, peerID, messageID, found)
	}

	peerType, peerID, messageID, found, err = store.Resolve(ctx, "nao-e-uuid")
	if err != nil {
		t.Fatalf("texto inválido: %v", err)
	}
	if found || peerType != "" || peerID != 0 || messageID != 0 {
		t.Fatalf("texto inválido devolveu %q %d %d %v", peerType, peerID, messageID, found)
	}

	other, err := store.Save(ctx, group.PeerType, *group.PeerID, 9001, now)
	if err != nil {
		t.Fatal(err)
	}
	if other == id {
		t.Fatalf("mensagem diferente reusou o id %q", other)
	}
	if count := countImages(t, store); count != 2 {
		t.Fatalf("linhas depois do Save de outra mensagem: %d", count)
	}
	peerType, peerID, messageID, found, err = store.Resolve(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if !found || peerType != group.PeerType || peerID != *group.PeerID || messageID != 9001 {
		t.Fatalf("outra imagem: %q %d %d %v", peerType, peerID, messageID, found)
	}

	var stored struct {
		ID        string
		PeerType  string
		PeerID    int64
		MessageID int64
		CreatedAt int64
	}
	err = store.db.Raw(`SELECT id::text, peer_type, peer_id, message_id, created_at FROM images WHERE id = ?::uuid`, id).Scan(&stored).Error
	if err != nil {
		t.Fatal(err)
	}
	if stored.ID != id || stored.PeerType != channel.PeerType || stored.PeerID != *channel.PeerID ||
		stored.MessageID != 8123 || stored.CreatedAt != now {
		t.Fatalf("linha gravada: %+v", stored)
	}

	if err := store.db.Exec(`TRUNCATE images`).Error; err != nil {
		t.Fatal(err)
	}
	peerType, peerID, messageID, found, err = store.Resolve(ctx, id)
	if err != nil {
		t.Fatalf("linha apagada: %v", err)
	}
	if found || peerType != "" || peerID != 0 || messageID != 0 {
		t.Fatalf("linha apagada devolveu %q %d %d %v", peerType, peerID, messageID, found)
	}
}

func imagesTable(t *testing.T, store *Store) bool {
	t.Helper()
	var count int64
	err := store.db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'images'`).Scan(&count).Error
	if err != nil {
		t.Fatal(err)
	}
	return count == 1
}

func imageColumnNames(t *testing.T, store *Store) []string {
	t.Helper()
	var names []string
	err := store.db.Raw(`SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'images' ORDER BY column_name`).Scan(&names).Error
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func imageIDType(t *testing.T, store *Store) string {
	t.Helper()
	var name string
	err := store.db.Raw(`SELECT data_type FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'images' AND column_name = 'id'`).Scan(&name).Error
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func imageIndexDefs(t *testing.T, store *Store) map[string]string {
	t.Helper()
	var rows []struct {
		Indexname string
		Indexdef  string
	}
	err := store.db.Raw(`SELECT indexname, indexdef FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'images'`).Scan(&rows).Error
	if err != nil {
		t.Fatal(err)
	}
	defs := make(map[string]string, len(rows))
	for _, row := range rows {
		defs[row.Indexname] = row.Indexdef
	}
	return defs
}

func foreignKeys(t *testing.T, store *Store) int64 {
	t.Helper()
	var count int64
	err := store.db.Raw(`
		SELECT COUNT(*) FROM information_schema.table_constraints
		WHERE table_schema = 'public' AND table_name = 'images' AND constraint_type = 'FOREIGN KEY'`).Scan(&count).Error
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func countImages(t *testing.T, store *Store) int64 {
	t.Helper()
	var count int64
	if err := store.db.Raw(`SELECT COUNT(*) FROM images`).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}
