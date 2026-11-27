package model

// Account is the Telegram account bound to the active session.
type Account struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Phone     string `json:"phone"`
	Bot       bool   `json:"bot"`
}
