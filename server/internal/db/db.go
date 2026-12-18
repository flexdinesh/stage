package db

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Store is the data access facade: business rules over the storage ports
// (internal/db/store) of one engine.
type Store struct {
	e store.Engine
	// conns caches harness_connections (a handful of rows). Every Store
	// write to that table drops it; nil reloads on the next read.
	conns atomic.Pointer[connectionSnapshot]
}

// NewStore is the Store over engine e.
func NewStore(e store.Engine) *Store {
	return &Store{e: e}
}

// App errors shared by db, sync, links and api (api maps them to statuses).
var ErrNotFound = store.ErrNotFound

type ConflictError = contract.ConflictError

func Conflict(format string, args ...any) error {
	return contract.Conflict(format, args...)
}

// AlreadyAnsweredError: a guarded answer (expectedStateRevision) lost:
// the task left needs_input, moved to another revision, or that revision
// was answered already (409 already_answered, ADR 0018).
type AlreadyAnsweredError struct {
	State         TaskState
	StateRevision int64
}

func (e *AlreadyAnsweredError) Error() string {
	return fmt.Sprintf("Already answered: the task is %s at state revision %d.", e.State, e.StateRevision)
}

type InvalidError = contract.InvalidError
type HarnessError = contract.HarnessError

func Invalid(format string, args ...any) error {
	return contract.Invalid(format, args...)
}

func ConnectionRetired() error {
	return contract.ConnectionRetired()
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Optional is a PATCH field: Set when present in JSON, Null when JSON null.
type Optional[T any] = store.Optional[T]

// read runs fn in a store Read and returns its value.
func read[T any](ctx context.Context, s *Store, fn func(store.Tx) (T, error)) (T, error) {
	var out T
	err := s.e.Read(ctx, func(tx store.Tx) error {
		var err error
		out, err = fn(tx)
		return err
	})
	return out, err
}

// write runs fn in a store Write (one transaction) and returns its value.
func write[T any](ctx context.Context, s *Store, fn func(store.Tx) (T, error)) (T, error) {
	var out T
	err := s.e.Write(ctx, func(tx store.Tx) error {
		var err error
		out, err = fn(tx)
		return err
	})
	return out, err
}

func DecodeStrict(raw []byte, v any) error {
	return contract.DecodeStrict(raw, v)
}

// ForbiddenError: the caller may not do this (403). Code is a
// machine-readable reason (error body "code").
type ForbiddenError struct {
	Msg  string
	Code string
}

func (e *ForbiddenError) Error() string { return e.Msg }
