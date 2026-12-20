// Command fakemodel is a local stand-in for a model's API, for trying the programs without a
// model. See fakemodel.Named for the models it has.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/fakemodel"
)

func main() {
	c, err := config.Load(config.FakeModel, os.Args[1:], os.Getenv)
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Fprintf(os.Stderr, "fakemodel: listening on 127.0.0.1:%d\n", c.Port)
		err = app.Serve(ctx, c.Port, fakemodel.Named())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakemodel:", err)
		os.Exit(1)
	}
}
