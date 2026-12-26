// Package apperr defines the errors our services share. They describe what
// went wrong, not how to report it: HTTP, and later gRPC, map them to codes.
package apperr

import (
	"errors"
	"maps"
	"slices"
	"strings"
)

// Wrap these to add detail: fmt.Errorf("account %s: %w", id, apperr.ErrNotFound).
var (
	// ErrNotFound means the requested resource doesn't exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict means the request clashes with the current state, such as
	// creating something that already exists.
	ErrConflict = errors.New("conflict")
	// ErrUnauthenticated means the caller didn't prove who they are: a wrong
	// password, or a token that's missing, invalid, expired or revoked.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrForbidden means we know who the caller is, and they may not do this.
	ErrForbidden = errors.New("forbidden")
)

// ValidationError reports which fields of a request are invalid, and why.
// Fields holds a message for people, in English; Codes, for the fields that
// have one, a stable reason, like too_young, that clients can branch on and
// put in their own words and language.
type ValidationError struct {
	Fields map[string]string
	Codes  map[string]string
}

// FieldError returns a ValidationError about one field. Declare one per
// reason as a package variable, to compare with errors.Is.
func FieldError(field, code, problem string) *ValidationError {
	v := &ValidationError{}
	v.AddCode(field, code, problem)
	return v
}

// AddCode records a problem with one field, and its stable reason.
func (v *ValidationError) AddCode(field, code, problem string) {
	v.Add(field, problem)
	if v.Codes == nil {
		v.Codes = make(map[string]string)
	}
	v.Codes[field] = code
}

// Add records a problem with one field.
func (v *ValidationError) Add(field, problem string) {
	if v.Fields == nil {
		v.Fields = make(map[string]string)
	}
	v.Fields[field] = problem
}

// Err returns v if any field is invalid, and nil otherwise. Always return
// Err(), never v itself: a nil *ValidationError inside an error isn't nil.
func (v *ValidationError) Err() error {
	if len(v.Fields) == 0 {
		return nil
	}
	return v
}

func (v *ValidationError) Error() string {
	fields := slices.Sorted(maps.Keys(v.Fields))
	return "invalid input: " + strings.Join(fields, ", ")
}

// RuleError means a request was valid, but breaks a business rule, like
// spending more than a wallet holds. Code is a stable reason, like
// insufficient_funds, that clients can branch on.
type RuleError struct {
	Code    string
	Message string
}

// NewRule returns a RuleError. Declare one per rule as a package variable, and
// wrap it to add detail: fmt.Errorf("wallet %s: %w", id, ErrInsufficientFunds).
func NewRule(code, message string) *RuleError {
	return &RuleError{Code: code, Message: message}
}

func (e *RuleError) Error() string {
	return e.Message
}

// ConflictError is a conflict with a stable reason, like beneficiary_exists,
// so clients can tell one clash from another. It is an ErrConflict, so
// errors.Is(err, ErrConflict) still finds it.
type ConflictError struct {
	Code    string
	Message string
}

// NewConflict returns a ConflictError. Declare one per reason as a package
// variable, to compare with errors.Is.
func NewConflict(code, message string) *ConflictError {
	return &ConflictError{Code: code, Message: message}
}

func (e *ConflictError) Error() string { return e.Message }

// Is makes a ConflictError an ErrConflict.
func (e *ConflictError) Is(target error) bool { return target == ErrConflict }

// RuleDetails is a RuleError with numbers a client may show, like how many
// tries are left. It is a RuleError, so errors.As finds it, with its code.
type RuleDetails struct {
	*RuleError
	Details map[string]int
}

// With returns e with details: a new error, so the shared rule never changes.
func (e *RuleError) With(details map[string]int) *RuleDetails {
	return &RuleDetails{RuleError: e, Details: details}
}

// Unwrap lets errors.Is and errors.As see the rule.
func (e *RuleDetails) Unwrap() error { return e.RuleError }
