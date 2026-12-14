package core

import (
	"errors"
	"fmt"

	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/pkg/model"
)

// Error é um erro do núcleo com um código estável (model.ErrorCode).
// A mensagem continua em português (é o que o CLI exibe); o código permite
// que a API/GUI tratem o erro sem depender do texto.
type Error struct {
	Code model.ErrorCode
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func newErr(code model.ErrorCode, format string, args ...any) error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// CodeOf classifica qualquer erro devolvido pelo núcleo.
func CodeOf(err error) model.ErrorCode {
	if err == nil {
		return ""
	}
	var ce *Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	switch {
	case errors.Is(err, db.ErrNotFound):
		return model.ErrNotFound
	case errors.Is(err, db.ErrConflict):
		return model.ErrAlreadyExists
	}
	return model.ErrInternal
}
