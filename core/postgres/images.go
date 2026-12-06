package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"gorm.io/gorm"
)

var _ contracts.ImageRegistry = (*Store)(nil)

const imageColumns = `id, peer_type, peer_id, message_id, created_at`

// uuidFormat matches the canonical form gen_random_uuid() writes.
var uuidFormat = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// imageRow is the images table. It holds no image bytes, only the message that
// carries them.
type imageRow struct {
	ID        string `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	PeerType  string `gorm:"not null;uniqueIndex:images_message_uidx,priority:1"`
	PeerID    int64  `gorm:"not null;uniqueIndex:images_message_uidx,priority:2"`
	MessageID int64  `gorm:"not null;uniqueIndex:images_message_uidx,priority:3"`
	CreatedAt int64  `gorm:"not null;autoCreateTime:false"`
}

func (imageRow) TableName() string { return "images" }

func (row imageRow) imageRef() model.ImageRef {
	return model.ImageRef{
		ID:        row.ID,
		PeerType:  row.PeerType,
		PeerID:    row.PeerID,
		MessageID: row.MessageID,
		CreatedAt: row.CreatedAt,
	}
}

// Save registers the image of a message and returns its id. The upsert makes
// the call idempotent and keeps concurrent calls from failing on the unique
// index: the loser of the race takes the DO UPDATE branch, which does not
// change the row, and RETURNING hands back the id the winner wrote.
func (s *Store) Save(ctx context.Context, peerType string, peerID, messageID, now int64) (string, error) {
	var id string
	err := s.db.WithContext(ctx).Raw(`
		INSERT INTO images (id, peer_type, peer_id, message_id, created_at)
		VALUES (gen_random_uuid(), ?, ?, ?, ?)
		ON CONFLICT (peer_type, peer_id, message_id)
		DO UPDATE SET peer_id = EXCLUDED.peer_id
		RETURNING id`,
		peerType, peerID, messageID, now,
	).Scan(&id).Error
	if err != nil {
		return "", fmt.Errorf("gravar imagem: %w", err)
	}
	return id, nil
}

// Resolve returns the message behind an id. The format check keeps a value
// taken from the URL from reaching the uuid cast; anything that is not a UUID
// counts as unknown.
func (s *Store) Resolve(ctx context.Context, id string) (string, int64, int64, bool, error) {
	value := strings.ToLower(id)
	if !uuidFormat.MatchString(value) {
		return "", 0, 0, false, nil
	}
	var row imageRow
	err := s.db.WithContext(ctx).Select(imageColumns).Where("id = ?::uuid", value).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", 0, 0, false, nil
	}
	if err != nil {
		return "", 0, 0, false, fmt.Errorf("buscar imagem: %w", err)
	}
	ref := row.imageRef()
	return ref.PeerType, ref.PeerID, ref.MessageID, true, nil
}
