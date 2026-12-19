package domain

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound            = errors.New("resource not found")
	ErrConflict            = errors.New("resource conflict")
	ErrIdempotencyConflict = errors.New("idempotency key already used with different parameters")
	ErrAdapterUnavailable  = errors.New("merchant adapter is unavailable")
	ErrInvalidState        = errors.New("resource state does not allow this operation")
	ErrLeaseMismatch       = errors.New("job is not actively leased by this node")
	ErrInvalidInput        = errors.New("invalid input")
)

// ValidationError carries a safe human-readable validation message wrapped around ErrInvalidInput.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

func (e *ValidationError) Unwrap() error { return ErrInvalidInput }

func InvalidInput(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}
