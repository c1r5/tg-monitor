package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/c1r5/tg-monitor/core/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const chatReturning = `id, link, status, peer_id, peer_type, access_hash, title, username, description, last_message_id, last_message_at, last_checked_at, last_error, created_at, updated_at`

// chatRow is the chats table. model.Chat stays free of GORM tags.
type chatRow struct {
	ID            int64  `gorm:"primaryKey;autoIncrement"`
	Link          string `gorm:"not null;default:'';uniqueIndex:chats_link_uidx,where:link <> ''"`
	Status        string `gorm:"not null"`
	PeerID        *int64 `gorm:"uniqueIndex:chats_peer_uidx,priority:2,where:peer_id IS NOT NULL"`
	PeerType      string `gorm:"not null;default:'';uniqueIndex:chats_peer_uidx,priority:1,where:peer_id IS NOT NULL"`
	AccessHash    int64  `gorm:"not null;default:0"`
	Title         string `gorm:"not null;default:''"`
	Username      string `gorm:"not null;default:''"`
	Description   string `gorm:"not null;default:''"`
	LastMessageID int64  `gorm:"not null;default:0"`
	LastMessageAt *int64
	LastCheckedAt *int64
	LastError     string `gorm:"not null;default:''"`
	CreatedAt     int64  `gorm:"not null;autoCreateTime:false"`
	UpdatedAt     int64  `gorm:"not null;autoUpdateTime:false"`
}

func (chatRow) TableName() string { return "chats" }

func (row chatRow) chat() model.Chat {
	return model.Chat{
		ID:            row.ID,
		Link:          row.Link,
		Status:        row.Status,
		PeerID:        row.PeerID,
		PeerType:      row.PeerType,
		AccessHash:    row.AccessHash,
		Title:         row.Title,
		Username:      row.Username,
		Description:   row.Description,
		LastMessageID: row.LastMessageID,
		LastMessageAt: row.LastMessageAt,
		LastCheckedAt: row.LastCheckedAt,
		LastError:     row.LastError,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}
}

// Store is the Postgres implementation of the chat repository.
type Store struct {
	db *gorm.DB
}

// Open connects to dsn and checks the server.
func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("postgres: %w", err)
	}
	return &Store{db: db}, nil
}

// Close releases the pool.
func (s *Store) Close() {
	sqlDB, err := s.db.DB()
	if err != nil {
		return
	}
	_ = sqlDB.Close()
}

// Migrate applies the chats schema up to schemaVersion.
func (s *Store) Migrate(ctx context.Context) error {
	if err := migrations.Run(s.db.WithContext(ctx), schemaVersion); err != nil {
		return fmt.Errorf("migrar chats: %w", err)
	}
	return nil
}

// InsertPending writes a row that still has to be joined.
func (s *Store) InsertPending(ctx context.Context, link string, now int64) (model.Chat, error) {
	row := chatRow{
		Link:      link,
		Status:    model.StatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return model.Chat{}, fmt.Errorf("inserir chat: %w", err)
	}
	return row.chat(), nil
}

// List returns every chat, oldest id first.
func (s *Store) List(ctx context.Context) ([]model.Chat, error) {
	return s.list(ctx, s.db.WithContext(ctx).Order("id"), "listar chats")
}

// UpsertMember inserts a membership or refreshes the peer columns of the existing row.
func (s *Store) UpsertMember(ctx context.Context, peer model.Peer, now int64) (model.Chat, error) {
	var row chatRow
	err := s.db.WithContext(ctx).Raw(`
		INSERT INTO chats (link, status, peer_id, peer_type, access_hash, title, username, created_at, updated_at)
		VALUES ('', ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (peer_type, peer_id) WHERE peer_id IS NOT NULL
		DO UPDATE SET
			status = EXCLUDED.status,
			access_hash = EXCLUDED.access_hash,
			title = EXCLUDED.title,
			username = EXCLUDED.username,
			last_error = '',
			updated_at = EXCLUDED.updated_at
		RETURNING `+chatReturning,
		model.StatusActive, peer.ID, peer.Type, peer.AccessHash, peer.Title, peer.Username, now, now,
	).Scan(&row).Error
	if err != nil {
		return model.Chat{}, fmt.Errorf("gravar membro: %w", err)
	}
	return row.chat(), nil
}

// MarkMissingLeft sets active rows whose peer is absent from seen to left.
func (s *Store) MarkMissingLeft(ctx context.Context, seen []model.Peer, now int64) error {
	types := make([]string, len(seen))
	ids := make([]int64, len(seen))
	for i, peer := range seen {
		types[i] = peer.Type
		ids[i] = peer.ID
	}
	err := s.db.WithContext(ctx).Exec(`
		UPDATE chats
		SET status = ?, updated_at = ?
		WHERE status = ?
		  AND peer_id IS NOT NULL
		  AND NOT EXISTS (
			SELECT 1
			FROM unnest(?::text[], ?::bigint[]) AS seen(peer_type, peer_id)
			WHERE seen.peer_type = chats.peer_type AND seen.peer_id = chats.peer_id
		  )
	`, model.StatusLeft, now, model.StatusActive, pgTextArray(types), pgIntArray(ids)).Error
	if err != nil {
		return fmt.Errorf("marcar saída: %w", err)
	}
	return nil
}

// ListPending returns rows waiting for a join, oldest first.
func (s *Store) ListPending(ctx context.Context) ([]model.Chat, error) {
	return s.list(ctx, s.db.WithContext(ctx).Where("status = ?", model.StatusPending).Order("id"), "listar pendentes")
}

// SaveJoined fills the peer columns. A peer that already has a row keeps that row and absorbs the link.
func (s *Store) SaveJoined(ctx context.Context, id int64, peer model.Peer, description string, now int64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var pending chatRow
		if err := tx.First(&pending, id).Error; err != nil {
			return fmt.Errorf("chat %d: %w", id, err)
		}
		var other chatRow
		err := tx.Where("peer_type = ? AND peer_id = ? AND id <> ?", peer.Type, peer.ID, id).Take(&other).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = tx.Model(&chatRow{}).Where("id = ?", id).Updates(map[string]any{
				"status":      model.StatusActive,
				"peer_id":     peer.ID,
				"peer_type":   peer.Type,
				"access_hash": peer.AccessHash,
				"title":       peer.Title,
				"username":    peer.Username,
				"description": description,
				"last_error":  "",
				"updated_at":  now,
			}).Error
			if err != nil {
				return fmt.Errorf("preencher chat: %w", err)
			}
			return nil
		}
		if err != nil {
			return err
		}
		if err := tx.Model(&chatRow{}).Where("id = ?", id).Updates(map[string]any{"link": ""}).Error; err != nil {
			return err
		}
		if err := tx.Model(&chatRow{}).Where("id = ?", other.ID).Updates(map[string]any{
			"link":        pending.Link,
			"status":      model.StatusActive,
			"access_hash": peer.AccessHash,
			"title":       peer.Title,
			"username":    peer.Username,
			"description": description,
			"last_error":  "",
			"updated_at":  now,
		}).Error; err != nil {
			return fmt.Errorf("fundir chat: %w", err)
		}
		if err := tx.Delete(&chatRow{}, id).Error; err != nil {
			return err
		}
		return nil
	})
}

// ListActive returns joined chats that still have a peer, oldest id first.
func (s *Store) ListActive(ctx context.Context) ([]model.Chat, error) {
	return s.list(ctx, s.db.WithContext(ctx).Where("status = ? AND peer_id IS NOT NULL", model.StatusActive).Order("id"), "listar ativos")
}

// SaveWatermark moves the cursor. messageAt 0 stores a null last_message_at.
func (s *Store) SaveWatermark(ctx context.Context, id, messageID, messageAt, checkedAt int64, lastError string) error {
	var messageAtValue any
	if messageAt != 0 {
		messageAtValue = messageAt
	}
	err := s.db.WithContext(ctx).Model(&chatRow{}).Where("id = ?", id).Updates(map[string]any{
		"last_message_id": messageID,
		"last_message_at": messageAtValue,
		"last_checked_at": checkedAt,
		"last_error":      lastError,
		"updated_at":      checkedAt,
	}).Error
	if err != nil {
		return fmt.Errorf("gravar marca: %w", err)
	}
	return nil
}

// MarkFailed keeps the row and records why the join stopped.
func (s *Store) MarkFailed(ctx context.Context, id int64, reason string, now int64) error {
	err := s.db.WithContext(ctx).Model(&chatRow{}).Where("id = ?", id).Updates(map[string]any{
		"status":     model.StatusFailed,
		"last_error": reason,
		"updated_at": now,
	}).Error
	if err != nil {
		return fmt.Errorf("marcar falha: %w", err)
	}
	return nil
}

// FindPeer reads the row for a Telegram peer. The bool is false when no row exists.
func (s *Store) FindPeer(ctx context.Context, peerType string, peerID int64) (model.Chat, bool, error) {
	var row chatRow
	err := s.db.WithContext(ctx).Where("peer_type = ? AND peer_id = ?", peerType, peerID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Chat{}, false, nil
	}
	if err != nil {
		return model.Chat{}, false, fmt.Errorf("buscar peer: %w", err)
	}
	return row.chat(), true, nil
}

// Get reads one chat by its internal id.
func (s *Store) Get(ctx context.Context, id int64) (model.Chat, error) {
	var row chatRow
	if err := s.db.WithContext(ctx).First(&row, id).Error; err != nil {
		return model.Chat{}, fmt.Errorf("chat %d: %w", id, err)
	}
	return row.chat(), nil
}

func (s *Store) list(ctx context.Context, query *gorm.DB, what string) ([]model.Chat, error) {
	var rows []chatRow
	if err := query.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]model.Chat, len(rows))
	for i, row := range rows {
		out[i] = row.chat()
	}
	return out, nil
}

func pgTextArray(values []string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, value := range values {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		b.WriteString(strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

func pgIntArray(values []int64) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, value := range values {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(value, 10))
	}
	b.WriteByte('}')
	return b.String()
}
