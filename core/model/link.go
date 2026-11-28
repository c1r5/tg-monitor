package model

// Link is a pending invite or username the monitor will join.
// Hash set means a t.me/+ or t.me/joinchat invite. Otherwise Username is set.
type Link struct {
	Raw      string
	Username string
	Hash     string
}
