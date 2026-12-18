package contract

import (
	"errors"
	"fmt"
)

// ErrNotFound identifies a missing resource on either side of the worker channel.
var ErrNotFound = errors.New("not found")

// ConflictError: action not allowed in current state / duplicate (409).
// Code, when set, is a machine-readable reason (error body "code").
type ConflictError struct {
	Msg  string
	Code string
}

func (e *ConflictError) Error() string { return e.Msg }

func Conflict(format string, args ...any) error {
	return &ConflictError{Msg: fmt.Sprintf(format, args...)}
}

// InvalidError: invalid input (400). Code, when set, is a machine-readable
// reason (error body "code").
type InvalidError struct {
	Msg  string
	Code string
}

func (e *InvalidError) Error() string { return e.Msg }

func Invalid(format string, args ...any) error {
	return &InvalidError{Msg: fmt.Sprintf(format, args...)}
}

// HarnessError wraps a failed adapter operation.
type HarnessError struct{ Err error }

func (e *HarnessError) Error() string { return e.Err.Error() }
func (e *HarnessError) Unwrap() error { return e.Err }

// ConnectionRetired: the connection's instance was replaced. Its history
// stays; new work goes to the harness's current connection.
func ConnectionRetired() error {
	return &ConflictError{Code: "connection_retired", Msg: "This harness connection was replaced. Its history stays here; start new work on the current connection."}
}
