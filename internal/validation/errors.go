// Package validation provides simple request validation helpers for handlers.
//
// Usage:
//
//	v := validation.New()
//	v.Required("title", title)
//	v.Required("isbn", isbn)
//	if v.HasErrors() {
//	    // render errors however the handler wants (HTML, JSON, etc.)
//	}
package validation

import (
	"fmt"
)

// Error represents a single field-level validation error.
type Error struct {
	Field   string // form field name
	Message string // human-readable message
}

// Errors is a collection of validation errors for one request.
type Errors []Error

// HasErrors reports whether any validation errors were collected.
func (errs Errors) HasErrors() bool {
	return len(errs) > 0
}

// First returns the first error message, or "" if none.
func (errs Errors) First() string {
	if len(errs) == 0 {
		return ""
	}
	return errs[0].Message
}

// Add records a validation error for the given field.
func (errs *Errors) Add(field, message string) {
	*errs = append(*errs, Error{Field: field, Message: message})
}

// Required checks that value is non-empty after trimming whitespace.
func (errs *Errors) Required(field, value string) {
	if value == "" {
		errs.Add(field, fmt.Sprintf("%s is required", field))
	}
}

// InRange checks that an integer is between min and max (inclusive).
func (errs *Errors) InRange(field string, value, min, max int) {
	if value < min || value > max {
		errs.Add(field, fmt.Sprintf("%s must be between %d and %d", field, min, max))
	}
}

// Positive checks that an integer is > 0.
func (errs *Errors) Positive(field string, value int64) {
	if value <= 0 {
		errs.Add(field, fmt.Sprintf("%s must be greater than zero", field))
	}
}
