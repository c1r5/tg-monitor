package telegram

import (
	"errors"

	"github.com/c1r5/tg-monitor/core/model"
)

var (
	ErrUnauthorized = errors.New("sessão não autorizada")

	// ErrNoImage and ErrMessageGone are the domain errors declared in model, so
	// a caller of the contracts ports compares the same values without
	// importing this package.
	ErrNoImage     = model.ErrNoImage
	ErrMessageGone = model.ErrMessageGone
)
