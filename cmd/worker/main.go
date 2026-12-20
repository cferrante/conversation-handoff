// Command worker handles the queued messages and sends replies through the SMS provider.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		os.Exit(1)
	}
}

func run() error {
	c, err := config.Load(config.Worker, os.Args[1:], os.Getenv)
	if err != nil {
		return err
	}
	replier, what, err := app.ChooseAI(c.Model)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := pgxpool.New(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	fmt.Fprintf(os.Stderr, "worker: sending through %s\n", c.ProviderURL)
	fmt.Fprintf(os.Stderr, "worker: answering with %s\n", what)
	app.RunWorker(ctx, app.Worker(db, c.ProviderURL, replier))
	return nil
}
