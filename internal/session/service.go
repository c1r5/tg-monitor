package session

import (
	"context"

	"github.com/c1r5/tg-feed/core/contracts"
	"github.com/c1r5/tg-feed/core/model"
	"github.com/c1r5/tg-feed/pkgs/module"
)

type service struct {
	session contracts.SessionReader
}

func newService(opts module.ModuleOptions) *service {
	return &service{session: opts.Session}
}

func (s *service) account(ctx context.Context) (model.Account, error) {
	return s.session.Account(ctx)
}
