package model

// History is a slice of messages newer than a watermark, oldest first.
// NewestID is the current top message. On a first look, Messages stays empty.
type History struct {
	NewestID int64
	NewestAt int64
	Messages []HistoryMessage
}

// Image is the single image attached to a message.
type Image struct {
	MimeType string
	Width    int
	Height   int
	Size     int64
	FileName string
}

// HistoryMessage is one Telegram message the monitor may publish.
type HistoryMessage struct {
	ID            int64
	Date          int64
	Text          string
	HasAttachment bool
	Image         *Image
}

// Published is the JSON body written to tg.messages.
type Published struct {
	MessageID     int64  `json:"message_id"`
	Date          int64  `json:"date"`
	Text          string `json:"text"`
	HasAttachment bool   `json:"has_attachment"`
	PeerID        int64  `json:"peer_id"`
	PeerType      string `json:"peer_type"`
	Title         string `json:"title"`
	Username      string `json:"username"`
}
