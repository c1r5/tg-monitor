package telegram

import "errors"

var (
	ErrUnauthorized = errors.New("sessão não autorizada")
	ErrNoImage      = errors.New("mensagem sem imagem")
	ErrMessageGone  = errors.New("mensagem não encontrada")
)
