// Package writing defines shared validation rules for author-submitted content.
package writing

import (
	"errors"
	"strings"
)

// Error describes a writing error the author can correct.
type Error string

// Error returns the author-facing validation message.
func (e Error) Error() string { return string(e) }

// fieldError associates a writing failure with its editable field.
type fieldError struct {
	error
	field string
}

// At associates a validation error with the submitted field.
func At(err error, field string) error { return fieldError{err, field} }

func (e fieldError) Unwrap() error { return e.error }

// Fields returns the field named by [At], including its parent component
// first for a dotted field name. Unscoped errors return nil.
func Fields(err error) []string {
	var invalid fieldError
	if errors.As(err, &invalid) {
		if component, _, ok := strings.Cut(invalid.field, "."); ok {
			return []string{component, invalid.field}
		}
		return []string{invalid.field}
	}
	return nil
}
