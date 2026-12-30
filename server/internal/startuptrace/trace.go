package startuptrace

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
)

const (
	maxBytes    = 1 << 20
	maxDuration = time.Minute
)

type event struct {
	Time         time.Time `json:"time"`
	Event        string    `json:"event"`
	Schema       int       `json:"schema,omitempty"`
	PID          int       `json:"pid,omitempty"`
	Version      string    `json:"version,omitempty"`
	Commit       string    `json:"commit,omitempty"`
	ID           uint64    `json:"id,omitempty"`
	Connection   int64     `json:"connection,omitempty"`
	Phase        string    `json:"phase,omitempty"`
	Operation    string    `json:"operation,omitempty"`
	Path         string    `json:"path,omitempty"`
	ResolvedPath string    `json:"resolvedPath,omitempty"`
	ErrorPath    string    `json:"errorPath,omitempty"`
	Result       string    `json:"result,omitempty"`
	DurationNS   *int64    `json:"durationNs,omitempty"`
}

type Capture struct {
	mu    sync.Mutex
	file  *os.File
	timer *time.Timer
	bytes int
	next  atomic.Uint64
}

func newCapture(dir, path string, duration time.Duration) (*Capture, error) {
	f, err := os.CreateTemp(dir, ".capture-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	header, err := json.Marshal(event{Time: time.Now(), Event: "startup", Schema: 1, PID: os.Getpid(), Version: buildinfo.Version, Commit: buildinfo.Revision()})
	if err == nil {
		_, err = f.Write(append(header, '\n'))
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	c := &Capture{file: f, bytes: len(header) + 1}
	c.mu.Lock()
	c.timer = time.AfterFunc(duration, func() { c.stop("time_limit") })
	c.mu.Unlock()
	return c, nil
}

func (c *Capture) Close() { c.stop("process_exit") }

func (c *Capture) stop(reason string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.finish(reason)
}

// finish requires c.mu. A write error stops the capture, leaving readable rows.
func (c *Capture) finish(reason string) {
	if c.file == nil {
		return
	}
	if reason != "" {
		b, _ := json.Marshal(event{Time: time.Now(), Event: "stop", Result: reason})
		if c.bytes+len(b)+1 <= maxBytes {
			_, _ = c.file.Write(append(b, '\n'))
		}
	}
	c.timer.Stop()
	_ = c.file.Close()
	c.file = nil
}

func (c *Capture) record(e event) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file == nil {
		return false
	}
	b, err := json.Marshal(e)
	if err != nil {
		return false
	}
	// Leave room for a stop event even if the next operation is very large.
	if c.bytes+len(b)+1 > maxBytes-256 {
		c.finish("size_limit")
		return false
	}
	n, err := c.file.Write(append(b, '\n'))
	c.bytes += n
	if err != nil {
		slog.Warn("startup trace write failed", "err", err)
		c.finish("")
		return false
	}
	return true
}

type captureKey struct{}
type connectionKey struct{}

func (c *Capture) Context(ctx context.Context) context.Context {
	if c == nil {
		return ctx
	}
	return context.WithValue(ctx, captureKey{}, c)
}

func Without(ctx context.Context) context.Context {
	if ctx.Value(captureKey{}) == nil {
		return ctx
	}
	return context.WithValue(ctx, captureKey{}, nil)
}

func WithConnection(ctx context.Context, id int64) context.Context {
	if ctx.Value(captureKey{}) == nil {
		return ctx
	}
	return context.WithValue(ctx, connectionKey{}, id)
}

type Operation struct {
	capture *Capture
	start   event
}

// Begin writes the attempted operation before its caller can block in it.
func Begin(ctx context.Context, phase, operation, path string) *Operation {
	c, _ := ctx.Value(captureKey{}).(*Capture)
	if c == nil {
		return nil
	}
	connection, _ := ctx.Value(connectionKey{}).(int64)
	e := event{Time: time.Now(), Event: "begin", ID: c.next.Add(1), Connection: connection, Phase: phase, Operation: operation, Path: path}
	if !c.record(e) {
		return nil
	}
	return &Operation{capture: c, start: e}
}

// End stores an error category and the failing path, without the error text.
func (o *Operation) End(err error, resolvedPath string) {
	if o == nil {
		return
	}
	now := time.Now()
	duration := now.Sub(o.start.Time).Nanoseconds()
	e := event{Time: now, Event: "end", ID: o.start.ID, ResolvedPath: resolvedPath, DurationNS: &duration, Result: outcome(err)}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		e.ErrorPath = pathErr.Path
	}
	o.capture.record(e)
}

func outcome(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	case errors.Is(err, fs.ErrNotExist):
		return "not_found"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	default:
		return "error"
	}
}
