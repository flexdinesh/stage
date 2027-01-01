//go:build !unix

package elevate

import (
	"context"
	"errors"
)

// Runner runs nothing on this system.
type Runner struct {
	Unavailable string
	PATH        func() string
}

var errUnsupported = errors.New("elevated commands need Linux or macOS")

func (r *Runner) Busy() bool { return false }
func (r *Runner) Support(context.Context) (Support, error) {
	return Support{Reason: errUnsupported.Error()}, nil
}
func (r *Runner) Open(context.Context, Command) (Opened, error) { return Opened{}, errUnsupported }
func (r *Runner) Send(context.Context, Input) error             { return errUnsupported }
func (r *Runner) Stop(context.Context, string) error            { return errUnsupported }
func (r *Runner) Status(context.Context, Query) (Status, error) { return Status{State: Unknown}, nil }
