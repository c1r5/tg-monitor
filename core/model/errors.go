package model

import "errors"

// Domain errors shared by the image source and its HTTP server.
var (
	ErrNoImage     = errors.New("mensagem sem imagem")
	ErrMessageGone = errors.New("mensagem não encontrada")
)
