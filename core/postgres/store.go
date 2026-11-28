package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const chatColumns = `id, link, status, peer_id, peer_type, access_hash, title, username, description, last_message_id, last_message_at, last_checked_at, last_error, created_at, updated_at`

const migrateSQL = `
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
);
CREATE UNIQUE INDEX IF NOT EXISTS chats_link_uidx ON chats (link) WHERE link <> '';
CREATE UNIQUE INDEX IF NOT EXISTS chats_peer_uidx ON chats (peer_type, peer_id) WHERE peer_id IS NOT NULL;
`

// Store is the Postgres implementation of the chat repository.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to dsn and checks the server.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases the pool.
func (s *Store) Close() {
	s.pool.Close()
}

// Migrate creates chats when it is missing.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, migrateSQL); err != nil {
		return fmt.Errorf("migrar chats: %w", err)
	}
	return nil
}

// InsertPending writes a row that still has to be joined.
func (s *Store) InsertPending(ctx context.Context, link string, now int64) (model.Chat, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO chats (link, status, created_at, updated_at)
		VALUES ($1, $2, $3, $3)
		RETURNING `+chatColumns,
		link, model.StatusPending, now,
	)
	chat, err := scanChat(row)
	if err != nil {
		return model.Chat{}, fmt.Errorf("inserir chat: %w", err)
	}
	return chat, nil
}

// List returns every chat, oldest id first.
func (s *Store) List(ctx context.Context) ([]model.Chat, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+chatColumns+` FROM chats ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("listar chats: %w", err)
	}
	defer rows.Close()
	var out []model.Chat
	for rows.Next() {
		chat, err := scanChat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, chat)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// UpsertMember inserts a membership or refreshes the peer columns of the existing row.
func (s *Store) UpsertMember(ctx context.Context, peer model.Peer, now int64) (model.Chat, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO chats (link, status, peer_id, peer_type, access_hash, title, username, created_at, updated_at)
		VALUES ('', $1, $2, $3, $4, $5, $6, $7, $7)
		ON CONFLICT (peer_type, peer_id) WHERE peer_id IS NOT NULL
		DO UPDATE SET
			status = EXCLUDED.status,
			access_hash = EXCLUDED.access_hash,
			title = EXCLUDED.title,
			username = EXCLUDED.username,
			last_error = '',
			updated_at = EXCLUDED.updated_at
		RETURNING `+chatColumns,
		model.StatusActive, peer.ID, peer.Type, peer.AccessHash, peer.Title, peer.Username, now,
	)
	chat, err := scanChat(row)
	if err != nil {
		return model.Chat{}, fmt.Errorf("gravar membro: %w", err)
	}
	return chat, nil
}

// MarkMissingLeft sets active rows whose peer is absent from seen to left.
func (s *Store) MarkMissingLeft(ctx context.Context, seen []model.Peer, now int64) error {
	types := make([]string, len(seen))
	ids := make([]int64, len(seen))
	for i, peer := range seen {
		types[i] = peer.Type
		ids[i] = peer.ID
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE chats
		SET status = $1, updated_at = $2
		WHERE status = $3
		  AND peer_id IS NOT NULL
		  AND NOT EXISTS (
			SELECT 1
			FROM unnest($4::text[], $5::bigint[]) AS seen(peer_type, peer_id)
			WHERE seen.peer_type = chats.peer_type AND seen.peer_id = chats.peer_id
		  )
	`, model.StatusLeft, now, model.StatusActive, types, ids)
	if err != nil {
		return fmt.Errorf("marcar saída: %w", err)
	}
	return nil
}

// ListPending returns rows waiting for a join, oldest first.
func (s *Store) ListPending(ctx context.Context) ([]model.Chat, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+chatColumns+` FROM chats WHERE status = $1 ORDER BY id`, model.StatusPending)
	if err != nil {
		return nil, fmt.Errorf("listar pendentes: %w", err)
	}
	defer rows.Close()
	var out []model.Chat
	for rows.Next() {
		chat, err := scanChat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, chat)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveJoined fills the peer columns. A peer that already has a row keeps that row and absorbs the link.
func (s *Store) SaveJoined(ctx context.Context, id int64, peer model.Peer, description string, now int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var link string
	if err := tx.QueryRow(ctx, `SELECT link FROM chats WHERE id = $1`, id).Scan(&link); err != nil {
		return fmt.Errorf("chat %d: %w", id, err)
	}
	var other int64
	err = tx.QueryRow(ctx, `
		SELECT id FROM chats WHERE peer_type = $1 AND peer_id = $2 AND id <> $3
	`, peer.Type, peer.ID, id).Scan(&other)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := tx.Exec(ctx, `
			UPDATE chats SET
				status = $1, peer_id = $2, peer_type = $3, access_hash = $4,
				title = $5, username = $6, description = $7, last_error = '', updated_at = $8
			WHERE id = $9
		`, model.StatusActive, peer.ID, peer.Type, peer.AccessHash, peer.Title, peer.Username, description, now, id); err != nil {
			return fmt.Errorf("preencher chat: %w", err)
		}
		return tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE chats SET link = '' WHERE id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE chats SET
			link = $1, status = $2, access_hash = $3, title = $4, username = $5,
			description = $6, last_error = '', updated_at = $7
		WHERE id = $8
	`, link, model.StatusActive, peer.AccessHash, peer.Title, peer.Username, description, now, other); err != nil {
		return fmt.Errorf("fundir chat: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM chats WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListActive returns joined chats that still have a peer, oldest id first.
func (s *Store) ListActive(ctx context.Context) ([]model.Chat, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+chatColumns+` FROM chats
		WHERE status = $1 AND peer_id IS NOT NULL
		ORDER BY id
	`, model.StatusActive)
	if err != nil {
		return nil, fmt.Errorf("listar ativos: %w", err)
	}
	defer rows.Close()
	var out []model.Chat
	for rows.Next() {
		chat, err := scanChat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, chat)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveWatermark moves the cursor. messageAt 0 stores a null last_message_at.
func (s *Store) SaveWatermark(ctx context.Context, id, messageID, messageAt, checkedAt int64, lastError string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE chats SET
			last_message_id = $1,
			last_message_at = CASE WHEN $2 = 0 THEN NULL ELSE $2 END,
			last_checked_at = $3,
			last_error = $4,
			updated_at = $3
		WHERE id = $5
	`, messageID, messageAt, checkedAt, lastError, id)
	if err != nil {
		return fmt.Errorf("gravar marca: %w", err)
	}
	return nil
}

// MarkFailed keeps the row and records why the join stopped.
func (s *Store) MarkFailed(ctx context.Context, id int64, reason string, now int64) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE chats SET status = $1, last_error = $2, updated_at = $3 WHERE id = $4
	`, model.StatusFailed, reason, now, id)
	if err != nil {
		return fmt.Errorf("marcar falha: %w", err)
	}
	return nil
}

// Get reads one chat by its internal id.
func (s *Store) Get(ctx context.Context, id int64) (model.Chat, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+chatColumns+` FROM chats WHERE id = $1`, id)
	chat, err := scanChat(row)
	if err != nil {
		return model.Chat{}, fmt.Errorf("chat %d: %w", id, err)
	}
	return chat, nil
}

func scanChat(row pgx.Row) (model.Chat, error) {
	var chat model.Chat
	err := row.Scan(
		&chat.ID,
		&chat.Link,
		&chat.Status,
		&chat.PeerID,
		&chat.PeerType,
		&chat.AccessHash,
		&chat.Title,
		&chat.Username,
		&chat.Description,
		&chat.LastMessageID,
		&chat.LastMessageAt,
		&chat.LastCheckedAt,
		&chat.LastError,
		&chat.CreatedAt,
		&chat.UpdatedAt,
	)
	return chat, err
}
