package model

const (
	StatusPending = "pending"
	StatusActive  = "active"
	StatusFailed  = "failed"
	StatusLeft    = "left"
)

// Chat is one row of chats.
// PeerID stays nil until the session has resolved the Telegram peer.
// LastMessageAt and LastCheckedAt stay nil until a round has seen the chat.
type Chat struct {
	ID            int64
	Link          string
	Status        string
	PeerID        *int64
	PeerType      string
	AccessHash    int64
	Title         string
	Username      string
	Description   string
	LastMessageID int64
	LastMessageAt *int64
	LastCheckedAt *int64
	LastError     string
	CreatedAt     int64
	UpdatedAt     int64
}
