package model

// ImageRef is one row of images: the opaque id plus the message that holds the
// image bytes. The bytes themselves stay in Telegram.
type ImageRef struct {
	ID        string
	PeerType  string
	PeerID    int64
	MessageID int64
	CreatedAt int64
}
