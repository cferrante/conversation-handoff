// Command fakeprovider is a local stand-in for the SMS provider: it accepts sends and lists
// them at GET /messages.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/fakeprovider"
)

func main() {
	c, err := config.Load(config.FakeProvider, os.Args[1:], os.Getenv)
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Fprintf(os.Stderr, "fakeprovider: listening on 127.0.0.1:%d\n", c.Port)
		err = app.Serve(ctx, c.Port, fakeprovider.New())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakeprovider:", err)
		os.Exit(1)
	}
}
