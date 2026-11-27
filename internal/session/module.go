package session

import "github.com/c1r5/tg-feed/internal/models"

type SessionModule struct {
}

func NewSessionModule(opts *models.ModuleOptions) *SessionModule {
	return &SessionModule{}
}
