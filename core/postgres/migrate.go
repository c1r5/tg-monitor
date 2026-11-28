package postgres

import (
	"github.com/c1r5/dbamig"
	"gorm.io/gorm"
)

const schemaVersion = 1

const createChatsSQL = `
CREATE TABLE IF NOT EXISTS chats (
	id bigserial PRIMARY KEY,
	link text NOT NULL DEFAULT '',
	status text NOT NULL,
	peer_id bigint,
	peer_type text NOT NULL DEFAULT '',
	access_hash bigint NOT NULL DEFAULT 0,
	title text NOT NULL DEFAULT '',
	username text NOT NULL DEFAULT '',
	description text NOT NULL DEFAULT '',
	last_message_id bigint NOT NULL DEFAULT 0,
	last_message_at bigint,
	last_checked_at bigint,
	last_error text NOT NULL DEFAULT '',
	created_at bigint NOT NULL,
	updated_at bigint NOT NULL
)`

const createLinkIndexSQL = `CREATE UNIQUE INDEX IF NOT EXISTS chats_link_uidx ON chats (link) WHERE link <> ''`

const createPeerIndexSQL = `CREATE UNIQUE INDEX IF NOT EXISTS chats_peer_uidx ON chats (peer_type, peer_id) WHERE peer_id IS NOT NULL`

var migrations = dbamig.NewRegistry()

func init() {
	migrations.Register(dbamig.Migration{
		Version:     schemaVersion,
		Description: "Cria a tabela chats",
		Up:          upChats,
		Down:        downChats,
	})
}

func upChats(tx *gorm.DB) error {
	if err := tx.Exec(createChatsSQL).Error; err != nil {
		return err
	}
	if err := tx.Exec(createLinkIndexSQL).Error; err != nil {
		return err
	}
	return tx.Exec(createPeerIndexSQL).Error
}

func downChats(tx *gorm.DB) error {
	return tx.Exec(`DROP TABLE IF EXISTS chats`).Error
}
