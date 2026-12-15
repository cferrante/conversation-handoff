// Command api receives the SMS provider's webhooks. It applies the schema at start.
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
	"github.com/cferrante/conversation-handoff/internal/schema"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		os.Exit(1)
	}
}

func run() error {
	c, err := config.Load(config.API, os.Args[1:], os.Getenv)
	if err != nil {
		return err
	}
	if c.WebhookSecret == "" {
		return fmt.Errorf("WEBHOOK_SECRET is not set; the API refuses every webhook without it")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := pgxpool.New(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := schema.Migrate(ctx, db); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "api: listening on 127.0.0.1:%d\n", c.Port)
	return app.Serve(ctx, c.Port, app.API(db, []byte(c.WebhookSecret)))
}
