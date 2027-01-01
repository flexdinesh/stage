package remote

import (
	"context"
	"encoding/json"
	"time"

	"github.com/flexdinesh/stage/server/internal/elevate"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// elevatedHandlers serve this machine's elevated commands (ADR 0048). They
// name no connection: the main server sends only what a person approved.
func elevatedHandlers(h elevate.Host) map[string]workerchan.WorkerHandler {
	return map[string]workerchan.WorkerHandler{
		elevate.KindSupport: func(ctx context.Context, _ workerchan.Envelope, _ workerchan.Upcall) (any, error) {
			return h.Support(ctx)
		},
		elevate.KindOpen:   elevated(h.Open),
		elevate.KindSend:   elevated(func(ctx context.Context, in elevate.Input) (Empty, error) { return Empty{}, h.Send(ctx, in) }),
		elevate.KindStop:   elevated(func(ctx context.Context, in elevatedID) (Empty, error) { return Empty{}, h.Stop(ctx, in.ID) }),
		elevate.KindStatus: elevated(h.Status),
	}
}

type elevatedID struct {
	ID string `json:"id"`
}

func elevated[In, Out any](fn func(context.Context, In) (Out, error)) workerchan.WorkerHandler {
	return func(ctx context.Context, env workerchan.Envelope, _ workerchan.Upcall) (any, error) {
		var in In
		if err := decode(env, &in); err != nil {
			return nil, err
		}
		return fn(ctx, in)
	}
}

// Elevated runs commands on a joined machine through its worker.
type Elevated struct {
	Hub     *workerchan.Hub
	Machine int64
}

var _ elevate.Host = Elevated{}

func elevatedCall[Out any](ctx context.Context, e Elevated, kind string, in any, wait time.Duration) (out Out, err error) {
	raw, err := e.Hub.Call(ctx, e.Machine, kind, 0, in, CallTimeout+wait)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

func (e Elevated) Support(ctx context.Context) (elevate.Support, error) {
	return elevatedCall[elevate.Support](ctx, e, elevate.KindSupport, nil, 0)
}

func (e Elevated) Open(ctx context.Context, c elevate.Command) (elevate.Opened, error) {
	return elevatedCall[elevate.Opened](ctx, e, elevate.KindOpen, c, 0)
}

func (e Elevated) Send(ctx context.Context, in elevate.Input) error {
	_, err := elevatedCall[Empty](ctx, e, elevate.KindSend, in, 0)
	return err
}

func (e Elevated) Stop(ctx context.Context, id string) error {
	_, err := elevatedCall[Empty](ctx, e, elevate.KindStop, elevatedID{id}, 0)
	return err
}

func (e Elevated) Status(ctx context.Context, q elevate.Query) (elevate.Status, error) {
	return elevatedCall[elevate.Status](ctx, e, elevate.KindStatus, q, time.Duration(q.WaitMS)*time.Millisecond)
}
