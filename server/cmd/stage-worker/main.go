// Command stage-worker installs as stage on a machine dedicated to a worker.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/workercli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := workercli.Run(ctx, os.Args[1:], cli.OSEnv())
	stop()
	os.Exit(code)
}
