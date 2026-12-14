package core

import (
	"errors"
	"fmt"

	"github.com/achrafthegeek/open-turkey-gui/internal/db"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// Error is a core error carrying a stable code (model.ErrorCode).
// The message is what the CLI prints; the code lets the API/GUI handle the
// error without depending on its text.
type Error struct {
	Code model.ErrorCode
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func newErr(code model.ErrorCode, format string, args ...any) error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// CodeOf classifies any error returned by the core.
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
