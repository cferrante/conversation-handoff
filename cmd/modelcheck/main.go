// Command modelcheck says what will answer customers, after checking that it can: the stub, or
// the model that the settings choose. make run uses it before it starts anything.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/sample"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	c, err := config.Load(config.ModelCheck, os.Args[1:], os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := sample.CheckModel(ctx, c.Model); err != nil {
		return err
	}
	_, what, err := app.ChooseAI(c.Model)
	if err != nil {
		return err
	}
	fmt.Println("the replies come from " + what)
	return nil
}
