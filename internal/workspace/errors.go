package workspace

import (
	"errors"
	"fmt"
)

// The kinds of failure a caller can act on. Match them with errors.Is.
var (
	ErrUsage     = errors.New("wrong usage")
	ErrNotFound  = errors.New("not found")
	ErrAmbiguous = errors.New("ambiguous")
	ErrConflict  = errors.New("conflict")
)

// Error is a failure the user can fix.
type Error struct {
	// Kind is one of the sentinel errors above.
	Kind error
	// Msg says what happened and Hint, if any, how to fix it.
	Msg, Hint string
	// Matches lists the candidates when Kind is ErrAmbiguous.
	Matches []Project
}

func (e *Error) Error() string { return e.Msg }

func (e *Error) Unwrap() error { return e.Kind }

func fail(kind error, hint, format string, args ...any) error {
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...), Hint: hint}
}
