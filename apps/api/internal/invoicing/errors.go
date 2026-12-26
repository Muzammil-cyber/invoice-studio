package invoicing

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNotFound means the invoice (or a profile or client it names) doesn't exist.
var ErrNotFound = errors.New("not found")

// FieldError is a problem with one request field. Location uses the API's
// notation, e.g. "body.lines[2].quantity".
type FieldError struct {
	Location string
	Message  string
}

// ValidationError lists everything wrong with a request (HTTP 422).
type ValidationError struct {
	Message string
	Fields  []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for _, f := range e.Fields {
		parts = append(parts, f.Location+": "+f.Message)
	}
	if len(parts) == 0 {
		return e.Message
	}
	return e.Message + " (" + strings.Join(parts, "; ") + ")"
}

// ConflictError means the request can't be done in the invoice's current state (HTTP 409).
type ConflictError struct{ Message string }

func (e *ConflictError) Error() string { return e.Message }

func conflict(format string, args ...any) error {
	return &ConflictError{Message: fmt.Sprintf(format, args...)}
}

type fieldErrors []FieldError

func (fe *fieldErrors) add(loc, format string, args ...any) {
	*fe = append(*fe, FieldError{Location: loc, Message: fmt.Sprintf(format, args...)})
}

func (fe fieldErrors) err() error {
	if len(fe) == 0 {
		return nil
	}
	return &ValidationError{Message: "the invoice has problems", Fields: fe}
}
