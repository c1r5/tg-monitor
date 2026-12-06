package model

import (
	"regexp"
	"strings"
)

// imageIDFormat matches the canonical UUID gen_random_uuid() writes.
var imageIDFormat = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// CanonicalImageID lowercases id and reports whether it has the UUID form of
// the images table. The store and the HTTP handler share this rule so a value
// from the URL is judged the same way in both.
func CanonicalImageID(id string) (string, bool) {
	value := strings.ToLower(id)
	return value, imageIDFormat.MatchString(value)
}

// ImageRef is one row of images: the opaque id plus the message that holds the
// image bytes. The bytes themselves stay in Telegram.
type ImageRef struct {
	ID        string
	PeerType  string
	PeerID    int64
	MessageID int64
	CreatedAt int64
}
